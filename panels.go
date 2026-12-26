package main

import (
	"github.com/egoist/mygo/ui"
	"slices"
	"sort"
	"strconv"

	"time"
)

type drawerState struct {
	stock, remoteStock   [len(stockIDs)]ui.ImageSource
	requested            [len(stockIDs)]bool
	resizing             bool
	queueList, lyricList ui.ListState
	lineIndex            int
	queueEmpty           bool
}

func (s screen) workspace() {
	c := s.c
	w, _ := c.Size()
	avail := w - 238
	if s.Slim || s.compact {
		avail = w - 86
	}
	wrap := ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Stretch).Clip()
	pct := wrap.Animate("drawer", flag(s.panel != ""), 185*time.Millisecond)
	size := s.PanelWidth
	if size == 0 {
		size = 342
	}
	size = min(max(296, size), min(500, avail-6))
	dock := avail-size > 665
	s.contentW = avail
	if dock {
		s.contentW -= size * pct
	}
	wrap.Children(func() {
		s.content()
		if pct == 0 {
			return
		}
		host := ui.Row(c).Width(size * pct).AlignItems(ui.Stretch).Clip()
		if !dock {
			host.Absolute().Right(0).Top(0).HeightPercent(100)
		}
		host.Children(func() {
			grip := ui.Column(c).Width(6).Cursor(ui.CursorResizeEW)
			if dx, _, ok := grip.Dragged(); ok {
				s.PanelWidth = max(296, min(500, size-dx))
				s.resizing = true
			} else if s.resizing {
				s.save()
				s.resizing = false
			}
			if grip.DoubleClicked() {
				s.PanelWidth = 342
				s.save()
			}
			box := ui.Column(c).Width(size - 6).Shrink(0).Background(s.paper).Radius(23).Padding(20).Gap(14)
			now := s.leaving == "Now playing"
			if now {
				box.Padding(20, 0, 0, 0).Gap(20).Clip()
			}
			if !dock {
				box.Shadow(-2, 2, 12, 0, ui.RGBA(0, 0, 0, .16))
			}
			box.Children(func() {
				header := ui.Row(c).AlignItems(ui.Center)
				if now {
					header.Padding(0, 20)
				}
				header.Children(func() {
					s.text(s.leaving).Font("Onest Bold").FontSize(20).Grow(1)
					s.button("Close", "", false, func() { s.show("") })
				})
				switch s.leaving {
				case "Queue":
					s.queueView()
				case "Lyrics":
					s.lyricView()
				default:
					s.nowPlaying(size - 46)
				}
			})
		})
	})
}
func (s screen) nowPlaying(width float32) {
	c := s.c
	t := s.songs[s.Last]
	if t.Title == "" {
		s.text("Nothing playing").Margin(0, 20)
		return
	}
	art := s.artwork
	if art == nil {
		art = s.sleeve(t, true)
	}
	_, height := c.Size()
	// Leave room for the player, header, cover and three equal insets.
	detailsHeight := max(0, height-100-38-width-3*20)
	ui.Scroll(c.Key("sleeve:" + s.Last)).Grow(1).Basis(0).Gap(20).Children(func() {
		ui.Image(c, art).Margin(0, 20).Size(width, width).Fit(ui.Cover).Radius(17).Cursor(ui.CursorPointer).Label("Fullscreen artwork").OnClick(func() { s.full(true) })
		ui.Column(c).Label("Track details").Background(s.soft).Radius(23, 23, 0, 0).Padding(20).Gap(16).MinHeight(detailsHeight).Children(func() {
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, t.Title).Font("Onest Bold").FontSize(23).TextColor(s.ink).Grow(1).Basis(0)
					s.heart(s.Last)
				})
				if t.Artist != "" || t.Year > 0 {
					ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
						ui.Text(c, t.Artist).Font("Onest").FontSize(16).TextColor(s.ink).Grow(1).Basis(0)
						if t.Year > 0 {
							s.text(strconv.Itoa(t.Year)).FontSize(13).TextColor(s.mut)
						}
					})
				}
				for _, fields := range [][3]string{{t.Album, t.Genre, ""}, t.Quality} {
					if fields == [3]string{} {
						continue
					}
					ui.Row(c).Wrap().Gap(12).Children(func() {
						for i, v := range fields {
							if v != "" {
								el := s.text(v).FontSize(12).TextColor(s.mut)
								if i == 0 && fields == t.Quality {
									el.Font("Onest Bold")
								}
							}
						}
					})
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				add := ui.Row(c).Height(44).Grow(1).Basis(0).Radius(22).Gap(8).Center().Background(s.ink).Label("Add to playlist").Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.openPicker(s.Last) })
				if add.Hovered() {
					add.Background(s.ink.Mix(s.paper, .16))
				}
				add.Children(func() {
					ui.Icon(c, symbols["Add"]).Size(17, 17).TextColor(s.paper)
					s.text("Add to playlist").Font("Onest Bold").TextColor(s.paper)
				})
				s.button("Expand", "", false, func() { s.full(true) })
			})
			if len(s.lyrics) > 0 {
				s.lines()
			}
			next := s.upNext()
			if len(next) > 0 {
				ui.Column(c).Height(1).Background(s.ink.Mix(s.soft, .89))
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					s.text("Next in queue").Font("Onest Bold").FontSize(16).Grow(1)
					s.button("Queue", "", false, func() { s.show("Queue") })
				})
				for _, k := range next[:min(len(next), 2)] {
					n, ok := s.songs[k]
					if !ok {
						continue
					}
					row := ui.Row(c.Key("up:" + k)).AlignItems(ui.Center).Gap(12).Radius(10).Cursor(ui.CursorPointer).Label("Play next " + n.Title).Focusable().OnClick(func() { s.start(k) })
					if row.Hovered() {
						row.Background(s.paper)
					}
					row.Children(func() {
						ui.Image(c, s.sleeve(n, false)).Size(46, 46).Radius(9).Fit(ui.Cover)
						ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() { s.text(n.Title).Font("Onest Bold"); s.text(n.Artist).FontSize(13).TextColor(s.mut) })
					})
				}
			}
		})
	})
}

