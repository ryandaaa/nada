package main

import (
	"bytes"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"slices"
	"strings"
)

func decode(data []byte) ui.ImageSource {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 25000000 {
		return nil
	}
	v, _ := ui.DecodeImage(data)
	return v
}
func (s screen) cover(path string) ui.ImageSource {
	if path == "" {
		return nil
	}
	if src, ok := s.images[path]; ok {
		return src
	}
	s.images[path] = nil
	if st, e := os.Stat(path); e == nil && st.Size() < 24<<20 {
		if b, e := os.ReadFile(path); e == nil {
			s.images[path] = decode(b)
		}
	}
	return s.images[path]
}
func (s screen) banner() {
	if p := s.current(); p != nil {
		if img := s.cover(p.Cover); img != nil {
			_, h := s.c.Size()
			ui.Image(s.c, img).Height(min(205, h*.24)).WidthPercent(100).Fit(ui.Cover).ObjectPosition(.5, float32(p.Offset))
		}
	}
}
func (s screen) action(label string, fn func()) {
	b := ui.Row(s.c.Key(label)).Height(36).Padding(0, 16).AlignItems(ui.Center).Radius(18).Background(s.soft).Label(label).Focusable().OnClick(fn)
	if (s.page == "Library" && (s.source == label || s.source == "" && label == "All sources")) || b.Hovered() {
		b.Background(s.bg)
	}
	b.Children(func() { s.text(label).FontSize(13) })
}
func (s screen) extra() bool {
	c := s.c
	if s.page == "New playlist" {
		s.head("New playlist")
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.TextInput(c, &s.draft).Font("Onest").Placeholder("Playlist name").TextColor(s.ink).Background(s.soft).Height(42).Grow(1).Radius(12).AutoFocus()
			s.action("Create", func() {
				name := strings.TrimSpace(s.draft)
				if name == "" {
					s.msg = "Enter a name."
					return
				}
				for _, p := range s.Lists {
					if strings.EqualFold(p.Name, name) {
						s.msg = "That playlist already exists."
						return
					}
				}
				s.Lists = append(s.Lists, playlist{Name: name, Offset: .5})
				s.draft = ""
				s.save()
				s.nav("list:" + name)
			})
		})
		return true
	}
	if s.pick != "" {
		k := s.pick
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			s.text(s.songs[k].Title).Grow(1).Font("Onest Bold")
			s.action("Play next", func() {
				s.Queue = slices.DeleteFunc(s.Queue, func(v string) bool { return v == k })
				j := slices.Index(s.Queue, s.Last) + 1
				s.Queue = slices.Insert(s.Queue, j, k)
				s.pick = ""
				s.save()
			})
			s.action("Add to queue", func() {
				if !slices.Contains(s.Queue, k) {
					s.Queue = append(s.Queue, k)
				}
				s.pick = ""
				s.save()
			})
			s.button("Close", "", false, func() { s.pick = "" })
		})
		s.head("Add to playlist")
		ui.Scroll(c).Grow(1).Children(func() {
			for i, p := range s.Lists {
				s.action(p.Name, func() {
					if !slices.Contains(p.Songs, k) {
						s.Lists[i].Songs = append(p.Songs, k)
					}
					s.pick = ""
					s.save()
				})
			}
			if len(s.Lists) == 0 {
				s.text("Create a playlist from the sidebar first.")
			}
		})
		return true
	}
	if s.page == "Home" && s.query == "" {
		if len(s.Lists) == 0 {
			s.action("New playlist", func() { s.nav("New playlist") })
		} else {
			s.head("Your playlists")
			ui.Row(c).Gap(18).Children(func() {
				for _, p := range s.Lists[:min(3, len(s.Lists))] {
					ui.Column(c.Key(p.Name)).Grow(1).Basis(0).Gap(9).Label(p.Name).OnClick(func() { s.nav("list:" + p.Name) }).Children(func() {
						if img := s.cover(p.Cover); img != nil {
							ui.Image(c, img).WidthPercent(100).AspectRatio(2.4).Fit(ui.Cover).ObjectPosition(.5, float32(p.Offset)).Radius(12)
						}
						s.text(p.Name).Font("Onest Bold")
					})
				}
			})
		}
	}
	if p := s.current(); p != nil {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			s.button("Play", "", true, func() {
				if ids := s.visible(); len(ids) > 0 {
					s.play(ids[0])
				}
			})
			s.action("Cover", func() {
				paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose a JPEG or PNG"})
				if e != nil {
					s.msg = e.Error()
				} else if len(paths) > 0 {
					delete(s.images, paths[0])
					if s.cover(paths[0]) == nil {
						s.msg = "Choose a smaller JPEG or PNG."
						return
					}
					p.Cover = paths[0]
					p.Offset = .5
					s.save()
				}
			})
			if p.Cover != "" {
				if ui.Slider(c, &p.Offset, 0, 1).Label("Reposition").Width(120).Changed() {
					s.save()
				}
				s.action("Remove cover", func() { p.Cover = ""; s.save() })
			}
		})
	}
	return false
}
func (s screen) rowActions(k string) {
	if s.current() != nil || s.page == "Queue" {
		s.button("Remove", "", false, func() {
			remove := func(v string) bool { return v == k }
			if p := s.current(); p != nil {
				p.Songs = slices.DeleteFunc(p.Songs, remove)
			} else {
				s.Queue = slices.DeleteFunc(s.Queue, remove)
			}
			s.save()
		})
	} else {
		s.button("Add", "", false, func() { s.pick = k })
	}
}
