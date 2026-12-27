package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo/ui"
	"hash/fnv"
	"image"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type browserState struct {
	onlineArtState
	motion, fade      time.Time
	mx, my            float32
	sceneKey          string
	scene, prior      ui.ImageSource
	sceneFallback     bool
	stageLyricsHidden bool
	stageLyricKey     string
	stageLyricIndex   int
	stageLyricList    ui.ListState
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

func getArtContext(ctx context.Context, address string) []byte {
	if ctx.Err() != nil {
		return nil
	}
	client := http.Client{Timeout: 7 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if ctx.Err() != nil || len(via) > 4 || !allowedArtURL(r.URL) ||
			len(via) == 0 || artHostGroup(r.URL.Hostname()) != artHostGroup(via[0].URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		// Do not leak the search query to a redirect destination.
		r.Header.Del("Referer")
		return nil
	}}
	r, e := http.NewRequestWithContext(ctx, "GET", address, nil)
	if e != nil || !allowedArtURL(r.URL) {
		return nil
	}
	r.Header.Set("User-Agent", "Nada/0.3 (+https://github.com/ryandaaa/nada)")
	resp, e := client.Do(r)
	if e != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || ctx.Err() != nil || !allowedArtURL(resp.Request.URL) {
		return nil
	}
	typ := resp.Header.Get("Content-Type")
	limit := int64(maxOnlineArtBytes)
	if resp.Request.URL.Hostname() == "itunes.apple.com" {
		limit = maxArtSearchBytes
	} else if !strings.HasPrefix(typ, "image/") {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || int64(len(b)) > limit || ctx.Err() != nil {
		return nil
	}
	return b
}
func allowedArtURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443") && allowed(u.Hostname())
}
func artHostGroup(host string) string {
	switch {
	case host == "itunes.apple.com":
		return "itunes"
	case strings.HasSuffix(host, ".mzstatic.com"):
		return "apple-art"
	case host == "picsum.photos" || strings.HasSuffix(host, ".picsum.photos"):
		return "picsum"
	default:
		return ""
	}
}
func allowed(host string) bool { return artHostGroup(host) != "" }

func matched(t track, b []byte) string {
	var results struct {
		Results []struct{ TrackName, ArtistName, ArtworkUrl100 string }
	}
	if len(b) > maxArtSearchBytes || json.Unmarshal(b, &results) != nil {
		return ""
	}
	for _, m := range results.Results {
		if strings.EqualFold(t.Title, m.TrackName) && strings.EqualFold(t.Artist, m.ArtistName) {
			address := strings.Replace(m.ArtworkUrl100, "100x100bb", "1600x1600bb", 1)
			u, e := url.Parse(address)
			if e == nil && allowedArtURL(u) && strings.HasSuffix(u.Hostname(), ".mzstatic.com") {
				return address
			}
		}
	}
	return ""
}
func backdropContext(ctx context.Context, t track, dir string, fetch artFetcher) ui.ImageSource {
	if ctx.Err() != nil {
		return nil
	}
	t.Artist = strings.TrimSuffix(t.Artist, " - Topic")
	seed := fnv.New64a()
	fmt.Fprint(seed, t.Artist, "\x00", t.Title)
	name := fmt.Sprintf("%d", seed.Sum64())
	file := name + ".jpg"
	if b := readArtCache(ctx, dir, file); len(b) > 0 {
		if src := decode(b); src != nil && ctx.Err() == nil {
			return src
		}
	}
	var b []byte
	if t.Artist != "" && t.Title != "" {
		link := matched(t, fetchOnlineArt(ctx, fetch, "https://itunes.apple.com/search?entity=song&limit=6&term="+url.QueryEscape(t.Artist+" "+t.Title)))
		if ctx.Err() != nil {
			return nil
		}
		if link != "" {
			b = fetchOnlineArt(ctx, fetch, link)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if cfg, _, e := image.DecodeConfig(bytes.NewReader(b)); e != nil || cfg.Width < 1000 {
		b = fetchOnlineArt(ctx, fetch, "https://picsum.photos/seed/"+name+"/2560/1440")
	}
	if ctx.Err() != nil {
		return nil
	}
	src := decode(b)
	if src != nil && ctx.Err() == nil {
		_ = writeArtCache(ctx, dir, file, b)
	}
	if ctx.Err() != nil {
		return nil
	}
	return src
}
func (s screen) loadScene() {
	if s.sceneKey == s.Last {
		return
	}
	s.cancelOnlineScene()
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
	if k == "" {
		return
	}
	parent, generation, fetch, dispatch, ok := s.onlineArtSession()
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.sceneCancel = cancel
	t := s.songs[k]
	dir := s.dir
	go func() {
		src := backdropContext(ctx, t, dir, fetch)
		if src == nil || ctx.Err() != nil {
			return
		}
		dispatch(func() {
			if s.onlineArtCurrent(ctx, generation) && s.immersive && s.Last == k && s.sceneKey == k {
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
	if s.sceneKey != s.Last {
		s.resetStageLyrics()
	}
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
		if s.stageLyricsVisible() {
			// Keep timed text legible on bright photographs without adding a
			// separate panel/card over the artwork.
			if w >= 1000 {
				ui.Row(c).Absolute().Top(0).Left(0).Size(w, h).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .56), 90)
			} else {
				ui.Row(c).Absolute().Top(0).Left(0).Size(w, h).Gradient(ui.RGBA(0, 0, 0, .52), ui.Transparent, 180)
			}
		}
		if opacity > 0 {
			ui.Row(c).Absolute().Top(22).Right(26).Gap(8).Opacity(opacity).AlignItems(ui.Center).Children(func() {
				s.stageLyricButton()
				ui.Row(c).Background(s.soft).Radius(24).Children(func() { s.button("Close", "", false, func() { s.full(false) }) })
			})
		}
		size := min(w*.17, h*.24, 240)
		width := w * .85
		if s.stageLyricsVisible() {
			if w >= 1000 {
				width = w * .45
				s.stageLyrics(w*.46, max(120, h-min(float32(170), max(float32(82), h*.16))-138), false)
			} else {
				width = w * .90
				size = min(size, 105)
				s.stageLyrics(w*.90, max(80, h-340), true)
			}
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
