package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"slices"
	"strconv"
	"strings"

	"time"
)

type drawerState struct {
	queueSaveState
	stock, remoteStock    [len(stockIDs)]ui.ImageSource
	stockTint, remoteTint [len(stockIDs)]ui.Color
	requested             [len(stockIDs)]bool
	resizing              bool
	lyricsMenuOpen        bool
	queueList, lyricList  ui.ListState
	lineIndex             int
	queueEmpty            bool
}

func (s screen) workspace() {
	c := s.c
	w, _ := c.Size()
	avail := w - s.sidebarW - 14 - panelGap
	wrap := ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Stretch).Clip()
	pct := wrap.Animate("drawer", flag(s.panel != ""), 185*time.Millisecond)
	size := s.PanelWidth
	if size == 0 {
		size = 342
	}
	size = min(max(296, size), min(500, avail-panelGap))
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
			grip := ui.Column(c).Width(panelGap).Cursor(ui.CursorResizeEW)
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
			box := ui.Column(c).Label("Right surface").Width(size - panelGap).Shrink(0).Background(s.paper).Radius(23).Padding(20).Gap(14)
			if !dock {
				box.Shadow(-2, 2, 12, 0, ui.RGBA(0, 0, 0, .16))
			}
			box.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					heading := s.text(s.leaving).Font("Onest Bold").FontSize(20).Grow(1)
					if s.leaving == "Edit metadata" {
						heading.Tooltip("Changes stay in Nada; original audio files are unchanged.")
					}
					if s.leaving == "Lyrics" && s.panel == "Lyrics" && s.Last != "" && !s.lrclibOpen {
						s.lyricsMenu()
					}
					s.button("Close", "", false, func() {
						if s.panel == "Edit metadata" {
							s.finishMetadata()
						} else {
							s.show("")
						}
					})
				})
				switch s.leaving {
				case "Queue":
					s.queueView()
				case "Lyrics":
					s.lyricView()
				case "Track details":
					s.trackDetails(size - panelGap - 40)
				case "Edit metadata":
					s.metadataEditor()
				default:
					s.nowPlaying(size - panelGap - 40)
				}
			})
		})
	})
}
func (s screen) nowPlaying(width float32) {
	c := s.c
	t := s.songs[s.Last]
	if t.Title == "" {
		s.text("Nothing playing")
		return
	}
	art := s.artwork
	if art == nil {
		art = s.sleeve(t, true)
	}
	ui.Scroll(c.Key("sleeve:" + s.Last)).Grow(1).Basis(0).Gap(16).Scrollbars(false).Label("Now playing content").Children(func() {
		ui.Image(c, art).Size(width, width).Fit(ui.Cover).Radius(17).Cursor(ui.CursorPointer).Label("Fullscreen artwork").OnClick(func() { s.full(true) })
		s.trackMetadata(t, s.Last)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			add := ui.Row(c).Height(44).Grow(1).Basis(0).Radius(22).Gap(8).Center().Background(s.ink).Label("Add to playlist").Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.openPicker(s.Last) })
			if add.Hovered() {
				add.Background(s.ink.Mix(s.paper, .16))
			}
			add.Children(func() {
				ui.Icon(c, assets.Symbols["Add"]).Size(17, 17).TextColor(s.paper)
				s.text("Add to playlist").Font("Onest Bold").TextColor(s.paper)
			})
			s.button("Expand", "", false, func() { s.full(true) })
		})
		s.telegramOfflineActions(s.Last)
		s.waveform(s.Last)
		if s.lyricsTimed && len(s.lyrics) > 0 {
			s.lines()
		}
		next := s.upNext()
		if len(next) > 0 {
			ui.Column(c).Height(1).Background(s.soft)
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				s.text("Next in queue").Font("Onest Bold").FontSize(16).Grow(1)
				s.button("Queue", "", false, func() { s.show("Queue") })
			})
			for _, k := range next[:min(len(next), 2)] {
				n, ok := s.songs[k]
				if !ok {
					continue
				}
				row := ui.Row(c.Key("up:" + k)).AlignItems(ui.Center).Gap(12).Radius(10).Cursor(ui.CursorPointer).Label("Details " + n.Title).Focusable().OnClick(func() { s.inspectTrack(k) })
				if row.Hovered() {
					row.Background(s.soft)
				}
				row.Children(func() {
					ui.Image(c, s.sleeve(n, false)).Size(46, 46).Radius(9).Fit(ui.Cover)
					ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() { s.text(n.Title).Font("Onest Bold"); s.text(n.Artist).FontSize(13).TextColor(s.mut) })
					s.button("Play", "", false, func() { s.start(k) })
				})
			}
		}

	})
}

