package app

import (
	"fmt"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Render the actual UI, not a mockup, at the smallest supported window and
// common desktop widths. Controls are located through MyGo's hit-test tree.
func TestNativeLayoutSweep(t *testing.T) {
	assets.RegisterFonts()
	for _, screenSize := range []struct {
		w, h int
		zoom float32
	}{{780, 610, 1}, {780, 610, 2}, {1280, 820, 1.25}, {1920, 1080, 1.5}} {
		for _, dark := range []bool{false, true} {
			a := fixture(3)
			a.NoOnlineArt = true
			a.Zoom = screenSize.zoom
			a.Dark = dark
			a.artwork = a.sleeve(a.songs[a.Last], false)
			a.nav("Library")
			tt := ui.NewTester(a.view, screenSize.w, screenSize.h)
			mode := "light"
			if dark {
				mode = "dark"
			}
			check := func(labels ...string) {
				t.Helper()
				for _, label := range labels {
					box, ok := tt.Find(label)
					if !ok || box.W <= 0 || box.H <= 0 || box.X < 0 || box.Y < 0 || box.X+box.W > float32(screenSize.w)+1 || box.Y+box.H > float32(screenSize.h)+1 {
						t.Fatalf("%dx%d %.2f %s %s off-screen: %#v (%v)", screenSize.w, screenSize.h, screenSize.zoom, mode, label, box, ok)
					}
				}
			}
			take := func(page string) {
				t.Helper()
				if d := os.Getenv("NADA_LAYOUT_AUDIT"); d != "" {
					snapshot(t, tt, filepath.Join(d, fmt.Sprintf("layout-%dx%d-%.2f-%s-%s.png", screenSize.w, screenSize.h, screenSize.zoom, mode, page)))
				}
			}
			check("Play", "Queue", "Search music")
			take("library")
			a.show("Queue")
			tt.Frame()
			tt.Advance(time.Second)
			check("Close")
			take("queue")
			a.show("")
			tt.Frame()
			tt.Advance(time.Second)
			a.openSettings("Library")
			tt.Frame()
			check("Settings Library", "Add folder", "Open files")
			take("settings")
		}
	}
}