type queueKey string

func reorder(items []string, from, to string) {
	i, j := slices.Index(items, from), slices.Index(items, to)
	if i < 0 || j < 0 || i == j {
		return
	}
	if i < j {
		copy(items[i:j], items[i+1:j+1])
	} else {
		copy(items[j+1:i+1], items[j:i])
	}
	items[j] = from
}
func (a *app) upNext() []string {
	i := slices.Index(a.Queue, a.Last)
	if i < 0 {
		return slices.Clone(a.Queue)
	}
	return append(slices.Clone(a.Queue[i+1:]), a.Queue[:i]...)
}
func (s screen) queueView() {
	c := s.c
	if t, ok := s.songs[s.Last]; ok {
		s.text("Now playing").TextColor(s.mut)
		s.head(t.Title)
		s.text(t.Artist).TextColor(s.mut)
	}
	next := s.upNext()
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		s.text("Next up").Font("Onest Bold").Grow(1)
		if len(next) > 0 {
			s.action("Clear", func() { s.Queue = nil; s.queueEmpty = true; s.save() })
		}
	})
	if len(next) == 0 {
		s.text("Queue is empty").TextColor(s.mut)
	}
	ui.List(c, &s.queueList, len(next), func(i int) {
		k := next[i]
		t, ok := s.songs[k]
		if !ok {
			return
		}
		b := ui.Row(c.Key("queued"+k)).Height(56).Radius(10).Padding(0, 6).Gap(10).AlignItems(ui.Center)
		if _, over := ui.DragOver[queueKey](b); over || b.Hovered() {
			b.Background(s.soft)
		}
		if item, ok := ui.Drop[queueKey](b); ok {
			reorder(next, string(item), k)
			s.Queue = slices.Clone(next)
			if s.Last != "" {
				s.Queue = append([]string{s.Last}, s.Queue...)
			}
			s.save()
			c.Invalidate()
		}
		b.Children(func() {
			ui.Icon(c, symbols["Playlist"]).Size(16, 16).TextColor(s.mut).Drag(queueKey(k)).Tooltip("Drag to reorder")
			title := ui.Column(c).Grow(1).Basis(0).Gap(2).Cursor(ui.CursorPointer).Label("Queue " + t.Title)
			if title.DoubleClicked() {
				s.start(k)
			}
			title.Children(func() { s.text(t.Title).Font("Onest Bold"); s.text(t.Artist).TextColor(s.mut).FontSize(12) })
			s.button("Remove", "", false, func() { s.Queue = slices.DeleteFunc(s.Queue, func(item string) bool { return item == k }); s.save() })
		})
	}).Grow(1).Basis(0)
}
func (s screen) lyricView() {
	if len(s.lyrics) == 0 {
		s.text("No timed lyrics for this song.").TextColor(s.mut)
		return
	}
	at := s.Position
	if s.player != nil {
		at = s.player.Position()
	}
	i := sort.Search(len(s.lyrics), func(n int) bool { return s.lyrics[n].at > at }) - 1
	if i >= 0 && i != s.lineIndex {
		s.lineIndex = i
		s.lyricList.ScrollTo(i, ui.Center)
	}
	ui.List(s.c, &s.lyricList, len(s.lyrics), func(j int) {
		l := s.lyrics[j]
		b := ui.Text(s.c, l.words).Font("Onest Bold").FontSize(18).Padding(9, 0).TextColor(s.mut).Cursor(ui.CursorPointer).OnClick(func() {
			if s.player != nil {
				s.player.Seek(l.at)
			}
		})
		if j == i {
			b.TextColor(s.ink)
		}
	}).Grow(1).Basis(0)
}
