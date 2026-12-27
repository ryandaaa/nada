package app

import (
	"cmp"
	"fmt"
	"nada/internal/assets"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Listening history is local and records playback starts, not the time a
// person spent listening. FirstSeen tracks when a song entered this library.
type listenStat struct {
	FirstSeen  time.Time `json:"firstSeen,omitempty"`
	LastPlayed time.Time `json:"lastPlayed,omitempty"`
	Plays      int       `json:"plays,omitempty"`
}

func (a *app) rememberLibrary(now time.Time) {
	if a.Stats == nil {
		a.Stats = map[string]listenStat{}
	}
	changed := false
	for _, k := range a.paths {
		v := a.Stats[k]
		if v.FirstSeen.IsZero() {
			v.FirstSeen = now
			a.Stats[k] = v
			changed = true
		}
	}
	if changed {
		a.statsEpoch++
	}
}
func (a *app) recordStart(k string, now time.Time) {
	if a.Stats == nil {
		a.Stats = map[string]listenStat{}
	}
	v := a.Stats[k]
	if v.FirstSeen.IsZero() {
		v.FirstSeen = now
	}
	v.LastPlayed = now
	v.Plays = max(0, v.Plays)
	if v.Plays < int(^uint(0)>>1) {
		v.Plays++
	}
	a.Stats[k] = v
	a.statsEpoch++
}

var smartNames = []string{"Recently added", "Most played", "Never played", "Recently played"}

func (a *app) smartTracks(page string) []string {
	paths := slices.Clone(a.paths)
	switch page {
	case "smart:Recently added":
		slices.SortStableFunc(paths, func(k, l string) int { return a.Stats[l].FirstSeen.Compare(a.Stats[k].FirstSeen) })
	case "smart:Most played":
		paths = slices.DeleteFunc(paths, func(k string) bool { return a.Stats[k].Plays == 0 })
		slices.SortStableFunc(paths, func(k, l string) int {
			if n := cmp.Compare(a.Stats[l].Plays, a.Stats[k].Plays); n != 0 {
				return n
			}
			return a.Stats[l].LastPlayed.Compare(a.Stats[k].LastPlayed)
		})
	case "smart:Never played":
		paths = slices.DeleteFunc(paths, func(k string) bool { return a.Stats[k].Plays > 0 || slices.Contains(a.Recent, k) })
	case "smart:Recently played":
		paths = slices.Clone(a.Recent)
	default:
		return nil
	}
	return paths
}
func (s screen) smartLinks() {
	c := s.c
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		for _, name := range smartNames {
			s.option(name, s.page == "smart:"+name, func() { s.nav("smart:" + name) })
		}
		s.button("History", "", s.page == "History", func() { s.nav("History") })
	})
}
func smartTitle(page string) string { return strings.TrimPrefix(page, "smart:") }

// Sleep timer never survives a restart. End-of-track mode disables the
// player's repeat setting temporarily, but preserves the user's preference.
type sleepState struct {
	sleepUntil time.Time
	sleepAtEnd bool
	sleepMenu  bool
}

func (a *app) armSleep(now time.Time, duration time.Duration, atEnd bool) {
	if atEnd || duration > 0 {
		a.clearABLoop()
		a.detachGapless()
	}
	a.cancelCrossfade()
	a.sleepAtEnd = atEnd
	a.sleepUntil = time.Time{}
	if !atEnd && duration > 0 {
		a.sleepUntil = now.Add(duration)
	}
	if a.player != nil {
		a.player.SetLoop(a.repeatMode() == repeatOne && !atEnd)
	}
}
func (a *app) cancelSleep() { a.armSleep(time.Time{}, 0, false) }
func (a *app) finishSleep() {
	if a.player != nil {
		a.player.Pause()
	}
	a.stopCrossfadeWatch()
	a.cancelSleep()
	a.saveTransport()
}
func (a *app) checkSleep(now time.Time) {
	if !a.sleepUntil.IsZero() && !now.Before(a.sleepUntil) {
		a.finishSleep()
	}
}
func (a *app) consumeSleepEnd() bool {
	if !a.sleepAtEnd {
		return false
	}
	a.finishSleep()
	return true
}
func (a *app) sleepLabel(now time.Time) string {
	if a.sleepAtEnd {
		return "After this track"
	}
	if a.sleepUntil.IsZero() {
		return "Off"
	}
	remain := max(time.Duration(0), a.sleepUntil.Sub(now))
	return clock(remain.Round(time.Second))
}
func (s screen) sleepControl() {
	c := s.c
	on := s.sleepAtEnd || !s.sleepUntil.IsZero()
	m := ui.MenuBase(c.Key("sleep-timer"), &s.sleepMenu)
	b := m.Trigger.Size(36, 38).Center().Radius(8).Label("Sleep timer").Tooltip("Sleep timer: " + s.sleepLabel(time.Now())).Cursor(ui.CursorPointer)
	if on || b.Hovered() || m.Open() {
		b.Background(s.soft)
	}
	b.Children(func() { ui.Icon(c, assets.Symbols["Sleep"]).Size(17, 17).TextColor(s.ink) })
	m.Popup(func(p ui.Element) {
		p.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd).Width(172).Padding(5).Gap(2).Radius(12).Background(s.paper.Mix(s.soft, .7)).Border(1, s.soft.Mix(s.mut, .18)).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .18))
		if on {
			s.text("Remaining: "+s.sleepLabel(time.Now())).FontSize(12).TextColor(s.mut).Padding(8, 10)
		}
		item := func(label string, fn func(), active bool) {
			row := m.Item().Height(34).Padding(0, 10).Gap(8).Radius(8).Label(label).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(s.paper)
			}
			row.Children(func() {
				s.text(label).FontSize(13).Grow(1)
				if active {
					ui.Icon(c, assets.Symbols["Check"]).Size(15, 15).TextColor(s.ink)
				}
			})
			if row.Clicked() {
				fn()
			}
		}
		for _, v := range []int{15, 30, 45, 60, 90} {
			item(fmt.Sprintf("%d minutes", v), func() { s.armSleep(time.Now(), time.Duration(v)*time.Minute, false) }, false)
		}
		item("End of track", func() { s.armSleep(time.Now(), 0, true) }, s.sleepAtEnd)
		item("Off", s.cancelSleep, !on)
	})
}

