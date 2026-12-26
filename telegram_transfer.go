package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// One selected transfer at a time. A local track can continue playing
// while an explicit offline download takes place; requesting the same
// remote track promotes the transfer to playback without a second request.
type telegramTransferProgress struct {
	downloaded, total int64
	rate              float64
	at                time.Time
	estimated         bool
}

func (t *tgState) playbackPending() bool { return t.want != "" && !t.downloadOnly }
func (a *app) resetTelegramTransfer() {
	t := &a.tg
	t.want, t.playExtra, t.playKey, t.playFileID = "", "", "", 0
	t.downloadOnly = false
	t.transferProgress = telegramTransferProgress{}
	if t.client != nil {
		t.client.progressFile.Store(0)
	}
}

func (a *app) downloadTelegramOffline(key string) {
	if !strings.HasPrefix(key, "tg:") {
		return
	}
	if a.tg.want != "" && a.tg.want != key {
		a.msg = "Finish or cancel the current Telegram download first."
		return
	}
	if _, ready := a.requestTelegramTransfer(key, true); ready {
		a.msg = "Available offline: " + a.songs[key].Title
	}
}

func (a *app) completeTelegramTransfer(key string, persisted bool) {
	only := a.tg.downloadOnly
	a.resetTelegramTransfer()
	if only {
		a.msg = "Available offline: " + a.songs[key].Title
		a.notice = "Available offline"
		if !persisted {
			a.msg = "Downloaded for this session; the cache index could not be saved."
			a.notice = "Cache index not saved"
		}
		a.until = time.Now().Add(2200 * time.Millisecond)
		return
	}
	a.msg = ""
	a.start(key)
}

// Progress is display-only. An updateFile event cannot authorize playback,
// cache a path, or replace a tagged complete download response.
func (a *app) updateTelegramTransfer(f tdSyncFile, now time.Time) bool {
	t := &a.tg
	if t.want == "" || t.playKey != t.want || t.playExtra == "" ||
		t.playFileID <= 0 || f.ID != t.playFileID || f.Local.Downloaded < 0 || f.Local.Downloaded > 64<<30 {
		return false
	}
	r, ok := t.catalog.Records[t.playKey]
	if !ok {
		return false
	}
	total := r.Size
	estimated := false
	if total <= 0 && f.Size > 0 {
		total = f.Size
	}
	if total <= 0 && f.ExpectedSize > 0 {
		total = f.ExpectedSize
		estimated = true
	}
	if total < 0 || total > 64<<30 {
		total = 0
	}
	n := f.Local.Downloaded
	if total > 0 {
		n = min(n, total)
	}
	p := &t.transferProgress
	if !p.at.IsZero() && now.After(p.at) && n >= p.downloaded {
		dt := now.Sub(p.at).Seconds()
		if dt >= .10 {
			rate := min(float64(n-p.downloaded)/dt, 1e12)
			if p.rate == 0 {
				p.rate = rate
			} else {
				p.rate = p.rate*.55 + rate*.45
			}
		}
	} else if n < p.downloaded {
		p.rate = 0
	}
	p.at, p.downloaded, p.total, p.estimated = now, n, total, estimated
	return true
}

func (p telegramTransferProgress) label() string {
	if p.total <= 0 {
		if p.downloaded == 0 {
			return "Waiting for audio…"
		}
		return healthSize(p.downloaded) + " downloaded"
	}
	total := healthSize(p.total)
	if p.estimated {
		total = "~" + total
	}
	text := healthSize(p.downloaded) + " / " + total
	if p.rate > 0 && time.Since(p.at) < 3*time.Second {
		text += fmt.Sprintf("    %s/s", healthSize(int64(p.rate)))
	}
	return text
}
func (s screen) telegramTransferView() {
	t := &s.tg
	if t.want == "" || t.playKey == "" {
		return
	}
	title := s.songs[t.playKey].Title
	if title == "" {
		title = "Telegram audio"
	}
	prefix := "Downloading to play"
	if t.downloadOnly {
		prefix = "Downloading for offline"
	}
	if t.playFileID == 0 {
		prefix = "Resolving Telegram audio"
	}
	p := t.transferProgress
	ui.Column(s.c).Margin(panelGap, -panelGap, 0, -14).Padding(6, 18, 6).Radius(12).Background(s.paper).Gap(5).Children(func() {
		ui.Row(s.c).AlignItems(ui.Center).Gap(10).Children(func() {
			s.text(prefix).Font("Onest Bold").FontSize(13)
			s.text(title).Grow(1).Basis(0).TextColor(s.mut).FontSize(13)
			if t.playFileID != 0 {
				s.text(p.label()).FontSize(12).TextColor(s.mut)
			}
			s.action("Cancel download", func() { s.cancelTelegramTransfer(); s.msg = "Telegram download canceled." })
		})
		if p.total > 0 {
			ui.Row(s.c).Height(4).Radius(2).Clip().Background(s.soft).Children(func() {
				ui.Row(s.c).WidthPercent(100 * float32(min(1, float64(p.downloaded)/float64(p.total)))).Height(4).Background(s.ink).Radius(2)
			})
		}
	})
}

func (s screen) telegramOfflineActions(key string) {
	if !strings.HasPrefix(key, "tg:") {
		return
	}
	if s.telegramCachedPath(key) != "" {
		s.text("Available offline").FontSize(12).TextColor(s.mut)
	} else if s.tg.want != key && s.tg.accountID != 0 {
		s.action("Download for offline", func() { s.downloadTelegramOffline(key) })
	}
}
