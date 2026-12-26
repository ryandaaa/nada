package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"hash/fnv"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type browserState struct {
	motion, fade  time.Time
	mx, my        float32
	sceneKey      string
	scene, prior  ui.ImageSource
	sceneFallback bool
}

func squareImage(data []byte) image.Image {
	cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 25000000 {
		return nil
	}
	img, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return nil
	}
	r := img.Bounds()
	side := min(r.Dx(), r.Dy())
	x, y := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	if sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		img = sub.SubImage(image.Rect(x, y, x+side, y+side))
	}
	return img
}

func square(data []byte) ui.ImageSource {
	if img := squareImage(data); img != nil {
		return ui.NewBitmap(img)
	}
	return nil
}

func artworkSample(data []byte) (ui.ImageSource, ui.Color) {
	if img := squareImage(data); img != nil {
		return ui.NewBitmap(img), tintImage(img)
	}
	return nil, ui.Transparent
}

func getArt(address string) []byte {
	client := http.Client{Timeout: 7 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.Scheme != "https" || !allowed(r.URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	r, e := http.NewRequest("GET", address, nil)
	if e != nil || !allowed(r.URL.Hostname()) {
		return nil
	}
	r.Header.Set("User-Agent", "Nada/0.3 (+https://github.com/ryandaaa/nada)")
	resp, e := client.Do(r)
	if e != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	typ := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(typ, "image/") && r.URL.Hostname() != "itunes.apple.com" {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if e != nil {
		return nil
	}
	return b
}
func allowed(host string) bool {
	return host == "itunes.apple.com" || strings.HasSuffix(host, ".mzstatic.com") || host == "picsum.photos" || strings.HasSuffix(host, ".picsum.photos")
}
func matched(t track, b []byte) string {
	var results struct {
		Results []struct{ TrackName, ArtistName, ArtworkUrl100 string }
	}
	if json.Unmarshal(b, &results) != nil {
		return ""
	}
	for _, m := range results.Results {
		if strings.EqualFold(t.Title, m.TrackName) && strings.EqualFold(t.Artist, m.ArtistName) {
			address := strings.Replace(m.ArtworkUrl100, "100x100bb", "1600x1600bb", 1)
			u, e := url.Parse(address)
			if e == nil && u.Scheme == "https" && strings.HasSuffix(u.Hostname(), ".mzstatic.com") {
				return address
			}
		}
	}
	return ""
}
func backdrop(t track, dir string) ui.ImageSource {
	t.Artist = strings.TrimSuffix(t.Artist, " - Topic")
	seed := fnv.New64a()
	fmt.Fprint(seed, t.Artist, "\x00", t.Title)
	name := fmt.Sprintf("%d", seed.Sum64())
	file := filepath.Join(dir, "scenes", name+".jpg")
	if b, e := os.ReadFile(file); e == nil {
		if src := decode(b); src != nil {
			return src
		}
	}
	var b []byte
	if t.Artist != "" && t.Title != "" {
		link := matched(t, getArt("https://itunes.apple.com/search?entity=song&limit=6&term="+url.QueryEscape(t.Artist+" "+t.Title)))
		if link != "" {
			b = getArt(link)
		}
	}
	if cfg, _, e := image.DecodeConfig(bytes.NewReader(b)); e != nil || cfg.Width < 1000 {
		b = getArt("https://picsum.photos/seed/" + name + "/2560/1440")
	}
	src := decode(b)
	if src != nil && os.MkdirAll(filepath.Dir(file), 0700) == nil {
		os.WriteFile(file, b, 0600)
	}
	return src
}
func (s screen) loadScene() {
	if s.sceneKey == s.Last {
		return
	}
	k := s.Last
	s.sceneKey = k
	s.prior = s.scene
	s.scene = s.artwork
	s.sceneFallback = false
	if s.scene == nil && k != "" {
		s.scene = s.sleeve(s.songs[k], false)
		s.sceneFallback = true
	}
	s.fade = time.Now()
	if s.NoOnlineArt || s.dir == "" || k == "" {
		return
	}
	t := s.songs[k]
	dir := s.dir
	go func() {
		src := backdrop(t, dir)
		if src == nil {
			return
		}
		mygo.RunOnMain(func() {
			if s.immersive && s.Last == k && !s.NoOnlineArt {
				s.prior = s.scene
				s.scene = src
				s.sceneFallback = false
				s.fade = time.Now()
				s.refresh()
			}
		})
	}()
}
func (s screen) stage() {
	s.loadScene()
	c := s.c
	w, h := c.Size()
	s.Dark = true
	s.paper = ui.Hex("#151822")
	s.ink = ui.Hex("#ffffff")
	s.mut = ui.Hex("#c9cdd6")
	s.soft = ui.RGBA(255, 255, 255, .15)
	s.sel = ui.RGBA(255, 255, 255, .24)
	base := ui.Column(c).Fill().Background(s.bg.Mix(s.paper, .65))
	x, y, over := base.PointerPosition()
	if s.motion.IsZero() || over && (x != s.mx || y != s.my) {
		s.motion = time.Now()
		s.mx = x
		s.my = y
	}
	show := time.Since(s.motion) < 3*time.Second || !over || y > h-116
	if show {
		c.After(300 * time.Millisecond)
	}
	opacity := base.Animate("controls", flag(show), 220*time.Millisecond)
	base.Children(func() {
		fade := min(1, float32(time.Since(s.fade).Seconds()/.72))
		if c.Preferences().ReduceMotion || s.prior == nil {
			fade = 1
		}
		if fade < 1 {
			ui.Image(c, s.prior).Absolute().Top(0).Left(0).Size(w, h).Fit(ui.Cover)
			c.After(16 * time.Millisecond)
		} else {
			s.prior = nil
		}
		if s.scene != nil {
			ui.Image(c, s.scene).Absolute().Top(0).Left(0).Size(w, h).Fit(ui.Cover).Opacity(fade)
		}
		ui.Row(c).Absolute().Top(0).Left(0).Size(w, h).Gradient(ui.RGBA(0, 0, 0, .06), ui.RGBA(5, 9, 18, .94), 180)
		ui.Row(c).Absolute().Top(0).Left(0).Size(w, h).Gradient(ui.RGBA(0, 0, 0, .36), ui.Transparent, 90)
		if opacity > 0 {
			ui.Row(c).Absolute().Top(22).Right(26).Background(s.soft).Radius(24).Opacity(opacity).Children(func() { s.button("Close", "", false, func() { s.full(false) }) })
		}
		size := min(w*.17, h*.24, 240)
		width := w * .85
		if s.lyricsTimed && len(s.lyrics) > 0 {
			width = w * .56
			ui.Column(c).Absolute().Right(w * .045).Top(h * .36).Width(w * .34).Children(s.lines)
		}
		ui.Row(c).Absolute().Left(w * .05).Bottom(max(120, h*.14)).Width(width).AlignItems(ui.End).Gap(24).Children(func() {
			if s.artwork != nil {
				ui.Image(c, s.artwork).Size(size, size).Radius(14).Fit(ui.Cover)
			}
			ui.Column(c).Grow(1).Basis(0).Gap(6).Padding(0, 0, 5).Children(func() {
				t := s.songs[s.Last]
				ui.Text(c, t.Title).Font("Onest Bold").TextColor(s.ink).FontSize(min(68, w*.045)).MaxLines(2)
				s.text(t.Artist).FontSize(min(25, w*.023)).TextColor(s.mut)
				s.stageSpectrum()
			})
		})
		if opacity > 0 {
			ui.Column(c).Absolute().Bottom(0).Left(0).Width(w).Opacity(opacity).Padding(0, 18).Children(func() { s.footer() })
		}
	})
}
