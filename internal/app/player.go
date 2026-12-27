package app

import (
	"github.com/dhowden/tag"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"image"
	"nada/internal/assets"

	"os"
	"time"
)

func (a *app) loadArt(path string) {
	a.loadLyrics(a.Last, path)
	if a.artworkKey != a.Last {
		a.tint = ui.Transparent
		a.artwork = nil
		a.artworkKey = a.Last
	}
	a.queueArtwork("current", a.Last, path)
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
			src, a.tint = artworkSample(pic.Data)
			return src
		}
	}
	return nil
}
func (s screen) slider(label string, v *float64, limit float64) ui.Element {
	el := ui.SliderBase(s.c.Key(label), v, 0, limit).Label(label).Height(26)
	ratio := float32(min(1, max(0, *v/limit)))
	color := ui.Hex("#294465")
	if s.immersive {
		color = s.ink
	} else if s.Dark {
		color = ui.Hex("#b9d7ff")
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
		if x > r.X+6 {
			p.Fill(ui.Rect{X: r.X, Y: y - h/2, W: x - r.X - 6, H: h}, color, 4)
		}
		p.Fill(ui.Rect{X: x - 2, Y: y - 11, W: 4, H: 22}, color, 2)
	})
}
func (s screen) playbackSnapshot() (pos, d time.Duration, action string) {
	c := s.c
	t := s.songs[s.Last]
	pos, d = s.Position, t.Length
	action = "Play"
	if p := s.player; p != nil {
		pos = s.trackPosition()
		d = s.trackDuration()
		if p.Playing() {
			action = "Pause"
			c.After(250 * time.Millisecond)
			if !s.stateStore.blocked && time.Since(s.lastSave) > 10*time.Second {
				s.saveTransport()
				s.lastSave = time.Now()
			}
		}
		if e := audio.Err(); e != nil {
			s.msg = e.Error()
		}
	}
	return
}

func (s screen) footer() {
	s.telegramExportView()
	s.telegramTransferView()
	c := s.c
	t := s.songs[s.Last]
	pos, d, action := s.playbackSnapshot()
	w, _ := c.Size()
	bar := ui.Row(c).Height(100).Label("Playback bar")
	if s.immersive {
		bar.Padding(0, 22, 0, 6)
	} else {
		bar.Margin(panelGap, -panelGap, 0, -14).Background(s.paper).Radius(23, 23, 0, 0).Padding(0, 22)
	}
	bar.AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Row(c).Grow(1).Basis(0).Gap(12).AlignItems(ui.Center).Children(func() {
			if !s.immersive && s.artwork != nil && w > 800 {
				ui.Image(c, s.artwork).Size(54, 54).Fit(ui.Cover).Radius(9).OnClick(func() { s.switchPanel("Now playing") })
			}
			ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() {
				if s.immersive {
					return
				}
				if t.Title == "" {
					s.text("Nothing playing").TextColor(s.mut)
				} else {
					s.text(t.Title).Font("Onest Bold").OnClick(func() { s.switchPanel("Now playing") })
					s.text(t.Artist).TextColor(s.mut).FontSize(13)
				}
			})
			if !s.immersive && t.Title != "" && w > 900 {
				s.heart(s.Last)
			}
		})
		ui.Column(c).Grow(1.7).Basis(0).MinWidth(250).Gap(3).Children(func() {
			ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Gap(10).Children(func() {
				s.button("Shuffle", "", s.Shuffle, s.changeShuffle)
				s.button("Previous", "", false, func() { s.step(-1) })
				radius := float32(24)
				if action == "Pause" {
					radius = 14
				}
				ui.Row(c).Size(46, 46).Center().Background(s.ink).Radius(radius).Label(action).Focusable().OnClick(s.toggle).Children(func() { ui.Icon(c, assets.Symbols[action]).Size(23, 23).TextColor(s.paper) })
				s.button("Next", "", false, func() { s.step(1) })
				s.repeatControl()
			})
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				s.text(clock(pos)).FontSize(12).TextColor(s.mut)
				if a, b, pending, active := s.abLoopState.points(s.player); pending || active {
					label := "A " + abClock(a)
					if active {
						label += " to B " + abClock(b)
					}
					s.text("A–B").FontSize(12).TextColor(s.ink).Tooltip(label + " (click to clear)").Cursor(ui.CursorPointer).Focusable().Label("Clear A–B loop").OnClick(s.clearABLoop)
				}
				v := pos.Seconds()
				seek := s.slider("Seek", &v, max(1, d.Seconds())).Grow(1)
				if seek.Changed() && d > 0 {
					s.seekTo(time.Duration(v * 1e9))
				}
				s.seekPreview(seek, d)
				s.text(clock(d)).FontSize(12).TextColor(s.mut)
			})
		})
		ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Center).Justify(ui.End).Gap(10).Children(func() {
			if w > 1050 || s.sleepAtEnd || !s.sleepUntil.IsZero() {
				s.sleepControl()
			}
			if w > 1000 && !s.immersive {
				s.button("Lyrics", "", s.panel == "Lyrics", func() { s.switchPanel("Lyrics") })
			}
			if w > 1240 && !s.immersive {
				s.button("Mini player", "", false, s.toggleMini)
			}
			if w > 820 {
				s.button("Expand", "", s.immersive, func() { s.full(!s.immersive) })
			}
			if w > 670 {
				s.button("Queue", "", s.panel == "Queue", func() { s.switchPanel("Queue") })
			}
			if s.slider("Volume", &s.Volume, 1).Width(min(110, w*.1)).Changed() {
				s.cancelCrossfade()
				if s.player != nil {
					s.player.SetVolume(s.playVolume(s.Last))
				}
				s.saveTransport()
			}
		})
	})
}

