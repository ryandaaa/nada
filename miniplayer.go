package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	normalWindowMinW      = 780
	normalWindowMinH      = 610
	miniWindowMinW        = 350
	miniWindowMinH        = 220
	miniWindowContentW    = 420
	miniWindowContentH    = 220
	miniTransitionTimeout = 1500 * time.Millisecond
	miniSettleDelay       = 80 * time.Millisecond
)

// This intentionally uses the existing window and player. Window geometry
// requests may be ignored by tiling/compositor policy, so the mode always
// includes an explicit restore action and never repeatedly forces a resize.
type miniWindowGeometry interface {
	ContentBounds() mygo.Rectangle
	SetContentBounds(mygo.Rectangle)
	SetContentSize(int, int)
	SetMinimumSize(int, int)
	IsMaximized() bool
	Unmaximize()
	Maximize()
	IsAlwaysOnTop() bool
	SetAlwaysOnTop(bool)
}

type miniPlayerState struct {
	mini                                    bool
	miniPending                             bool
	miniWasMax                              bool
	miniWasTop                              bool
	miniPin                                 bool
	miniNormal                              mygo.Rectangle
	miniNormalValid                         bool
	miniStarted                             time.Time
	miniObservedNormal                      time.Time
	miniRestoreStage                        string
	miniRestoreMax                          bool
	miniRestoreBounds                       mygo.Rectangle
	miniRestoreStarted, miniRestoreObserved time.Time
}

func init() {
	symbols["Mini player"] = svg("M3 5h18v14H3zM13 12h6v5h-6z")
	symbols["Restore player"] = svg("M4 20V4h16v16zM8 16l8-8M10 8h6v6")
	symbols["Mini pin"] = svg("M16 3l5 5-4 1-4 4v4l-2 2-6-6 2-2h4l4-4zM5 19l4-4")
}

func validMiniNormal(r mygo.Rectangle) bool {
	return r.Width >= normalWindowMinW/2 && r.Height >= normalWindowMinH/2
}

// beginMiniGeometry changes only the minimum and content size; never the
// stored playback or page state. A maximized GTK window unmaximizes
// asynchronously, so wait for its normal size before capturing anything.
func (m *miniPlayerState) beginMiniGeometry(g miniWindowGeometry, now time.Time) {
	if m.mini || m.miniRestoreStage != "" {
		return
	}
	*m = miniPlayerState{mini: true, miniStarted: now}
	if g == nil {
		return
	}
	m.miniWasMax = g.IsMaximized()
	m.miniWasTop = g.IsAlwaysOnTop()
	m.miniPin = m.miniWasTop
	if m.miniWasMax {
		m.miniPending = true
		g.Unmaximize()
		return
	}
	m.captureAndResizeMini(g)
}

func (m *miniPlayerState) captureAndResizeMini(g miniWindowGeometry) {
	if !m.mini || g == nil {
		return
	}
	m.miniNormal = g.ContentBounds()
	m.miniNormalValid = validMiniNormal(m.miniNormal)
	m.miniPending = false
	g.SetMinimumSize(miniWindowMinW, miniWindowMinH)
	g.SetContentSize(miniWindowContentW, miniWindowContentH)
}

// pollMiniGeometry is called only while waiting for a max-state transition,
// returning true while another short UI frame is needed. It makes at most
// one resize request. A timeout leaves a working compact view at whatever
// size the compositor allows rather than trapping it in a resize loop.
func (m *miniPlayerState) pollMiniGeometry(g miniWindowGeometry, now time.Time) bool {
	if m.miniRestoreStage != "" {
		return m.pollMiniRestore(g, now)
	}
	if !m.mini || !m.miniPending || g == nil {
		return false
	}
	if g.IsMaximized() {
		m.miniObservedNormal = time.Time{}
		if now.Sub(m.miniStarted) >= miniTransitionTimeout {
			m.miniPending = false
			return false
		}
		return true
	}
	if m.miniObservedNormal.IsZero() {
		m.miniObservedNormal = now
	}
	if now.Sub(m.miniObservedNormal) < miniSettleDelay && now.Sub(m.miniStarted) < miniTransitionTimeout {
		return true
	}
	m.captureAndResizeMini(g)
	return false
}

