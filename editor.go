package main

import (
	"cmp"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"time"
)

type editState struct {
	pickerState
	editing, removing, adding, positioning, more, desc bool
	nameEdit, descEdit, sortBy, notice                 string
	reverse                                            bool
	until                                              time.Time
	offset                                             float64
}

func (a *app) resetEdit() { a.editState = editState{} }
func (s screen) notify(note string) {
	s.notice = note
	s.until = time.Now().Add(2200 * time.Millisecond)
}
func (s screen) heading(title string) {
	ui.Row(s.c).AlignItems(ui.Center).Height(38).Gap(10).Children(func() {
		s.head(title)
		ui.Spacer(s.c)
		if len(s.selected) > 0 {
			s.action(fmt.Sprintf("Add %d to playlist", len(s.selected)), func() { s.openPicker("") })
		}
	})
}
func (s screen) choose(i int, k string) {
	keys := s.visible()
	if s.mods&(ui.Ctrl|ui.Shift|ui.Cmd) == 0 {
		s.selected = nil
		s.anchor = i
		s.play(k)
		return
	}
	if s.selected == nil {
		s.selected = map[string]bool{}
	}
	if s.mods&ui.Shift != 0 {
		first, last := max(0, min(s.anchor, i)), min(len(keys)-1, max(s.anchor, i))
		for j := first; j <= last; j++ {
			s.selected[keys[j]] = true
		}
	} else if s.selected[k] {
		delete(s.selected, k)
	} else {
		s.selected[k] = true
		s.anchor = i
	}
}
func (s screen) rowActions(k string) {
	if p := s.current(); p != nil {
		if s.adding || len(p.Songs) == 0 {
			s.action("+ Add", func() {
				if !slices.Contains(p.Songs, k) {
					p.Songs = append(p.Songs, k)
					s.adding = true
					s.save()
				}
			})
			return
		}
		s.button("Remove", "", false, func() {
			p.Songs = slices.DeleteFunc(p.Songs, func(v string) bool { return k == v })
			delete(s.selected, k)
			s.save()
		})
	}
	s.button("Add", "", false, func() { s.openPicker(k) })
	s.button("More", "", s.pick == k, func() {
		if s.pick == k {
			s.pick = ""
		} else {
			s.pick = k
		}
	})
}
func (s screen) queueActions(k string) {
	ui.Row(s.c).AlignItems(ui.Center).Gap(6).Padding(4, 12).Children(func() {
		s.action("Play next", func() {
			if k != s.Last {
				s.Queue = slices.DeleteFunc(s.Queue, func(v string) bool { return v == k })
				s.Queue = slices.Insert(s.Queue, slices.Index(s.Queue, s.Last)+1, k)
				s.queueEmpty = false
				s.save()
				s.notify("Playing next")
			}
			s.pick = ""
		})
		s.action("Add to queue", func() {
			if !slices.Contains(s.Queue, k) {
				s.Queue = append(s.Queue, k)
				s.queueEmpty = false
				s.save()
				s.notify("Added to queue")
			}
			s.pick = ""
		})
		s.button("Close", "", false, func() { s.pick = "" })
	})
}
func (s screen) chooseCover(p *playlist) {
	files, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose playlist cover"})
	if e != nil {
		s.msg = e.Error()
	} else if len(files) > 0 {
		delete(s.images, files[0])
		if s.cover(files[0]) == nil {
			s.msg = "Choose a JPEG or PNG smaller than 24 MB."
			return
		}
		p.Cover = files[0]
		p.Offset = .5
		s.save()
	}
}
func (s screen) banner(p *playlist) {
	img := s.cover(p.Cover)
	if img == nil {
		return
	}
	c := s.c
	_, h := c.Size()
	height := min(300, max(205, h*.28))
	if h < 720 {
		height = h * .20
	}
	box := ui.Column(c).Height(height).Clip().Justify(ui.End).AlignItems(ui.End).Padding(14)
	box.Children(func() {
		at := p.Offset
		im := ui.Image(c, img).Absolute().Top(0).Left(0).Width(s.contentW).Height(height).Fit(ui.Cover)
		if s.positioning {
			im.Cursor(ui.CursorPointer)
			if _, dy, ok := im.Dragged(); ok {
				s.offset = min(1, max(0, s.offset-float64(dy/height)))
			}
			at = s.offset
		}
		im.ObjectPosition(.5, float32(at))
		if box.Hovered() || s.positioning || box.FocusWithin() {
			ui.Row(c).Absolute().Right(14).Bottom(14).Gap(4).Radius(24).Background(s.paper).Padding(4).Children(func() {
				if s.positioning {
					s.action("Cancel", func() { s.positioning = false })
					s.option("Save position", true, func() { p.Offset = s.offset; s.positioning = false; s.save() })
				} else {
					s.action("Change cover", func() { s.chooseCover(p) })
					s.action("Reposition", func() { s.positioning = true; s.offset = p.Offset })
					s.action("Remove cover", func() { p.Cover = ""; s.save() })
				}
			})
		}
	})
}
func (s screen) rename(p *playlist) {
	n := strings.TrimSpace(s.nameEdit)
	if n == "" {
		s.msg = "Enter a playlist name."
		return
	}
	for i := range s.Lists {
		if p != &s.Lists[i] && strings.EqualFold(n, s.Lists[i].Name) {
			s.msg = "That name is in use."
			return
		}
	}
	if s.LastList == p.Name {
		s.LastList = n
	}
	if d, ok := s.Descriptions[p.Name]; ok {
		delete(s.Descriptions, p.Name)
		s.Descriptions[n] = d
	}
	p.Name = n
	s.page = "list:" + n
	s.editing = false
	s.msg = ""
	s.save()
}
func (s screen) largeIcon(name string, size float32, active bool, fn func()) {
	bg, ink := s.soft, s.ink
	if active {
		bg, ink = s.ink, s.paper
	}
	b := ui.Row(s.c.Key(name)).Size(size, size).Radius(size / 2).Background(bg).Center().Cursor(ui.CursorPointer).Focusable().Label(name).Tooltip(name).OnClick(fn)
	if b.Hovered() {
		b.Radius(size * .33)
	}
	b.Children(func() { ui.Icon(s.c, symbols[name]).Size(size*.45, size*.45).TextColor(ink) })
}
func (s screen) playlistPage() {
	p := s.current()
	c := s.c
	s.banner(p)
	small := s.contentW < 760
	empty := len(p.Songs) == 0
	adding := s.adding || empty
	ui.Column(c).Grow(1).Basis(0).Gap(12).Padding(18, 26, 6).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if s.editing {
				ui.TextInput(c, &s.nameEdit).Grow(1).Font("Onest Bold").FontSize(26).Height(48).TextColor(s.ink).Background(s.soft).AutoFocus().OnSubmit(func() { s.rename(p) })
				s.action("Save", func() { s.rename(p) })
			} else {
				ui.Column(c).Grow(1).Basis(0).Children(func() {
					s.text(p.Name).Font("Onest Bold").FontSize(38).Cursor(ui.CursorPointer).Label("Rename playlist").OnClick(func() { s.nameEdit = p.Name; s.editing = true })
					if !empty {
						var d time.Duration
						for _, k := range p.Songs {
							d += s.songs[k].Length
						}
						meta := fmt.Sprintf("%d tracks", len(p.Songs))
						if len(p.Songs) == 1 {
							meta = "1 track"
						}
						if d > 0 {
							meta += "   ·   " + clock(d)
						}
						if desc := s.Descriptions[p.Name]; desc != "" {
							meta += "   ·   " + desc
						}
						s.text(meta).TextColor(s.mut)
					}
				})
				if s.cover(p.Cover) == nil {
					s.action("Add cover", func() { s.chooseCover(p) })
				}
				s.button("Theme", "", false, func() { s.Dark = !s.Dark; s.ThemeMode = ""; s.save() })
			}
		})
		if s.msg != "" {
			s.text(s.msg).TextColor(s.mut)
		}
		if s.removing {
			ui.Row(c).Gap(10).Children(func() {
				s.action("Cancel", func() { s.removing = false })
				s.option("Delete playlist", true, func() {
					delete(s.Descriptions, p.Name)
					s.Lists = slices.DeleteFunc(s.Lists, func(v playlist) bool { return v.Name == p.Name })
					s.nav("Home")
					s.save()
				})
			})
		} else if s.desc {
			ui.Row(c).Gap(8).Children(func() {
				ui.TextInput(c, &s.descEdit).Font("Onest").Background(s.soft).TextColor(s.ink).Grow(1)
				s.action("Save description", func() {
					if s.Descriptions == nil {
						s.Descriptions = map[string]string{}
					}
					s.Descriptions[p.Name] = s.descEdit
					s.desc = false
					s.save()
				})
			})
		} else if s.more {
			ui.Row(c).Gap(8).Children(func() {
				s.action("Rename", func() { s.nameEdit = p.Name; s.editing = true; s.more = false })
				s.action("Description", func() { s.descEdit = s.Descriptions[p.Name]; s.desc = true; s.more = false })
				s.action("Delete", func() { s.removing = true; s.more = false })
			})
		}
		if !empty {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				s.largeIcon("Play", 60, true, func() {
					for _, k := range p.Songs {
						if _, ok := s.songs[k]; ok {
							s.Queue = slices.Clone(p.Songs)
							s.queueEmpty = false
							s.start(k)
							s.show("Now playing")
							return
						}
					}
				})
				s.largeIcon("Shuffle", 48, s.Shuffle, func() { s.Shuffle = !s.Shuffle; s.save() })
				label := "Add songs"
				if adding {
					label = "Done"
				}
				ui.Row(c).Height(48).Padding(0, 18).Gap(9).Radius(24).Background(s.bg).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).OnClick(func() {
					s.adding = !s.adding
					s.query = ""
					s.cached = false
					s.selected = nil
					s.list.ScrollTo(0, ui.Start)
				}).Children(func() {
					if !adding {
						ui.Icon(c, symbols["Add"]).Size(20, 20).TextColor(s.ink)
					}
					s.text(label).Font("Onest Bold")
				})
				s.largeIcon("More", 48, s.more, func() { s.more = !s.more })
				ui.Spacer(c)
				if len(s.selected) > 0 {
					s.action(fmt.Sprintf("Add %d", len(s.selected)), func() { s.openPicker("") })
				} else if !small {
					s.findTracks(adding)
				}
			})
		} else {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				s.head("Find songs for this playlist")
				ui.Spacer(c)
				s.largeIcon("More", 48, s.more, func() { s.more = !s.more })
			})
		}
		if empty || small {
			s.findTracks(adding)
		}
		if !adding {
			s.sortHeader()
		}
		ids := s.visible()
		if len(ids) == 0 {
			if len(s.paths) == 0 {
				s.action("Choose music folder", s.folder)
			} else {
				s.text("No matching tracks").TextColor(s.mut)
			}
		}
		ui.List(c, &s.list, len(ids), func(i int) { s.row(i, ids[i]) }).Grow(1).Basis(0)
	})
}
func (s screen) findTracks(adding bool) {
	prompt := "Search in playlist"
	if adding {
		prompt = "Search your library"
	}
	el := ui.TextInput(s.c, &s.query).Font("Onest").Placeholder(prompt).Label(prompt).Height(44).Padding(0, 18).Radius(22).Background(s.soft).TextColor(s.ink)
	if s.contentW >= 760 && len(s.current().Songs) > 0 {
		el.Width(248)
	}
	if el.Changed() {
		s.list.ScrollTo(0, ui.Start)
	}
}
func (s screen) sortHeader() {
	ui.Row(s.c).Padding(0, 10).Gap(14).AlignItems(ui.Center).Children(func() {
		s.text("#").Width(18).TextColor(s.mut).OnClick(func() { s.sortBy = ""; s.cached = false })
		for _, v := range []string{"Title", "Artist", "Album", "Duration"} {
			if v == "Album" && s.compact {
				continue
			}
			label := v
			if s.sortBy == v {
				if s.reverse {
					label += "  ↓"
				} else {
					label += "  ↑"
				}
			}
			t := s.text(label).FontSize(12).TextColor(s.mut).Cursor(ui.CursorPointer).OnClick(func() { s.reverse = s.sortBy == v && !s.reverse; s.sortBy = v; s.cached = false })
			if v == "Duration" {
				t.Width(220)
			} else if v == "Title" {
				t.Grow(1.4).Basis(0)
			} else {
				t.Grow(1).Basis(0)
			}
		}
	})
}
func (a *app) sortTracks(out []string) {
	if a.sortBy == "" {
		return
	}
	slices.SortStableFunc(out, func(k, l string) int {
		x, y := a.songs[k], a.songs[l]
		if a.reverse {
			x, y = y, x
		}
		switch a.sortBy {
		case "Artist":
			return strings.Compare(strings.ToLower(x.Artist), strings.ToLower(y.Artist))
		case "Album":
			return strings.Compare(strings.ToLower(x.Album), strings.ToLower(y.Album))
		case "Duration":
			return cmp.Compare(x.Length, y.Length)
		}
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
}

type songKey string

func (s screen) drag(row ui.Element, k string) {
	p := s.current()
	if p == nil || s.adding || s.query != "" || s.sortBy != "" {
		return
	}
	row.Drag(songKey(k))
	if _, ok := ui.DragOver[songKey](row); ok {
		row.Background(s.bg)
	}
	if source, ok := ui.Drop[songKey](row); ok {
		reorder(p.Songs, string(source), k)
		s.save()
		s.c.Invalidate()
	}
}