func tintImage(img image.Image) ui.Color {
	if img == nil {
		return ui.Transparent
	}
	var r, g, b, count float64
	rect := img.Bounds()
	for x := rect.Min.X; x < rect.Max.X; x += max(1, rect.Dx()/16) {
		for y := rect.Min.Y; y < rect.Max.Y; y += max(1, rect.Dy()/16) {
			rr, gg, bb, alpha := img.At(x, y).RGBA()
			if alpha < 8192 {
				continue
			}
			// Prefer meaningful chromatic pixels, without ignoring neutrals or
			// letting a transparent corner darken the whole canvas.
			red, green, blue := float64(rr)/float64(alpha), float64(gg)/float64(alpha), float64(bb)/float64(alpha)
			weight := .35 + max(red, green, blue) - min(red, green, blue)
			r += red * weight
			g += green * weight
			b += blue * weight
			count += weight
		}
	}
	if count == 0 {
		return ui.Transparent
	}
	return ui.RGB(uint8(r/count*255), uint8(g/count*255), uint8(b/count*255))
}

func (s screen) seekPreview(seek ui.Element, d time.Duration) {
	if d <= 0 {
		return
	}
	x, _, over := seek.PointerPosition()
	r := seek.Bounds()
	if !over || r.W < 1 {
		return
	}
	ratio := min(1, max(0, x/r.W))
	ui.Overlay(s.c, func() {
		ui.Row(s.c).Absolute().Left(min(max(4, r.X+x-28), func() float32 { w, _ := s.c.Size(); return w - 62 }())).Top(max(0, r.Y-32)).Size(56, 26).Radius(8).Center().Background(s.ink).Label("Seek preview").Children(func() { s.text(clock(time.Duration(float64(d) * float64(ratio)))).TextColor(s.paper).FontSize(12) })
	})
}

func (s screen) repeatControl() {
	c := s.c
	mode := s.repeatMode()
	b := ui.Row(c.Key("repeat-mode")).Size(37, 38).Radius(8).Center().Label("Repeat").Tooltip("Repeat: " + mode).Cursor(ui.CursorPointer).Focusable().OnClick(s.changeRepeat)
	if mode != repeatOff {
		b.Background(s.sel)
	} else if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() {
		name := "Repeat"
		if mode == repeatOne {
			name = "Repeat one"
		}
		ui.Icon(c, assets.Symbols[name]).Size(17, 17).TextColor(s.ink)
	})
}