func (m *miniPlayerState) toggleMiniPin(g miniWindowGeometry) {
	if !m.mini {
		return
	}
	m.miniPin = !m.miniPin
	if g != nil {
		g.SetAlwaysOnTop(m.miniPin)
	}
}

// Clamp only when the saved monitor disappeared or its work area shrank.
// Wayland may ignore position altogether; these are best-effort requests.
func clampMiniNormal(r, area mygo.Rectangle) mygo.Rectangle {
	if area.Width <= 0 || area.Height <= 0 {
		return r
	}
	// Leave space for system chrome, respecting the app's normal minimum
	// where the display can accommodate it.
	wMax, hMax := max(1, area.Width-16), max(1, area.Height-42)
	r.Width = min(r.Width, wMax)
	r.Height = min(r.Height, hMax)
	r.X = min(max(r.X, area.X), area.X+area.Width-r.Width)
	r.Y = min(max(r.Y, area.Y), area.Y+area.Height-r.Height)
	return r
}

func (m *miniPlayerState) finishMiniRestore(g miniWindowGeometry, now time.Time) bool {
	g.SetContentBounds(m.miniRestoreBounds)
	if m.miniRestoreMax {
		m.miniRestoreStage = "maximize"
		m.miniRestoreStarted = now
		return true
	}
	m.miniRestoreStage = ""
	return false
}
func (m *miniPlayerState) pollMiniRestore(g miniWindowGeometry, now time.Time) bool {
	if g == nil {
		m.miniRestoreStage = ""
		return false
	}
	if m.miniRestoreStage == "maximize" {
		// Allow the normal-bound request to leave the native event queue
		// before maximizing, keeping the old size for the next unmaximize.
		if now.Sub(m.miniRestoreStarted) < miniSettleDelay {
			return true
		}
		m.miniRestoreStage = ""
		g.Maximize()
		return false
	}
	if g.IsMaximized() {
		m.miniRestoreObserved = time.Time{}
		if now.Sub(m.miniRestoreStarted) >= miniTransitionTimeout {
			m.miniRestoreStage = ""
			return false
		}
		return true
	}
	if m.miniRestoreObserved.IsZero() {
		m.miniRestoreObserved = now
	}
	if now.Sub(m.miniRestoreObserved) < miniSettleDelay && now.Sub(m.miniRestoreStarted) < miniTransitionTimeout {
		return true
	}
	return m.finishMiniRestore(g, now)
}
func (m *miniPlayerState) endMiniGeometry(g miniWindowGeometry, workArea mygo.Rectangle, now time.Time) {
	if !m.mini {
		return
	}
	wasMax, wasTop, pinned := m.miniWasMax, m.miniWasTop, m.miniPin
	normal, hasNormal := m.miniNormal, m.miniNormalValid
	// Clear active mini state before native callbacks: no late
	// unmaximize/resize event can trigger another mini resize.
	*m = miniPlayerState{}
	if g == nil {
		return
	}
	g.SetMinimumSize(normalWindowMinW, normalWindowMinH)
	if pinned != wasTop {
		g.SetAlwaysOnTop(wasTop)
	}
	if !hasNormal {
		// Restore even if the user exited before the initial async unmaximize.
		if wasMax {
			g.Maximize()
		}
		return
	}
	m.miniRestoreBounds = clampMiniNormal(normal, workArea)
	m.miniRestoreMax = wasMax
	m.miniRestoreStarted = now
	if g.IsMaximized() {
		// Native maximize controls remain accessible in mini mode. Unmaximize
		// before restoring a size, or GTK may ignore the size request.
		m.miniRestoreStage = "unmaximize"
		g.Unmaximize()
		return
	}
	m.finishMiniRestore(g, now)
}

