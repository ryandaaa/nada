package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Account-scoped opt-in metadata refresh. Never discover new sources and
// never initiate audio downloads. Run only while connected and app open.
type telegramAutoState struct {
	autoNext    time.Time
	autoRunning bool
	autoStop    chan struct{}
}

func validTGAutoMinutes(v int) bool { return v == 0 || v == 15 || v == 30 || v == 60 }
func (a *app) telegramAutoInterval() time.Duration {
	v := a.tg.catalog.AutoRefreshMinutes
	if !validTGAutoMinutes(v) || a.tg.catalogReadOnly {
		return 0
	}
	return time.Duration(v) * time.Minute
}
func (a *app) scheduleTelegramAuto(now time.Time) {
	interval := a.telegramAutoInterval()
	a.tg.autoNext = time.Time{}
	if interval > 0 {
		a.tg.autoNext = now.Add(interval)
	}
	a.telegramAutoWatch()
}
func (a *app) telegramAutoFinished(now time.Time) {
	a.tg.autoRunning = false
	interval := a.telegramAutoInterval()
	if interval > 0 {
		a.tg.autoNext = now.Add(interval)
	} else {
		a.tg.autoNext = time.Time{}
	}
}

func (a *app) setTelegramAuto(minutes int, now time.Time) {
	t := &a.tg
	if !validTGAutoMinutes(minutes) || !a.telegramCanRequest() {
		return
	}
	if t.catalogReadOnly {
		t.note = "Auto-refresh requires a writable account catalog."
		return
	}
	if t.catalog.AutoRefreshMinutes == minutes {
		return
	}
	prior := t.catalog.AutoRefreshMinutes
	t.catalog.AutoRefreshMinutes = minutes
	if !a.telegramPersist() {
		t.catalog.AutoRefreshMinutes = prior
		return
	}
	if minutes == 0 && t.autoRunning {
		// Cancel only the automatic batch. Already accepted records were
		// included in the persisted catalog; cursor replay deduplicates.
		t.syncJob, t.syncQueue = nil, nil
		t.autoRunning = false
		a.mergeTG()
	}
	a.scheduleTelegramAuto(now)
	if minutes == 0 {
		t.note = "Automatic metadata refresh is off."
	} else {
		t.note = "Next metadata refresh at " + t.autoNext.Format("15:04")
	}
	a.refresh()
}

func (a *app) telegramAutoTick(now time.Time) bool {
	t := &a.tg
	interval := a.telegramAutoInterval()
	if interval <= 0 || t.client == nil || t.state != "Ready" || t.accountID == 0 || len(t.catalog.Sources) == 0 {
		return false
	}
	if t.autoRunning {
		if t.syncJob == nil && len(t.syncQueue) == 0 {
			a.telegramAutoFinished(now)
			return false
		}
		// Prioritize active audio transfers between saved sources. The
		// bounded in-flight metadata page can finish; no next source is
		// sent until playback/download is no longer awaiting a file.
		if t.syncJob == nil && t.addExtra == "" && len(t.syncQueue) > 0 && t.want == "" && t.cacheRemove == nil {
			a.telegramNextSource()
			return true
		}
		return false
	}
	if t.autoNext.IsZero() {
		t.autoNext = now.Add(interval)
		return false
	}
	if now.Before(t.autoNext) || t.syncJob != nil || t.addExtra != "" || len(t.syncQueue) > 0 || t.want != "" || t.cacheRemove != nil {
		return false
	}
	if len(t.catalog.Records) >= tgMaxRecords {
		t.autoNext = now.Add(interval)
		return false
	}
	t.autoNext = now.Add(interval)
	t.autoRunning = true
	a.telegramRefreshAll()
	if t.syncJob == nil && len(t.syncQueue) == 0 {
		t.autoRunning = false
	}
	return true
}

// Background ticker does not depend on a window repaint or open settings
// page. It only dispatches a tiny eligibility check to the native UI thread.
func (a *app) telegramAutoWatch() {
	t := &a.tg
	if a.win == nil || a.telegramAutoInterval() <= 0 || t.accountID == 0 || t.client == nil {
		a.stopTelegramAutoWatch()
		return
	}
	if t.autoStop != nil {
		return
	}
	stop := make(chan struct{})
	cl := t.client
	t.autoStop = stop
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				keep := false
				mygo.RunOnMain(func() {
					if a.tg.client != cl || a.tg.autoStop != stop {
						return
					}
					keep = true
					if a.telegramAutoTick(now) {
						a.refresh()
					}
				})
				if !keep {
					return
				}
			}
		}
	}()
}
func (a *app) stopTelegramAutoWatch() {
	if stop := a.tg.autoStop; stop != nil {
		close(stop)
		a.tg.autoStop = nil
	}
}

// User cancellation invalidates tagged metadata responses, but preserves
// the accepted index. It never deletes chat messages or downloaded audio.
func (a *app) cancelTelegramRefresh() {
	t := &a.tg
	t.syncJob, t.syncQueue = nil, nil
	t.addExtra, t.addLabel, t.addID = "", "", 0
	a.mergeTG()
	persisted := a.telegramPersist()
	a.telegramAutoFinished(time.Now())
	t.note = "Source refresh canceled. Indexed tracks retained."
	if !persisted {
		t.note += " Catalog could not be saved."
	}
}

func (s screen) telegramAutoOptions() {
	t := &s.tg
	if t.accountID == 0 || t.catalogReadOnly {
		return
	}
	ui.Row(s.c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("Auto-refresh metadata").Font("Onest Bold").FontSize(13)
		for _, v := range []int{0, 15, 30, 60} {
			label := "Off"
			if v > 0 {
				label = fmt.Sprintf("%d min", v)
			}
			s.option(label, t.catalog.AutoRefreshMinutes == v, func() { s.setTelegramAuto(v, time.Now()) })
		}
	})
	s.text("Saved sources only while Nada is open. Audio must be downloaded before playback.").FontSize(12).TextColor(s.mut)
}
