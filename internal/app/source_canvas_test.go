package app

import (
	"github.com/egoist/mygo/ui"
	"image"
	"image/color"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSourceDropdown(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.paths = append(a.paths, "tg:1")
	a.songs["tg:1"] = track{Title: "Telegram track"}
	a.nav("Library")
	tt := ui.NewTester(a.view, 1220, 800)
	if _, ok := tt.Find("Telegram"); ok {
		t.Fatal("source options visible before opening")
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Music source")
	if !a.sourceOpen {
		t.Fatal("dropdown not open")
	}
	if dir := os.Getenv("NADA_MILESTONE"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "18-Source-Dropdown.png"))
	}
	click("Telegram")
	if a.source != "Telegram" || a.sourceOpen || len(a.visible()) != 1 || a.visible()[0] != "tg:1" {
		t.Fatal(a.source, a.sourceOpen, a.visible())
	}
	click("Music source")
	click("Local")
	if a.source != "Local" || len(a.visible()) != 3 {
		t.Fatal(a.source, a.visible())
	}
	click("Music source")
	tt.Key(0, ui.KeyEscape)
	if a.sourceOpen || a.page != "Library" || a.source != "Local" {
		t.Fatal("escape changed page or filter")
	}
	click("Music source")
	if !a.sourceOpen {
		t.Fatal("reopen")
	}
	tt.ClickAt(750, 500)
	if a.sourceOpen {
		t.Fatal("outside press failed")
	}
	click("Music source")
	click("All sources")
	if a.source != "" || len(a.visible()) != 4 {
		t.Fatal(a.source, a.visible())
	}
	click("Music source")
	r, _ := tt.Find("Music source")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if a.sourceOpen {
		t.Fatal("second click should close")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !a.sourceOpen {
		t.Fatal("keyboard did not open list")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.sourceOpen || a.source != "Local" {
		t.Fatal("keyboard selection", a.source, a.sourceOpen)
	}
}

func TestCanvasColors(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.dir = t.TempDir()
	// Test with art present, not with an external image or media service.
	img := image.NewNRGBA(image.Rect(0, 0, 30, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 30; x++ {
			img.Set(x, y, color.NRGBA{R: 40, G: 140, B: 75, A: 255})
		}
	}
	a.artwork = ui.NewBitmap(img)
	a.tint = tintImage(img)
	green := a.canvasColor()
	if green == canvasBase(false) || green.G <= green.R {
		t.Fatal("art tint", green)
	}
	a.tint = ui.RGB(170, 25, 45)
	if a.canvasColor() == green {
		t.Fatal("artwork change ignored")
	}
	a.CanvasMode = "Sage"
	fixed := a.canvasColor()
	a.tint = ui.RGB(20, 80, 220)
	if a.canvasColor() != fixed {
		t.Fatal("preset changed with artwork")
	}
	a.Dark = true
	if a.canvasColor() == fixed {
		t.Fatal("no dark equivalent")
	}
	a.save()
	restored := newApp(a.dir)
	if restored.CanvasMode != "Sage" || restored.canvasColor() != a.canvasColor() {
		t.Fatal("not persisted")
	}
	a.artwork = nil
	a.CanvasMode = "Artwork"
	a.NoOnlineArt = true
	if a.artworkTint().A == 0 || a.requested[slot(a.songs[a.Last])] {
		t.Fatal("offline cover / unexpected fetch")
	}
	a.Last = ""
	if a.canvasColor() != canvasBase(true) {
		t.Fatal("no-art fallback")
	}
	a.Last = "one"
	a.Dark = false
	a.nav("Settings")
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("Canvas Lavender"); err != nil {
		t.Fatal(err)
	}
	if a.CanvasMode != "Lavender" {
		t.Fatal(a.CanvasMode)
	}
	if dir := os.Getenv("NADA_MILESTONE"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "18-Canvas-Settings.png"))
	}
}

func TestNowPlayingScrollWithoutThumb(t *testing.T) {
	a := fixture(1)
	a.PanelWidth = 500
	a.show("Now playing")
	tt := ui.NewTester(a.view, 1520, 680)
	tt.Advance(time.Second)
	cover, ok := tt.Find("Fullscreen artwork")
	if !ok {
		t.Fatal("cover missing")
	}
	r, _ := tt.Find("Now playing content")
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 320)
	tt.Advance(time.Second)
	after, ok := tt.Find("Fullscreen artwork")
	if !ok {
		return
	} // Offscreen is also evidence that the large art scrolled away.
	if after.Y >= cover.Y && after.H >= cover.H {
		t.Fatalf("wheel did not scroll: %v -> %v", cover, after)
	}
}

func TestMilestone18Screens(t *testing.T) {
	dir := os.Getenv("NADA_MILESTONE")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	a := fixture(3)
	a.songs["one"] = track{Title: "Winter Crossing", Artist: "Mira Vale", Album: "Stillwater", Quality: quality("MP3", 192, 48000), Length: 200 * time.Second}
	a.songs["two"] = track{Title: "Northern Shore", Artist: "Haven", Length: 172 * time.Second}
	a.songs["three"] = track{Title: "Blue Hour", Artist: "Arden", Length: 228 * time.Second}
	a.Lists[0].Name = "Late night"
	a.Lists[1].Name = "On the road"
	a.Lists[2].Name = "Deep focus"
	files, _ := assets.Photos.ReadDir("sleeves")
	data, _ := assets.Photos.ReadFile("sleeves/" + files[4].Name())
	a.artwork, a.tint = artworkSample(data)
	a.show("Now playing")
	a.PanelWidth = 370
	a.nav("Library")
	a.CanvasMode = "Artwork"
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		tt := ui.NewTester(a.view, 1520, 960)
		tt.Advance(time.Second)
		name := "18-Light.png"
		if dark {
			name = "18-Dark.png"
		}
		snapshot(t, tt, filepath.Join(dir, name))
		if err := tt.Click("Music source"); err != nil {
			t.Fatal(err)
		}
		name = "18-Source-Light.png"
		if dark {
			name = "18-Source-Dark.png"
		}
		snapshot(t, tt, filepath.Join(dir, name))
		tt.Key(0, ui.KeyEscape)
	}
	a.show("")
	a.nav("Settings")
	a.CanvasMode = "Lavender"
	a.Dark = false
	snapshot(t, ui.NewTester(a.view, 1520, 960), filepath.Join(dir, "18-Canvas-Settings.png"))
}
