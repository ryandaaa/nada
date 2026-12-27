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

func TestLucideNativeViews(t *testing.T) {
	assets.RegisterFonts()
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
