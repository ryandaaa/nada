package main

import (
	"github.com/egoist/mygo/ui"
	"math"
	"strings"
	"testing"
)

func TestSleeves(t *testing.T) {
	files, _ := photos.ReadDir("sleeves")
	if len(files) != len(stockIDs) {
		t.Fatal("missing bundled artwork")
	}
	d := t.TempDir()
	for i, f := range files {
		b, _ := photos.ReadFile("sleeves/" + f.Name())
		calls := 0
		for range 2 {
			src := stockPhoto(d, stockIDs[i], func(u string) []byte {
				calls++
				if !strings.HasPrefix(u, "https://picsum.photos/id/") {
					t.Fatal(u)
				}
				return b
			})
			if src == nil || calls != 1 {
				t.Fatal(f.Name(), calls)
			}
		}
	}
	a := newApp(d)
	a.NoOnlineArt = true
	song := track{Title: "Lovestruck (Ravekri Remix)"}
	if a.sleeve(song, true) == nil || a.requested[slot(song)] {
		t.Fatal("offline artwork")
	}
}
func TestSlimLayout(t *testing.T) {
	a := fixture(1)
	a.Slim = true
	tt := ui.NewTester(a.view, 1280, 820)
	for _, label := range []string{"Sidebar", "Home", "Search", "Library", "Liked Songs", "Settings", "Theme"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
		x := r.X + r.W/2
		delta := x - 36
		if label == "Theme" {
			delta = 1280 - 14 - x - r.Y - r.H/2
		}
		if math.Abs(float64(delta)) > 1 {
			t.Errorf("%s %v offset %v", label, r, delta)
		}
	}
}