func (a *app) miniGeometry() miniWindowGeometry {
	if a.win == nil {
		return nil
	}
	return a.win
}

func (a *app) toggleMini() {
	if a.mini {
		a.exitMini()
		return
	}
	// Commands may be available in immersive state. Do not race a native
	// fullscreen transition; keep that state separate from mini geometry.
	if a.immersive || a.win != nil && a.win.IsFullScreen() {
		a.notice = "Exit fullscreen before opening the mini player"
		a.until = time.Now().Add(2400 * time.Millisecond)
		a.refresh()
		return
	}
	// Do not hide an active confirmation/modal. Other page, panel, query,
	// selected track, editor draft and queue context are left untouched.
	if a.modal {
		return
	}
	a.beginMiniGeometry(a.miniGeometry(), time.Now())
	a.refresh()
}

func (a *app) exitMini() {
	if !a.mini {
		return
	}
	var area mygo.Rectangle
	if a.win != nil && a.miniNormalValid {
		area = mygo.Screen.DisplayMatching(a.miniNormal).WorkArea
	}
	a.endMiniGeometry(a.miniGeometry(), area, time.Now())
	a.refresh()
}

func (a *app) pollMini(c *ui.Context) {
	if a.pollMiniGeometry(a.miniGeometry(), time.Now()) {
		c.After(50 * time.Millisecond)
	}
}

// Compact transfer text avoids a second full-height notification row and
// never invents a percentage when Telegram has not reported a total.
func miniTelegramStatus(t *tgState) string {
	if t.want == "" || t.playKey == "" {
		return ""
	}
	if t.playFileID == 0 {
		return "Resolving Telegram audio…"
	}
	p := t.transferProgress
	if p.total <= 0 {
		if p.downloaded <= 0 {
			return "Downloading…"
		}
		return "Downloading " + healthSize(p.downloaded)
	}
	percent := 100 * min(1, max(0, float64(p.downloaded)/float64(p.total)))
	if p.estimated {
		return fmt.Sprintf("Downloading ~%.0f%%", percent)
	}
	return fmt.Sprintf("Downloading %.0f%%", percent)
}

