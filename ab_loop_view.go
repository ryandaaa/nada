package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

func abClock(at time.Duration) string {
	return fmt.Sprintf("%d:%05.2f", int(at/time.Minute), float64(at%time.Minute)/float64(time.Second))
}
func (a *app) clearABLoop() {
	if !a.abLoopState.hasMarkers(a.player) {
		return
	}
	a.abLoopState.clear(a.player, a.repeatMode() == repeatOne && !a.sleepAtEnd)
	a.crossfadeWatch()
	a.refresh()
}
func (a *app) setABStart() {
	a.syncGapless()
	if a.player == nil || a.trackDuration() < abLoopMinimum {
		a.msg = "Play or pause a track with a known duration first."
		return
	}
	if a.sleepAtEnd || !a.sleepUntil.IsZero() {
		a.msg = "Turn off the sleep timer before setting an A–B loop."
		return
	}
	pos := a.trackPosition()
	if pos > a.trackDuration()-abLoopMinimum {
		a.msg = "Set A at least 250 ms before the track ends."
		return
	}
	a.cancelCrossfade()
	a.detachGapless()
	if e := a.abLoopState.markA(a.player, pos); e != nil {
		a.msg = e.Error()
		return
	}
	a.msg = ""
	a.refresh()
}
func (a *app) setABEnd() {
	if a.sleepAtEnd || !a.sleepUntil.IsZero() {
		a.msg = "Turn off the sleep timer before setting an A–B loop."
		return
	}
	if e := a.abLoopState.markB(a.player, a.trackPosition()); e != nil {
		a.msg = e.Error()
		return
	}
	a.msg = ""
	a.saveTransport()
	a.refresh()
}
func (s screen) abLoopControls() {
	if s.player == nil || s.trackDuration() < abLoopMinimum {
		return
	}
	a, b, pending, active := s.abLoopState.points(s.player)
	ui.Row(s.c).Gap(7).Wrap().AlignItems(ui.Center).Children(func() {
		switch {
		case active:
			s.text("A " + abClock(a) + "  B " + abClock(b)).FontSize(12).TextColor(s.mut).Grow(1)
			s.action("Clear A–B", s.clearABLoop)
		case pending:
			s.text("A " + abClock(a)).FontSize(12).TextColor(s.mut).Grow(1)
			s.action("Set B", s.setABEnd)
			s.button("Close", "", false, s.clearABLoop)
		default:
			s.text("A–B loop").TextColor(s.mut).FontSize(12).Grow(1)
			s.action("Set A", s.setABStart)
		}
	})
}
func (s screen) drawABRange(p *ui.Painter, rect ui.Rect, d time.Duration) {
	a, b, pending, active := s.abLoopState.points(s.player)
	if d <= 0 || !pending && !active {
		return
	}
	start := rect.X + rect.W*float32(min(1, max(0, float64(a)/float64(d))))
	end := rect.X + rect.W*float32(min(1, max(0, float64(b)/float64(d))))
	ink := s.ink
	if active {
		p.Fill(ui.Rect{X: start, Y: rect.Y + 1, W: max(1, end-start), H: 2}, ink, 1)
		p.Fill(ui.Rect{X: start, Y: rect.Y + rect.H - 3, W: max(1, end-start), H: 2}, ink, 1)
		p.Fill(ui.Rect{X: end - 1, Y: rect.Y, W: 2, H: rect.H}, ink, 1)
	}
	p.Fill(ui.Rect{X: start - 1, Y: rect.Y, W: 2, H: rect.H}, ink, 1)
}
