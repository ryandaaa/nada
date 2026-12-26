package main

import (
	"bytes"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScreens(t *testing.T) {
	dir := os.Getenv("NADA_RENDER")
	if dir == "" {
		t.Skip()
	}
	a := newApp("")
	for i, x := range []string{"Drift|Mira Vale|Stillwater", "Northern Lights|Haven|Altitude", "Half Awake|Elio North|After Hours", "Slow Motion|Arden|Sunfade", "Tidal|Low Coast|Oceans", "Canopy|Runa|In Bloom", "Morning Train|Arden|Sunfade", "Coastline|Low Coast|Oceans", "Bloom|Runa|In Bloom", "Night Drive|Elio North|After Hours", "Cirrus|Haven|Altitude"} {
		v := strings.Split(x, "|")
		a.paths = append(a.paths, x)
		a.songs[x] = track{Title: v[0], Artist: v[1], Album: v[2], Length: time.Duration(175+(i*57+71)%129) * time.Second}
	}
	a.Last = a.paths[0]
	a.Likes[a.Last] = true
	a.Likes[a.paths[4]] = true
	for i, title := range []string{"Late night", "On the road", "Deep focus"} {
		paths, _ := filepath.Glob(filepath.Join(os.Getenv("FIXTURES"), []string{"15196*jpg", "15005*jpg", "14419*jpg"}[i]))
		cover := ""
		if len(paths) > 0 {
			cover = paths[0]
		}
		a.Lists = append(a.Lists, playlist{Name: title, Cover: cover, Songs: a.paths[i : i+5], Offset: .5})
	}
	render := func(name, page string, dark bool) {
		a.nav(page)
		a.Dark = dark
		tt := ui.NewTester(a.view, 1280, 820)
		f, e := os.Create(filepath.Join(dir, name+".png"))
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = png.Encode(f, tt.Image()); e != nil {
			t.Fatal(e)
		}
	}
	a.Queue = a.paths
	a.Position = 74 * time.Second
	render("07-Home", "Home", false)
	keep := a.Lists
	a.Lists = nil
	render("07-Empty", "Home", false)
	a.Lists = keep
	render("07-Settings", "Settings", true)
	render("12-Library", "Library", false)

	a.nav("Home")
	b := silence()
	p, e := audio.OpenStream(bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	p.SetLoop(true).Play()
	defer p.Close()
	a.player = p
	a.artwork = screen{app: a}.cover(a.Lists[0].Cover)
	p.Seek(450 * time.Millisecond)
	render("07-Player", "Home", true)
	if !p.Playing() {
		t.Fatal("playback failed")
	}
	a.Lists = keep[:1]
	one := ui.NewTester(a.view, 1904, 1012)
	card, ok := one.Find("Playlist: Late night")
	if !ok {
		t.Fatal("single card")
	}
	one.Move(card.X+42, card.Y+35)
	one.Advance(time.Second)
	snapshot(t, one, filepath.Join(dir, "12-One.png"))
	a.Lists = keep
	a.show("Now playing")
	render("08-NowPlaying", "Library", false)
	old := a.songs[a.Last]
	art := a.artwork
	a.artwork = nil
	a.Slim = true
	a.songs[a.Last] = track{Title: "Lovestruck (Ravekri Remix)", Artist: "Kihara!", Year: 2021, Length: 202 * time.Second, Quality: quality("MP3", 192, 48000)}
	render("17-Light", "Home", false)
	a.Dark = true
	snapshot(t, ui.NewTester(a.view, 1520, 960), filepath.Join(dir, "17-Dark.png"))
	a.Slim = false
	snapshot(t, ui.NewTester(a.view, 1520, 960), filepath.Join(dir, "17-Expanded.png"))
	a.songs[a.Last] = old
	a.artwork = art
	a.show("Queue")
	render("08-Queue", "Home", true)
	a.show("")
	render("10-Playlist", "list:Late night", false)
	a.Lists[0].Songs = nil
	render("10-Empty", "list:Late night", true)
	a.Lists[0].Songs = a.paths[:5]
	a.nav("Library")
	screen{app: a}.openPicker(a.Last)
	a.opened = time.Now().Add(-time.Second)
	tt := ui.NewTester(a.view, 1280, 820)
	f, err := os.Create(filepath.Join(dir, "11-Picker.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a.modal = false
	a.selected = map[string]bool{a.paths[0]: true, a.paths[1]: true}
	screen{app: a}.openPicker("")
	a.opened = time.Now().Add(-time.Second)
	snapshot(t, ui.NewTester(a.view, 850, 650), filepath.Join(dir, "12-Multi.png"))
	a.modal = false
	a.immersive = true
	a.sceneKey = a.Last
	a.scene = screen{app: a}.cover(a.Lists[1].Cover)
	render("09-Fullscreen", "Home", true)
	p.Pause()
	if p.Playing() {
		t.Fatal("pause failed")
	}
}

func snapshot(t *testing.T, tt *ui.Tester, name string) {
	f, e := os.Create(name)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