func (s screen) trackMetadata(t track, key string) {
	c := s.c
	ui.Column(c).Label("Track details").Gap(5).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, t.Title).Font("Onest Bold").FontSize(23).TextColor(s.ink).Grow(1).Basis(0)
			s.heart(key)
		})
		if t.Artist != "" || t.Year > 0 {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, t.Artist).Font("Onest").FontSize(16).TextColor(s.ink).Grow(1).Basis(0)
				if t.Year > 0 {
					s.text(strconv.Itoa(t.Year)).FontSize(13).TextColor(s.mut)
				}
			})
		}
		if t.Album != "" {
			s.text(t.Album).FontSize(12).TextColor(s.mut)
		}
	})
}
func (a *app) inspectTrack(k string) {
	if a.immersive {
		a.full(false)
	}
	t, ok := a.songs[k]
	if !ok {
		return
	}
	if a.detailKey != k || a.detailArt == nil {
		a.detailKey = k
		a.detailArt = a.sleeve(t, false)
		if k == a.Last && a.artwork != nil {
			a.detailArt = a.artwork
		} else {
			path := k
			if cached := a.cachedTrackPath(k); cached != "" {
				path = cached
			}
			if strings.HasPrefix(path, "tg:") {
				path = ""
			}
			a.queueArtwork("detail", k, path)
		}
	}

	a.detailQueue = slices.Clone(a.visible())
	if !slices.Contains(a.detailQueue, k) {
		a.detailQueue = slices.Clone(a.Queue)
	}
	if !slices.Contains(a.detailQueue, k) {
		a.detailQueue = []string{k}
	}
	a.show("Track details")
}
func (a *app) playDetail() {
	if _, ok := a.songs[a.detailKey]; !ok {
		return
	}
	a.playCollection(a.detailQueue, a.detailKey)
}
func (s screen) trackDetails(width float32) {
	c := s.c
	t, ok := s.songs[s.detailKey]
	if !ok {
		s.text("Track unavailable")
		return
	}
	ui.Scroll(c.Key("detail:" + s.detailKey)).Grow(1).Basis(0).Gap(16).Scrollbars(false).Children(func() {
		ui.Image(c, s.detailArt).Size(width, width).Fit(ui.Cover).Radius(17).Label("Track artwork")
		s.trackMetadata(t, s.detailKey)
		if s.libraryRootUnavailable(s.detailKey) {
			s.text("Music folder unavailable").TextColor(s.mut)
		} else {
			b := ui.Row(c.Key("detail-play")).Height(54).Radius(27).Center().Gap(10).Background(s.ink).Label("Play selected track").Cursor(ui.CursorPointer).Focusable().OnClick(s.playDetail)
			if b.Hovered() {
				b.Background(s.ink.Mix(s.paper, .15))
			}
			b.Children(func() {
				ui.Icon(c, assets.Symbols["Play"]).Size(22, 22).TextColor(s.paper)
				s.text("Play").Font("Onest Bold").FontSize(18).TextColor(s.paper)
			})
		}
		s.telegramOfflineActions(s.detailKey)
		s.waveform(s.detailKey)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			s.action("Edit metadata", func() { s.openMetadata(s.detailKey) })
			s.action("Add to playlist", func() { s.openPicker(s.detailKey) })
			s.action("Play next", func() { s.playNext(s.detailKey) })
			s.action("Add to queue", func() { s.appendQueue(s.detailKey) })
			if _, ok := s.trackFile(s.detailKey); ok {
				s.action("Show in folder", func() { s.revealTrack(s.detailKey) })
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
func (a *app) upNext() []string { return a.cachedUpcomingKeys() }
func (s screen) queueView() {
	c := s.c
	if t, ok := s.songs[s.Last]; ok {
		ui.Column(c).Gap(5).Children(func() {
			s.head(t.Title)
			if t.Artist != "" {
				s.text(t.Artist).TextColor(s.mut)
			}
		})
	}
	next := s.upNext()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("Next up").Font("Onest Bold").Grow(1)
		if !s.queueEmpty && len(s.Queue) > 0 {
			if !s.queueSaveOpen && (len(next) > 0 || s.queueTrackAvailable(s.Last) && slices.Contains(s.Queue, s.Last)) {
				s.action("Save queue", s.beginQueueSave)
			}
			s.action("Clear", func() { s.cancelQueueSave(); s.clearQueueWithUndo() })
		}
	})
	s.queuePlaylistForm()
	if len(next) == 0 {
		label := "Queue is empty"
		if s.repeatMode() == repeatAll && !s.queueEmpty && len(s.Queue) > 0 {
			label = "Repeat all will restart the queue."
		}
		s.text(label).TextColor(s.mut)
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
			s.cancelCrossfade()
			if s.reorderUpcoming(string(item), k) {
				s.save()
				c.Invalidate()
			}
		}

		b.Children(func() {
			handle := ui.Row(c.Key("queue-grip:"+k)).Size(18, 38).Center().Focusable().Label("Reorder " + t.Title).Tooltip("Drag to reorder, or use ↑/↓ while focused").Cursor(ui.CursorGrab).Drag(queueKey(k))
			handle.Children(func() {
				if b.Hovered() || handle.Hovered() || handle.FocusVisible() || handle.Dragging() {
					ui.Icon(c, assets.Symbols["Grip"]).Size(16, 16).TextColor(s.mut).Label("Queue drag grip")
				}
			})
			target := -1
			if handle.Shortcut(0, ui.KeyUp) {
				target = i - 1
			}
			if handle.Shortcut(0, ui.KeyDown) {
				target = i + 1
			}
			if target >= 0 && target < len(next) {
				s.cancelCrossfade()
				if s.reorderUpcoming(k, next[target]) {
					s.save()
					c.Invalidate()
				}
			}
			title := ui.Column(c).Grow(1).Basis(0).Gap(2).Cursor(ui.CursorPointer).Label("Queue " + t.Title)
			title.Focusable().OnClick(func() { s.inspectTrack(k) })

			title.Children(func() { s.text(t.Title).Font("Onest Bold"); s.text(t.Artist).TextColor(s.mut).FontSize(12) })
			s.button("Play", "", false, func() { s.start(k) })
			s.button("Remove", "", false, func() { s.removeReference("", k, true) })
		})
	}).Grow(1).Basis(0)
}
