package main

import (
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"time"
)

type spectrumSettings struct {
	SpectrumEnabled bool
}
type spectrumPlaybackState struct {
	audioSpectrum         *spectrumControl
	currentSpectrum       *spectrumTap
	spectrumSuppressUntil time.Time
}

func (a *app) spectrumControl() *spectrumControl {
	if a.audioSpectrum == nil {
		a.audioSpectrum = &spectrumControl{}
		a.audioSpectrum.SetEnabled(a.SpectrumEnabled)
	}
	return a.audioSpectrum
}
func (a *app) setSpectrum(on bool) {
	a.SpectrumEnabled = on
	a.spectrumControl().SetEnabled(on)
	a.save()
	a.refresh()
}
func makeSpectrumPlayer(d audio.Decoder, ctl *spectrumControl) (*audio.Player, *spectrumTap) {
	if ctl != nil {
		if tap, err := newSpectrumTap(d, ctl); err == nil {
			return audio.NewPlayer(tap), tap
		}
	}
	return audio.NewPlayer(d), nil
}

func (a *app) currentSpectrumBands() ([spectrumBands]float32, bool) {
	if !a.SpectrumEnabled || a.currentSpectrum == nil || a.player == nil || a.fadeActive ||
		a.abLoopState.activeFor(a.player) || a.repeatMode() == repeatOne || time.Now().Before(a.spectrumSuppressUntil) {
		return [spectrumBands]float32{}, false
	}
	// Tap positions belong to the actual player's source timeline. This
	// is the combined clock for a compatible gapless run, not UI-relative.
	return a.currentSpectrum.SpectrumAt(a.player.Position())
}

func (s screen) spectrumPreferences() {
	ui.Row(s.c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("Immersive source spectrum").Grow(1)
		s.option("Off", !s.SpectrumEnabled, func() { s.setSpectrum(false) })
		s.option("On", s.SpectrumEnabled, func() { s.setSpectrum(true) })
	})
	s.text("Shows decoded audio frequencies in fullscreen. Not a mixed-output meter.").TextColor(s.mut).FontSize(12)
}

func (s screen) stageSpectrum() {
	if !s.SpectrumEnabled {
		return
	}
	bands, ok := s.currentSpectrumBands()
	if !ok {
		return
	} // no fake idle animation, silence or unavailable history
	ui.Column(s.c).FillWidth().MaxWidth(350).Gap(5).Label("Source spectrum").Children(func() {
		ui.Row(s.c).FillWidth().Height(54).Draw(func(p *ui.Painter, r ui.Rect) {
			gap := 3.0
			w := (float64(r.W) - gap*float64(spectrumBands-1)) / float64(spectrumBands)
			if w < 1 {
				return
			}
			for i, v := range bands {
				if v <= 0 {
					continue
				}
				h := float32(v) * r.H
				x := r.X + float32(float64(i)*(w+gap))
				p.Fill(ui.Rect{X: x, Y: r.Y + r.H - h, W: float32(w), H: h}, ui.RGBA(230, 237, 250, 0.8), min(2, float32(w)/2))
			}
		})
		s.text("Source spectrum").FontSize(11).TextColor(s.mut)
	})
}
