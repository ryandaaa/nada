package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLucideEmbeddedIcons(t *testing.T) {
	if len(symbols) != len(lucideNames)+1 {
		t.Fatalf("symbol map includes an unexpected or duplicate entry: %d", len(symbols))
	}
	license, err := lucideFiles.ReadFile("licenses/lucide.txt")
	if err != nil || !bytes.Contains(license, []byte("ISC License")) ||
		!bytes.Contains(license, []byte("The MIT License")) {
		t.Fatal("missing upstream permission notices", err)
	}
	original := readLucide("heart")
	filled := filledLucideHeart()
	if bytes.Equal(original, filled) || !bytes.Equal(original,
		bytes.Replace(filled, []byte(`fill="currentColor"`), []byte(`fill="none"`), 1)) {
		t.Fatal("filled heart deviates from original geometry")
	}
	names := make([]string, 0, len(symbols))
	for name, icon := range symbols {
		if icon == nil || len(icon.Unsupported()) != 0 {
			t.Fatalf("unsupported geometry in %q: %v", name, icon)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	height := 48*((len(names)+6)/7) + 4
	fonts()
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
								ui.Icon(c, symbols[name]).Size(24, 24).TextColor(ink).Label(name)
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

func TestLucideNativeViews(t *testing.T) {
	fonts()
	for _, dark := range []bool{false, true} {
		a := fixture(3)
		a.NoOnlineArt = true
		a.Dark = dark
		a.nav("Library")
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		tt := ui.NewTester(a.view, 1280, 820)
		for _, label := range []string{"Play", "Queue", "Search music"} {
			if _, ok := tt.Find(label); !ok {
				t.Fatal("missing native control", label)
			}
		}
		take := func(view string) {
			if dir := os.Getenv("NADA_LUCIDE_SCREEN"); dir != "" {
				snapshot(t, tt, filepath.Join(dir, fmt.Sprintf("39-Lucide-%s-%s.png", view, mode)))
			}
		}
		take("Library")
		a.show("Queue")
		tt.Frame()
		tt.Advance(time.Second)
		if _, ok := tt.Find("Close"); !ok {
			t.Fatal("queue close absent")
		}
		take("Queue")
		a.show("")
		tt.Frame()
		tt.Advance(time.Second)
		a.openSettings("Library")
		tt.Frame()
		if _, ok := tt.Find("Add folder"); !ok {
			t.Fatal("settings controls absent")
		}
		take("Settings")
	}
}
