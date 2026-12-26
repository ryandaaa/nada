package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"slices"
	"testing"
	"time"
)

func fixture(n int) *app {
	a := newApp("")
	a.paths = []string{"one", "two", "three"}
	a.Queue = slices.Clone(a.paths)
	a.Last = "one"
	for i, k := range a.paths {
		a.songs[k] = track{Title: k, Artist: "Artist", Length: time.Duration(i+1) * time.Minute}
	}
	for i := range n {
		a.Lists = append(a.Lists, playlist{Name: fmt.Sprintf("Set %d", i), Songs: []string{"one"}})
	}
	return a
}
func TestGridAndHeader(t *testing.T) {
	for _, width := range []int{780, 1280, 1920} {
		for _, zoom := range []float32{.75, 1, 1.5, 2} {
			for _, slim := range []bool{true, false} {
				for _, panel := range []string{"", "Queue"} {
					var first float32
					for _, n := range []int{0, 1, 2, 3, 5, 10} {
						a := fixture(n)
						a.Slim = slim
						a.Zoom = zoom
						a.show(panel)
						tt := ui.NewTester(a.view, width, 900)
						name := "Create playlist"
						if n > 0 {
							name = "Set 0"
						}
						box, ok := tt.Find("Playlist: " + name)
						if !ok || box.W > 361*zoom || box.W < 80 {
							t.Fatalf("%d %.2f %v %q %d %#v", width, zoom, slim, panel, n, box)
						}
						pos, ok := tt.Find("Details one")
						if !ok {
							t.Fatalf("no song %d %.2f %d", width, zoom, n)
						}
						if n == 0 {
							first = pos.Y
						} else if pos.Y != first {
							t.Fatalf("shift %.2f -> %.2f", first, pos.Y)
						}
					}
				}
			}
		}
	}
}
func TestPickerTransaction(t *testing.T) {
	a := fixture(2)
	a.Lists[1].Songs = nil
	a.nav("Library")
	a.query = "o"
	s := screen{app: a}
	s.openPicker("one")
	a.opened = time.Now().Add(-time.Second)
	tt := ui.NewTester(a.view, 1280, 820)
	click := func(k string) {
		t.Helper()
		if err := tt.Click(k); err != nil {
			t.Fatal(err)
		}
	}
	click("Select Set 1")
	tt.Key(0, ui.KeyEscape)
	if a.modal || len(a.Lists[1].Songs) > 0 || a.page != "Library" || a.query != "o" {
		t.Fatal("cancel", a.modal, a.page, a.query)
	}
	s.openPicker("one")
	a.opened = time.Now().Add(-time.Second)
	tt.Frame()
	click("Select Set 1")
	click("Done")
	if !slices.Equal(a.Lists[1].Songs, []string{"one"}) || a.modal {
		t.Fatal("commit", a.Lists, a.modal)
	}
	a.query = ""
	a.selected = map[string]bool{"one": true, "two": true}
	s.openPicker("")
	a.newName = "Extra"
	a.create()
	a.commitPicker()
	if !slices.Equal(a.Lists[2].Songs, []string{"one", "two"}) {
		t.Fatal(a.Lists)
	}
}
func TestQueueContext(t *testing.T) {
	a := fixture(2)
	a.nav("Library")
	a.query = "two"
	tt := ui.NewTester(a.view, 1250, 790)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.page != "Library" || a.panel != "Queue" || a.query != "two" {
		t.Fatal(a.page, a.panel, a.query)
	}
	tt.Key(0, ui.KeyEscape)
	if a.panel != "" || a.query != "two" {
		t.Fatal("context lost")
	}
	a.Queue = []string{"one", "two", "three"}
	a.Last = "two"
	if !slices.Equal(a.upNext(), []string{"three", "one"}) {
		t.Fatal(a.upNext())
	}
}
func TestSettingsScale(t *testing.T) {
	a := fixture(1)
	a.nav("Settings")
	tt := ui.NewTester(a.view, 1400, 920)
	if err := tt.Click("125%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Zoom != 1.25 {
		t.Fatal(a.Zoom)
	}
}
func TestMatchedArt(t *testing.T) {
	track := track{Title: "One", Artist: "Two"}
	result := []byte(`{"results":[{"trackName":"One","artistName":"Two","artworkUrl100":"https://is1-ssl.mzstatic.com/image/100x100bb.jpg"}]}`)
	if matched(track, result) != "https://is1-ssl.mzstatic.com/image/1600x1600bb.jpg" {
		t.Fatal("art")
	}
	track.Artist = "Different"
	if matched(track, result) != "" {
		t.Fatal("incorrect artist")
	}
}
func TestSelectionUI(t *testing.T) {
	a := fixture(1)
	a.nav("Library")
	tt := ui.NewTester(a.view, 1220, 800)
	if err := tt.ClickWith(ui.Ctrl, "Details one"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ClickWith(ui.Shift, "Details three"); err != nil {
		t.Fatal(err)
	}
	if len(a.selected) != 3 {
		t.Fatal("selection", a.selected, a.msg)
	}
}
func TestPanelEvents(t *testing.T) {
	a := fixture(3)
	tt := ui.NewTester(a.view, 1220, 800)
	if err := tt.Click("Playlist: Set 0"); err != nil {
		t.Fatal(err)
	}
	if a.current() == nil {
		t.Fatal("playlist")
	}
	if err := tt.Click("Details one"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "Track details" {
		t.Fatal(a.panel)
	}
	tt.Advance(time.Second)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "Queue" || a.current() == nil {
		t.Fatal(a.panel)
	}
}
func TestSingleCard(t *testing.T) {
	a := fixture(1)
	tt := ui.NewTester(a.view, 1904, 1012)
	r, _ := tt.Find("Playlist: Set 0")
	if r.W > 360 || r.H > 185 {
		t.Fatal(r)
	}
	tt.Move(r.X+50, r.Y+14)
	tt.Advance(time.Second)
	if _, ok := tt.Find("Play Set 0"); !ok {
		t.Fatal("no hover", tt.Texts())
	}
}

func TestNowPlayingInsets(t *testing.T) {
	for _, w := range []float32{296, 342, 500} {
		a := fixture(2)
		a.PanelWidth = w
		a.show("Now playing")
		tt := ui.NewTester(a.view, 1520, 960)
		cover, ok := tt.Find("Fullscreen artwork")
		body, found := tt.Find("Track details")
		if !ok || !found || cover.X != body.X || body.W != cover.W || body.Y-cover.Y-cover.H != 16 {
			t.Fatalf("cover %v details %v", cover, body)
		}
	}
	for hz, want := range map[int]string{48000: "48 kHz", 44100: "44.1 kHz"} {
		if quality("MP3", 192, hz) != [3]string{"MP3", "192 kbps", want} {
			t.Fatal(hz)
		}
	}
}

func TestPlaybackCard(t *testing.T) {
	for _, slim := range []bool{true, false} {
		a := fixture(2)
		a.Slim = slim
		a.show("Now playing")
		tt := ui.NewTester(a.view, 1520, 960)
		bar, ok := tt.Find("Playback bar")
		main, found := tt.Find("Main surface")
		right, exists := tt.Find("Right surface")
		toggle, _ := tt.Find("Sidebar")
		home, _ := tt.Find("Home")
		if !exists || right.X-main.X-main.W != 6 || 1520-right.X-right.W != 6 || bar.Y-right.Y-right.H != 6 || toggle.Y+toggle.H/2 != 22.5 || home.Y != 59 {
			t.Fatalf("right %v main %v toggle %v home %v", right, main, toggle, home)
		}
		if !ok || !found || bar.X != 0 || bar.W != 1520 || bar.Y+bar.H != 960 || bar.Y-main.Y-main.H != 6 {
			t.Fatalf("bar %v main %v", bar, main)
		}
	}
}
