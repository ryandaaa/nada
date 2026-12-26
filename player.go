package main

import (
	"bytes"
	"github.com/dhowden/tag"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"image"
	"math"
	"os"
	"time"
)

func (a *app) loadArt(path string) {
	a.lyrics = lyrics(path)
	a.tint = ui.Transparent
	a.artwork = a.albumArt(path)
}
func (a *app) albumArt(path string) (src ui.ImageSource) {
	defer func() { recover() }()
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	if m, e := tag.ReadFrom(f); e == nil {
		if pic := m.Picture(); pic != nil && len(pic.Data) < 24<<20 {
			src = decode(pic.Data)
			if src != nil {
				a.tint = tint(pic.Data)
			}
			return src
		}
	}
	return nil
}
func (s screen) stage() {
	ui.Column(s.c).Grow(1).Center().Gap(14).Background(s.paper).Radius(23, 0, 0, 23).Children(func() {
		_, h := s.c.Size()
		d := min(400, h*.46)
		if len(s.lyrics) > 0 {
			d = h * .26
		}
		if s.artwork != nil {
			ui.Image(s.c, s.artwork).Size(d, d).Fit(ui.Cover).Radius(20)
		} else {
			ui.Icon(s.c, symbols["Nada"]).Size(90, 90).TextColor(s.mut)
		}
		t := s.songs[s.Last]
		s.head(t.Title)
		s.text(t.Artist)
		if len(s.lyrics) > 0 {
			s.lines()
		}
		s.button("Close", "", false, func() { s.immersive = false })
	})
}
func (s screen) slider(label string, v *float64, limit float64, wave bool) ui.Element {
	el := ui.SliderBase(s.c.Key(label), v, 0, limit).Label(label).Height(26)
	ratio := float32(min(1, max(0, *v/limit)))
	color := ui.Hex("#294465")
	if s.Dark {
		color = ui.Hex("#b9d7ff")
	}
	phase := 0.
	if wave && !s.c.Preferences().ReduceMotion {
		phase = float64(time.Now().UnixMilli()%1800) * math.Pi / 900
		s.c.After(33 * time.Millisecond)
	}
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X + 2 + (r.W-4)*ratio
		y := r.Y + r.H/2
		h := float32(8)
		if label == "Volume" {
			h = 5
		}
		if x+6 < r.X+r.W {
			p.Fill(ui.Rect{X: x + 6, Y: y - h/2, W: r.X + r.W - x - 6, H: h}, s.mut, 4)
		}
		if wave {
			fy := func(u float32) float32 { return y + 3*float32(math.Sin(float64(u-r.X)*math.Pi/12-phase)) }
			for u := r.X; u < x-7; u += 2 {
				p.Line(u, fy(u), u+2, fy(u+2), 3, color)
			}
		} else if x > r.X+6 {
			p.Fill(ui.Rect{X: r.X, Y: y - h/2, W: x - r.X - 6, H: h}, color, 4)
		}
		p.Fill(ui.Rect{X: x - 2, Y: y - 11, W: 4, H: 22}, color, 2)
	})
}
func (s screen) footer() {
	c := s.c
	t := s.songs[s.Last]
	pos, d := s.Position, t.Length
	action := "Play"
	if p := s.player; p != nil {
		pos = p.Position()
		d = p.Duration()
		if p.Playing() {
			action = "Pause"
			c.After(250 * time.Millisecond)
			if time.Since(s.lastSave) > 10*time.Second {
				s.save()
				s.lastSave = time.Now()
			}
		}
		if e := audio.Err(); e != nil {
			s.msg = e.Error()
		}
	}
	w, _ := c.Size()
	ui.Row(c).Height(100).Padding(0, 22, 0, 6).AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Row(c).Grow(1).Basis(0).Gap(12).AlignItems(ui.Center).Children(func() {
			if s.artwork != nil && w > 800 {
				ui.Image(c, s.artwork).Size(54, 54).Fit(ui.Cover).Radius(9).OnClick(func() { s.immersive = true })
			}
			ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() {
				if t.Title == "" {
					s.text("Nothing playing").TextColor(s.mut)
				} else {
					s.text(t.Title).Font("Onest Bold")
					s.text(t.Artist).TextColor(s.mut).FontSize(13)
				}
			})
			if t.Title != "" && w > 900 {
				s.button("Liked Songs", "", s.Likes[s.Last], func() { s.like(s.Last) })
			}
		})
		ui.Column(c).Grow(1.7).Basis(0).MinWidth(250).Gap(3).Children(func() {
			ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Gap(10).Children(func() {
				s.button("Shuffle", "", s.Shuffle, func() { s.Shuffle = !s.Shuffle; s.save() })
				s.button("Previous", "", false, func() { s.step(-1) })
				radius := float32(24)
				if action == "Pause" {
					radius = 14
				}
				ui.Row(c).Size(46, 46).Center().Background(s.ink).Radius(radius).Label(action).Focusable().OnClick(s.toggle).Children(func() { ui.Icon(c, symbols[action]).Size(23, 23).TextColor(s.paper) })
				s.button("Next", "", false, func() { s.step(1) })
				s.button("Repeat", "", s.Repeat, func() {
					s.Repeat = !s.Repeat
					if s.player != nil {
						s.player.SetLoop(s.Repeat)
					}
					s.save()
				})
			})
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				s.text(clock(pos)).FontSize(12).TextColor(s.mut)
				v := pos.Seconds()
				if s.slider("Seek", &v, max(1, d.Seconds()), action == "Pause").Grow(1).Changed() && s.player != nil {
					s.player.Seek(time.Duration(v * 1e9))
				}
				s.text(clock(d)).FontSize(12).TextColor(s.mut)
			})
		})
		ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Center).Justify(ui.End).Gap(10).Children(func() {
			if w > 820 {
				s.button("Expand", "", s.immersive, func() { s.immersive = !s.immersive })
			}
			if w > 670 {
				s.button("Queue", "", s.page == "Queue", func() { s.immersive = false; s.nav("Queue") })
			}
			if s.slider("Volume", &s.Volume, 1, false).Width(min(110, w*.1)).Changed() && s.player != nil {
				s.player.SetVolume(s.Volume)
			}
		})
	})
}

func tint(data []byte) ui.Color {
	img, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return ui.Transparent
	}
	var r, g, b, count uint64
	rect := img.Bounds()
	for x := rect.Min.X; x < rect.Max.X; x += max(1, rect.Dx()/16) {
		for y := rect.Min.Y; y < rect.Max.Y; y += max(1, rect.Dy()/16) {
			rr, gg, bb, _ := img.At(x, y).RGBA()
			r += uint64(rr)
			g += uint64(gg)
			b += uint64(bb)
			count++
		}
	}
	if count == 0 {
		return ui.Transparent
	}
	return ui.RGB(uint8(r/count>>8), uint8(g/count>>8), uint8(b/count>>8))
}
