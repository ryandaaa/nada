package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestCanvasTextContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ink, mut := ui.Hex("#19202b"), ui.Hex("#596579")
		paper, soft, sel := ui.Hex("#fafbfe"), ui.Hex("#edf0f6"), ui.Hex("#ffffff")
		if dark {
			ink, mut = ui.Hex("#f1f4fa"), ui.Hex("#a6afbd")
			paper, soft, sel = ui.Hex("#16181d"), ui.Hex("#272d38"), ui.Hex("#29292c")
		}
		for _, bg := range []ui.Color{paper, soft, sel} {
			if inkContrast(bg, ink) < 4.5 || inkContrast(bg, mut) < 4.5 {
				t.Fatal("neutral text contrast", dark, bg, inkContrast(bg, mut))
			}
		}
		check := func(bg ui.Color) {
			t.Helper()
			if inkContrast(bg, ink) < 4.5 || inkContrast(bg, readableMuted(bg, mut, ink)) < 4.5 {
				t.Fatal("canvas contrast", dark, bg, inkContrast(bg, readableMuted(bg, mut, ink)))
			}
		}
		for _, p := range canvasPresets {
			if dark {
				check(ui.Hex(p.Dark))
			} else {
				check(ui.Hex(p.Light))
			}
		}
		// Representative pastel endpoints and intermediate hue combinations.
		for _, r := range []uint8{0, 64, 128, 192, 255} {
			for _, g := range []uint8{0, 64, 128, 192, 255} {
				for _, b := range []uint8{0, 64, 128, 192, 255} {
					check(pastelColor(dark, ui.RGB(r, g, b)))
				}
			}
		}
	}
}
