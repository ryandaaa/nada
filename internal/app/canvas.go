package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
)

type canvasPreset struct {
	Name, Light, Dark string
}

var canvasPresets = []canvasPreset{
	{"Mist", "#e1eaf5", "#202735"},
	{"Sage", "#dce9df", "#25352d"},
	{"Lavender", "#e8e1f4", "#302b40"},
	{"Rose", "#f2e0e7", "#3b2833"},
	{"Peach", "#f2e4d7", "#392e27"},
	{"Sky", "#dcecf5", "#243342"},
}

func (a *app) artworkTint() ui.Color {
	if a.artwork != nil {
		return a.tint
	}
	t, ok := a.songs[a.Last]
	if a.Last == "" || !ok {
		return ui.Transparent
	}
	// Reuse the same bundled or already-resolved online sleeve as Now
	// Playing. Theme selection never starts a new network request.
	a.sleeve(t, false)
	i := slot(t)
	if !a.NoOnlineArt && a.remoteStock[i] != nil {
		return a.remoteTint[i]
	}
	return a.stockTint[i]
}

func canvasMode(value string) string {
	for _, p := range canvasPresets {
		if value == p.Name {
			return value
		}
	}
	return "Artwork"
}

func canvasBase(dark bool) ui.Color {
	if dark {
		return ui.Hex(canvasPresets[0].Dark)
	}
	return ui.Hex(canvasPresets[0].Light)
}

func pastelColor(dark bool, art ui.Color) ui.Color {
	base := canvasBase(dark)
	if art.A == 0 {
		return base
	}
	// Normalize chroma rather than letting a dim photograph produce a
	// muddy gray canvas. A genuinely monochrome cover remains neutral.
	lo, hi := min(art.R, art.G, art.B), max(art.R, art.G, art.B)
	if hi-lo < 10 {
		return base
	}
	normalize := func(v uint8) uint8 {
		return uint8(100 + float32(v-lo)*100/float32(hi-lo))
	}
	tone := ui.RGB(normalize(art.R), normalize(art.G), normalize(art.B))
	if dark {
		return base.Mix(tone, .20)
	}
	return ui.Hex("#f1f3f7").Mix(tone, .36)
}

func (a *app) canvasColor() ui.Color {
	if canvasMode(a.CanvasMode) == "Artwork" {
		return pastelColor(a.Dark, a.artworkTint())
	}
	for _, p := range canvasPresets {
		if p.Name == a.CanvasMode {
			if a.Dark {
				return ui.Hex(p.Dark)
			}
			return ui.Hex(p.Light)
		}
	}
	return canvasBase(a.Dark)
}

func (s screen) canvasPreferences() {
	c := s.c
	s.text("Canvas color").Font("Onest Bold")
	ui.Row(c).Wrap().Gap(8).Children(func() {
		choice := func(name string, swatch ui.Color) {
			on := canvasMode(s.CanvasMode) == name
			b := ui.Row(c.Key("canvas:"+name)).Height(42).Radius(21).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(s.soft).Cursor(ui.CursorPointer).Label("Canvas " + name).Focusable().OnClick(func() { s.CanvasMode = name; s.save() })
			if on {
				b.Background(s.ink)
			}
			fg := s.ink
			if on {
				fg = s.paper
			}
			b.Children(func() {
				ui.Row(c).Size(20, 20).Radius(10).Background(swatch)
				s.text(name).TextColor(fg).FontSize(13)
				if on {
					ui.Icon(c, assets.Symbols["Check"]).Size(14, 14).TextColor(fg)
				}
			})
		}
		choice("Artwork", pastelColor(s.Dark, s.artworkTint()))
		for _, p := range canvasPresets {
			col := p.Light
			if s.Dark {
				col = p.Dark
			}
			choice(p.Name, ui.Hex(col))
		}
	})
}