// Store only the inverse of the last user removal, so Undo cannot overwrite
// later additions or a playlist renamed since the action.
type removalUndo struct {
	queueToken queueClearUndo
	cleared    bool
	list, key  string
	index      int
	queue      bool
	until      time.Time
}

func (a *app) removeReference(list string, key string, queue bool) {
	var target *[]string
	if queue {
		a.cancelCrossfade()
		token, ok := a.removeQueueReference(key)
		if ok {
			a.removed = removalUndo{key: key, queue: true, queueToken: token, until: time.Now().Add(6 * time.Second)}
			a.save()
		}
		return
	} else {
		for i := range a.Lists {
			if a.Lists[i].Name == list && a.Lists[i].SmartQuery == "" {
				target = &a.Lists[i].Songs
				break
			}
		}
	}
	if target == nil {
		return
	}
	i := slices.Index(*target, key)
	if i < 0 {
		return
	}
	*target = slices.Delete(*target, i, i+1)
	a.removed = removalUndo{list: list, key: key, index: i, queue: queue, until: time.Now().Add(6 * time.Second)}
	delete(a.selected, key)
	a.save()
}
func (a *app) undoRemoval() bool {
	r := a.removed
	a.removed = removalUndo{}
	if r.key == "" || time.Now().After(r.until) {
		return false
	}
	var target *[]string
	if r.queue {
		a.cancelCrossfade()
		ok := a.undoClearPlaybackQueue(r.queueToken)
		if ok {
			a.save()
		}
		return ok
	} else {
		for i := range a.Lists {
			if a.Lists[i].Name == r.list && a.Lists[i].SmartQuery == "" {
				target = &a.Lists[i].Songs
				break
			}
		}
	}
	if target == nil || slices.Contains(*target, r.key) {
		return false
	}
	*target = slices.Insert(*target, min(r.index, len(*target)), r.key)
	a.save()
	return true
}
func (s screen) removalToast() {
	if s.removed.key == "" || time.Now().After(s.removed.until) {
		return
	}
	c := s.c
	ui.Row(c).Absolute().Left(max(36, s.sidebarW+28)).Bottom(112).Height(48).Radius(14).Padding(0, 15).Gap(16).Clip().Background(s.ink).AlignItems(ui.Center).Children(func() {
		label := "Removed from " + map[bool]string{true: "queue", false: "playlist"}[s.removed.queue]
		if s.removed.cleared {
			label = "Queue cleared"
		}
		s.text(label).TextColor(s.paper)
		b := ui.Row(c).Height(32).Padding(0, 10).Radius(8).Center().Label("Undo removal").Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.undoRemoval() })
		if b.Hovered() {
			b.Background(s.ink.Mix(s.paper, .18))
		}
		b.Children(func() { s.text("Undo").TextColor(s.paper).Font("Onest Bold") })
		ui.Row(c).Absolute().Left(0).Bottom(0).WidthPercent(100 * float32(time.Until(s.removed.until).Seconds()/6)).Height(3).Background(s.mut)
	})
	c.After(40 * time.Millisecond)
}

func (a *app) clearQueueWithUndo() {
	a.cancelCrossfade()
	tok := a.clearPlaybackQueue()
	if !tok.valid {
		return
	}
	a.removed = removalUndo{key: "queue-clear", queue: true, cleared: true, queueToken: tok, until: time.Now().Add(6 * time.Second)}
	a.save()
}
