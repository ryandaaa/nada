package main

import (
	"bytes"

	"github.com/egoist/mygo/ui"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"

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
func (s screen) action(label string, fn func()) {
	b := ui.Row(s.c.Key(label)).Height(42).Cursor(ui.CursorPointer).Padding(0, 16).AlignItems(ui.Center).Radius(18).Background(s.soft).Label(label).Focusable().OnClick(fn)
	if (s.page == "Library" && (s.source == label || s.source == "" && label == "All sources")) || b.Hovered() {
		b.Background(s.bg)
	}
	b.Children(func() { s.text(label).FontSize(13) })
}
func (s screen) extra() bool {
	c := s.c
	if s.page == "New playlist" {
		s.head("New playlist")
		s.button("Import", "Import playlist", false, s.importM3U)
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
		if s.msg != "" {
			s.text(s.msg).TextColor(s.mut)
		}
		return true
	}
	if s.page == "Home" && s.query == "" {
		s.home()
	}
	return false
}
