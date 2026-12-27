package assets

import (
	"bytes"
	"github.com/egoist/mygo/ui"
	"sort"
	"testing"
)

func TestLucideEmbeddedIcons(t *testing.T) {
	if len(Symbols) != len(LucideNames)+1 {
		t.Fatalf("symbol map includes an unexpected or duplicate entry: %d", len(Symbols))
	}
	license, err := LucideFiles.ReadFile("licenses/lucide.txt")
	if err != nil || !bytes.Contains(license, []byte("ISC License")) ||
		!bytes.Contains(license, []byte("The MIT License")) {
		t.Fatal("missing upstream permission notices", err)
	}
	original := ReadLucide("heart")
	filled := FilledLucideHeart()
	if bytes.Equal(original, filled) || !bytes.Equal(original,
		bytes.Replace(filled, []byte(`fill="currentColor"`), []byte(`fill="none"`), 1)) {
		t.Fatal("filled heart deviates from original geometry")
	}
	names := make([]string, 0, len(Symbols))
	for name, icon := range Symbols {
		if icon == nil || len(icon.Unsupported()) != 0 {
			t.Fatalf("unsupported geometry in %q: %v", name, icon)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	height := 48*((len(names)+6)/7) + 4
	RegisterFonts()
	for _, dark := range []bool{false, true} {
		bg, ink := ui.Hex("#ffffff"), ui.Hex("#000000")
		if dark {
			bg, ink = ink, bg
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Size(560, float32(height)).Background(bg).Gap(4).Children(func() {
				for i := 0; i < len(names); i += 7 {
					ui.Row(c).Gap(4).Children(func() {
						for _, name := range names[i:min(i+7, len(names))] {
							ui.Row(c).Size(72, 44).Center().Children(func() {
								ui.Icon(c, Symbols[name]).Size(24, 24).TextColor(ink).Label(name)
							})
						}
					})
				}
			})
		}, 560, height)
		img := tt.Image()
		counts := map[string]int{}
		for _, name := range names {
			b, ok := tt.Find(name)
			if !ok {
				t.Fatal("Missing hit-test/icon", name)
			}
			n := 0
			for y := int(b.Y); y < int(b.Y+b.H); y++ {
				for x := int(b.X); x < int(b.X+b.W); x++ {
					r, g, bl, _ := img.At(x, y).RGBA()
					if dark && r+g+bl > 3*0x6000 || !dark && r+g+bl < 3*0xa000 {
						n++
					}
				}
			}
			if n < 12 {
				t.Fatalf("%s did not render (%d foreground pixels, dark=%v)", name, n, dark)
			}
			counts[name] = n
		}
		if counts["Filled"] <= counts["Liked Songs"] {
			t.Fatal("filled heart did not visually fill")
		}
	}
}
