package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

func inkLuminance(c ui.Color) float64 {
	linear := func(x uint8) float64 {
		v := float64(x) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}
func inkContrast(a, b ui.Color) float64 {
	x, y := inkLuminance(a), inkLuminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// Keep secondary text quieter than primary ink without sacrificing
// legibility on an artwork-derived pastel. Neutral surfaces already use
// their own foreground; this only adjusts the small sidebar heading.
func readableMuted(bg, muted, ink ui.Color) ui.Color {
	if inkContrast(bg, muted) >= 4.5 {
		return muted
	}
	for i := 1; i <= 20; i++ {
		candidate := muted.Mix(ink, float32(i)/20)
		if inkContrast(bg, candidate) >= 4.5 {
			return candidate
		}
	}
	return ink
}

func (s screen) sidebarMuted() ui.Color { return readableMuted(s.bg, s.mut, s.ink) }
