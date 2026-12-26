package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// Playback controls are independent of the saved volume and ReplayGain.
// A zero value (including settings created by older Nada versions) means
// regular playback speed, original pitch, and a centered stereo image.
type playbackSettings struct {
	PlaybackRate float64
	PitchShift   bool
	Balance      float64
}

const playbackMinRate = 0.5
const playbackMaxRate = 2.0

func validPlaybackRate(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= playbackMinRate && v <= playbackMaxRate
}

func normalizePlaybackRate(v float64) float64 {
	if !validPlaybackRate(v) {
		return 1
	}
	return v
}

func normalizeBalance(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return min(max(-1, v), 1)
}

func (p playbackSettings) rate() float64    { return normalizePlaybackRate(p.PlaybackRate) }
func (p playbackSettings) balance() float64 { return normalizeBalance(p.Balance) }

func (p playbackSettings) apply(player *audio.Player) {
	if player == nil {
		return
	}
	rate := p.rate()
	// Ordinary 1x playback never needs WSOLA processing. The preference
	// still remains selected so future speed changes retain the pitch.
	player.SetPreservesPitch(rate != 1 && !p.PitchShift).
		SetSpeed(rate).
		SetPan(p.balance())
}

// applyPlaybackControls is called whenever the app creates a new player.
func (a *app) applyPlaybackControls(player *audio.Player) {
	a.playbackSettings.apply(player)
}

func (a *app) setPlaybackRate(rate float64) {
	if normalizePlaybackRate(rate) != a.playbackSettings.rate() {
		a.detachGapless()
	}
	a.cancelCrossfade()
	a.PlaybackRate = normalizePlaybackRate(rate)
	a.applyPlaybackControls(a.player)
	a.save()
	a.refresh()
}

func (a *app) setPreservePitch(preserve bool) {
	a.cancelCrossfade()
	a.PitchShift = !preserve
	a.applyPlaybackControls(a.player)
	a.save()
	a.refresh()
}

func (a *app) setStereoBalance(balance float64) {
	a.cancelCrossfade()
	a.Balance = normalizeBalance(balance)
	a.applyPlaybackControls(a.player)
	a.save()
	a.refresh()
}

func formatPlaybackRate(v float64) string {
	return fmt.Sprintf("%gx", normalizePlaybackRate(v))
}

func stereoPanLabel(v float64) string {
	v = normalizeBalance(v)
	pct := int(math.Round(math.Abs(v) * 100))
	if pct == 0 {
		return "Centered"
	}
	if v < 0 {
		return fmt.Sprintf("Left %d%%", pct)
	}
	return fmt.Sprintf("Right %d%%", pct)
}

func (s screen) playbackPreferences() {
	c := s.c
	s.text("Playback speed").Font("Onest Bold").FontSize(13)
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		for _, rate := range []float64{.5, .75, 1, 1.25, 1.5, 1.75, 2} {
			s.option(formatPlaybackRate(rate), s.playbackSettings.rate() == rate, func() {
				s.setPlaybackRate(rate)
			})
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("Preserve pitch when changing speed").Grow(1)
		label := "Preserve pitch"
		on := !s.PitchShift
		if on {
			label = "Pitch preserved"
		}
		s.option(label, on, func() { s.setPreservePitch(!on) })
	})
	s.text("Stereo pan").Font("Onest Bold").FontSize(13)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("L").FontSize(12).TextColor(s.mut)
		v := s.playbackSettings.balance()
		balance := s.panSlider(&v).Grow(1).MaxWidth(280)
		if balance.Changed() {
			// Small snap-to-center region for exact neutral placement.
			bal := v
			if math.Abs(bal) <= .025 {
				bal = 0
			}
			s.setStereoBalance(bal)
		}
		s.text("R").FontSize(12).TextColor(s.mut)
		s.text(stereoPanLabel(s.playbackSettings.balance())).FontSize(12).TextColor(s.mut).Width(88)
		s.option("Center", s.playbackSettings.balance() == 0, func() { s.setStereoBalance(0) })
	})
}

// A pan control has a center detent and fills from the neutral point,
// unlike a volume slider which fills from zero.
func (s screen) panSlider(v *float64) ui.Element {
	el := ui.SliderBase(s.c.Key("Stereo pan slider"), v, -1, 1).Label("Stereo pan slider").Height(26)
	ratio := float32((normalizeBalance(*v) + 1) / 2)
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		lo := r.X + 2
		hi := max(lo, r.X+r.W-2)
		mid := (lo + hi) / 2
		at := lo + (hi-lo)*ratio
		y := r.Y + r.H/2
		accent := ui.Hex("#294465")
		if s.Dark {
			accent = ui.Hex("#b9d7ff")
		}
		p.Fill(ui.Rect{X: lo, Y: y - 2, W: hi - lo, H: 4}, s.mut, 2)
		if d := float32(math.Abs(float64(at - mid))); d > 1 {
			p.Fill(ui.Rect{X: min(at, mid), Y: y - 3, W: d, H: 6}, accent, 3)
		}
		p.Fill(ui.Rect{X: mid - 1, Y: y - 7, W: 2, H: 14}, s.mut, 1)
		p.Fill(ui.Rect{X: at - 2, Y: y - 10, W: 4, H: 20}, accent, 2)
	})
}
