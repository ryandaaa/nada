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
		a.songs[x] = track{v[0], v[1], v[2], time.Duration(175+(i*57+71)%129) * time.Second}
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
		a.Lists = append(a.Lists, playlist{title, cover, a.paths[i : i+5], .5})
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
	render("06-Light", "Home", false)
	render("04-Local", "Library", false)
	render("04-Telegram", "Telegram", true)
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
	render("06-Dark", "Home", true)
	if !p.Playing() {
		t.Fatal("playback failed")
	}
	a.immersive = true
	render("05-Immersive", "Home", true)
	p.Pause()
	if p.Playing() {
		t.Fatal("pause failed")
	}
}