func (s screen) miniView() {
	c := s.c
	t := s.songs[s.Last]
	transfer := miniTelegramStatus(&s.tg)
	offline := s.Last != "" && s.libraryRootUnavailable(s.Last)
	status := transfer
	copying := s.telegramExportJob != nil && !s.telegramExportJob.completed && !s.telegramExportJob.canceled
	if status == "" && copying {
		status = "Saving local copy…"
	}
	if offline {
		status = "Music folder offline"
		if transfer != "" {
			status = "Offline, " + strings.ToLower(transfer)
		} else if copying {
			status = "Offline, saving local copy…"
		}
	}
	shownKey := s.Last
	if t.Title == "" && transfer != "" {
		shownKey = s.tg.playKey
		t = s.songs[shownKey]
	}
	pos, d, action := s.playbackSnapshot()
	if status == "" {
		for _, prefix := range []string{"Could not play", "Audio download failed", "Reconnect Telegram", "Reconnect the Telegram", "Telegram download canceled", "Wait for the selected local cache", "This audio points"} {
			if strings.HasPrefix(s.msg, prefix) {
				status = s.msg
				break
			}
		}
	}
	if status == "" {
		if _, _, pending, active := s.abLoopState.points(s.player); pending || active {
			status = "A–B loop"
			if pending {
				status = "A–B start marked"
			}
		}
	}
	w, _ := c.Size()
	ui.Column(c).Fill().Background(s.bg).Center().Children(func() {
		ui.Column(c.Key("mini-player")).Width(min(460, max(0, w-12))).Padding(14).Gap(10).Background(s.paper).Radius(18).Children(func() {
			ui.Row(c).Gap(11).AlignItems(ui.Center).Children(func() {
				art := s.artwork
				if art == nil && shownKey != "" {
					art = s.sleeve(t, false)
				}
				if art != nil {
					ui.Image(c, art).Size(58, 58).Shrink(0).Radius(10).Fit(ui.Cover).Label("Mini player artwork")
				} else {
					ui.Row(c).Size(42, 58).Shrink(0).Center().Children(func() { ui.Icon(c, symbols["Nada"]).Size(28, 28).TextColor(s.mut) })
				}
				ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
					title := t.Title
					if title == "" {
						title = "Nothing playing"
					}
					s.text(title).Font("Onest Bold").FontSize(15)
					if t.Artist != "" {
						s.text(t.Artist).TextColor(s.mut).FontSize(12)
					}
					if status != "" {
						s.text(status).TextColor(s.mut).FontSize(11).Tooltip(status)
					}
				})
				if transfer != "" {
					cancel := ui.Row(c.Key("mini-cancel-download")).Size(34, 38).Radius(8).Center().Label("Cancel download").Tooltip("Cancel Telegram download").Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.cancelTelegramTransfer(); s.msg = "Telegram download canceled." })
					if cancel.Hovered() {
						cancel.Background(s.soft)
					}
					cancel.Children(func() { ui.Icon(c, symbols["Close"]).Size(16, 16).TextColor(s.ink) })
				} else if copying {
					cancel := ui.Row(c.Key("mini-cancel-copy")).Size(34, 38).Radius(8).Center().Label("Cancel local copy").Tooltip("Cancel local copy").Cursor(ui.CursorPointer).Focusable().OnClick(s.cancelTelegramExport)
					if cancel.Hovered() {
						cancel.Background(s.soft)
					}
					cancel.Children(func() { ui.Icon(c, symbols["Close"]).Size(16, 16).TextColor(s.ink) })
				} else {
					// Pin is an explicit action. The requested state may be
					// ignored by some Wayland compositors.
					pin := ui.Row(c.Key("mini-pin")).Size(34, 38).Radius(8).Center().Label("Mini pin").Tooltip("Keep mini player above other windows (where supported)").Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.toggleMiniPin(s.miniGeometry()) })
					if s.miniPin {
						pin.Background(s.sel)
					} else if pin.Hovered() {
						pin.Background(s.soft)
					}
					pin.Children(func() { ui.Icon(c, symbols["Mini pin"]).Size(16, 16).TextColor(s.ink) })
				}
				s.button("Restore player", "", false, s.exitMini)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				s.text(clock(pos)).TextColor(s.mut).FontSize(11)
				v := pos.Seconds()
				seek := s.slider("Seek", &v, max(1, d.Seconds())).Grow(1)
				if seek.Changed() && d > 0 {
					s.seekTo(time.Duration(v * float64(time.Second)))
				}
				s.seekPreview(seek, d)
				s.text(clock(d)).TextColor(s.mut).FontSize(11)
			})
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				s.button("Previous", "", false, func() { s.step(-1) })
				radius := float32(14)
				if action == "Play" {
					radius = 22
				}
				ui.Row(c).Size(44, 44).Center().Background(s.ink).Radius(radius).Label(action).Focusable().Cursor(ui.CursorPointer).OnClick(s.toggle).Children(func() { ui.Icon(c, symbols[action]).Size(21, 21).TextColor(s.paper) })
				s.button("Next", "", false, func() { s.step(1) })
				ui.Spacer(c)
				ui.Icon(c, symbols["Volume"]).Size(16, 16).TextColor(s.mut)
				v := s.Volume
				if s.slider("Volume", &v, 1).Width(min(92, max(52, w*.2))).Changed() {
					s.changeVolume(v)
				}
			})
		})
	})
}
