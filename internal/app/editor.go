package app

import (
	"cmp"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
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
		if s.page == "Search" && validateSmartQuery(strings.TrimSpace(s.query)) == nil {
			s.action("Save search", func() { s.openSmartCreation(s.query) })
		}
		if len(s.selected) > 0 {
			s.action(fmt.Sprintf("Add %d to playlist", len(s.selected)), func() { s.openPicker("") })
			s.action("Edit metadata", func() { s.openMetadata("") })
		}
	})
}
func (s screen) choose(i int, k string) {
	keys := s.visible()
	if s.mods&(ui.Ctrl|ui.Shift|ui.Cmd) == 0 {
		s.selected = nil
		s.anchor = i
		s.inspectTrack(k)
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
	if p := s.current(); p != nil && p.SmartQuery == "" {
		if s.adding || len(p.Songs) == 0 {
			s.action("+ Add", func() {
				if !slices.Contains(p.Songs, k) {
					p.Songs = append(p.Songs, k)
					s.adding = true
					s.save()
				}
			})
			s.trackMenu(k)
			return
		}
		s.button("Remove", "", false, func() {
			s.removeReference(p.Name, k, false)
		})
	}
	s.button("Add", "", false, func() { s.openPicker(k) })
	s.trackMenu(k)
}

func (s screen) playNext(k string) {
	s.cancelCrossfade()
	if s.enqueueNext(k) {
		s.save()
		s.notify("Playing next")
	}
}
func (s screen) appendQueue(k string) {
	s.cancelCrossfade()
	if s.enqueueAppend(k) {
		s.save()
		s.notify("Added to queue")
	}
}
func (s screen) trackMenu(k string) {
	c := s.c
	open := s.pick == k
	was := open
	m := ui.MenuBase(c.Key("track-menu:"+k), &open)
	b := m.Trigger.Size(34, 38).Center().Radius(8).Label("More " + s.songs[k].Title).Tooltip("More").Cursor(ui.CursorPointer)
	if b.Hovered() || m.Open() {
		b.Background(s.sel)
	}
	if m.Open() && !was {
		x, y, over := b.PointerPosition()
		if !over {
			x, y = 17, 38
		}
		s.menuX, s.menuY = x, y
		s.pick = k
	}
	var anchor ui.Element
	b.Children(func() {
		ui.Icon(c, assets.Symbols["More"]).Size(17, 17).TextColor(s.ink)
		anchor = ui.Row(c.Key("menu-point")).Absolute().Left(s.menuX).Top(s.menuY).Size(0, 0)
	})
	m.Popup(func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTopStart, ui.AnchorTopStart).Width(180).Padding(5).Radius(12).Gap(2).Background(s.paper.Mix(s.soft, .7)).Border(1, s.soft.Mix(s.mut, .18)).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .19))
		type action struct {
			label string
			run   func()
		}
		actions := []action{{"Play next", func() { s.playNext(k) }}, {"Add to queue", func() { s.appendQueue(k) }}, {"Edit metadata", func() { s.openMetadata(k) }}, {"Copy track name", func() { s.copyTrackTitle(k) }}}
		if strings.HasPrefix(k, "tg:") && s.tg.accountID != 0 {
			if s.telegramCachedPath(k) == "" && s.tg.want != k {
				actions = append(actions, action{"Download for offline", func() { s.downloadTelegramOffline(k) }})
			} else if s.telegramCachedPath(k) != "" {
				actions = append(actions, action{"Remove downloaded copy", func() { s.confirmTelegramCacheCopy(k) }})
				if j := s.telegramExportJob; j != nil && j.source.key == k && !j.completed && !j.canceled {
					actions = append(actions, action{"Cancel local copy", s.cancelTelegramExport})
				} else if j == nil {
					if _, err := s.captureTelegramExport(k); err == nil {
						actions = append(actions, action{"Save local copy", func() { s.saveTelegramLocalCopy(k) }})
					}
				}
			}
		}
		if _, ok := s.trackFile(k); ok {
			actions = append(actions, action{"Show in folder", func() { s.revealTrack(k) }}, action{"Copy file path", func() { s.copyTrackPath(k) }})
		}
		for _, item := range actions {
			row := m.Item().Height(37).Padding(0, 12).Radius(8).Label(item.label).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(s.paper)
			}
			row.Children(func() { s.text(item.label).FontSize(13) })
			if row.Clicked() {
				item.run()
			}
		}
	})
	if !open && s.pick == k {
		s.pick = ""
	}
}

func (s screen) chooseCover(p *playlist) {
	files, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose playlist cover"})
	if e != nil {
		s.msg = e.Error()
	} else if len(files) > 0 {
		s.playlistCovers.invalidate(files[0])
		s.invalidatePlaylistOverviewCover(files[0])
		if s.cover(files[0]) == nil {
			s.msg = "Choose a regular JPEG or PNG up to 24 MB (8192 px, 25 MP)."
			return
		}
		if p.Cover != files[0] {
			s.playlistCovers.invalidate(p.Cover)
			s.invalidatePlaylistOverviewCover(p.Cover)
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
					s.action("Remove cover", func() {
						s.playlistCovers.invalidate(p.Cover)
						s.invalidatePlaylistOverviewCover(p.Cover)
						p.Cover = ""
						s.save()
					})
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
	if s.removed.list == p.Name && !s.removed.queue {
		s.removed.list = n
	}
	s.forgetViewSort("list:" + p.Name)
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
	b.Children(func() { ui.Icon(s.c, assets.Symbols[name]).Size(size*.45, size*.45).TextColor(ink) })
}
func (s screen) playlistPage() {
	p := s.current()
	c := s.c
	smart := p.SmartQuery != ""
	empty := !smart && len(p.Songs) == 0
	adding := !smart && (s.adding || empty)
	ids := s.visible()
	keys := s.playlistKeys(p)
	// One virtualized scroll viewport: the cover/title are ordinary rows;
	// the search and sort headers pin only when they reach the top.
	s.list.Header = func(i int) bool { return i == 1 }
	n := 2 + len(ids)
	if len(ids) == 0 {
		n++
	}
	ui.List(c.Key("playlist-scroll"), &s.list, n, func(i int) {
		switch i {
		case 0:
			ui.Column(c).Label("Playlist heading").Children(func() {
				s.banner(p)
				ui.Column(c).Gap(12).Padding(18, 26, 10).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Basis(0).Gap(5).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								if s.editing {
									ui.TextInput(c.Key("playlist-name"), &s.nameEdit).Label("Playlist name").Grow(1).Font("Onest Bold").FontSize(30).Height(48).TextColor(s.ink).Background(s.soft).AutoFocus().OnSubmit(func() { s.rename(p) })
									s.button("Check", "", false, func() { s.rename(p) })
									s.button("Close", "", false, func() { s.editing = false; s.msg = "" })
								} else {
									s.text(p.Name).Font("Onest Bold").FontSize(38).Shrink(1)
									s.button("Pencil", "", false, func() { s.nameEdit = p.Name; s.editing = true })
								}
							})
							if !empty {
								var d time.Duration
								if smart {
									_, d = s.smartPlaylistMatches(p.SmartQuery)
								} else {
									for _, k := range keys {
										d += s.songs[k].Length
									}
								}
								ui.Row(c).Gap(14).Wrap().Children(func() {
									meta := smartTrackCount(len(keys))
									s.text(meta).TextColor(s.mut)
									if d > 0 {
										s.text(clock(d)).TextColor(s.mut)
									}
									if desc := s.Descriptions[p.Name]; desc != "" {
										s.text(desc).TextColor(s.mut)
									}
								})
							}
						})
						if s.cover(p.Cover) == nil {
							s.action("Add cover", func() { s.chooseCover(p) })
						}
						s.button("Theme", "", false, func() { s.Dark = !s.Dark; s.ThemeMode = ""; s.save() })
						s.playlistMenu(p)
					})
					if smart {
						s.smartPlaylistRule(p)
					}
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
							ui.TextInput(c, &s.descEdit).Label("Playlist description").Font("Onest").Background(s.soft).TextColor(s.ink).Grow(1)
							s.action("Save description", func() {
								if s.Descriptions == nil {
									s.Descriptions = map[string]string{}
								}
								s.Descriptions[p.Name] = s.descEdit
								s.desc = false
								s.save()
							})
						})
					}
					if len(keys) > 0 {
						ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
							s.largeIcon("Play", 60, true, func() { s.playSavedPlaylist(p) })
							s.largeIcon("Shuffle", 48, s.Shuffle, s.changeShuffle)
							if smart {
								return
							}
							label := "Add songs"
							if adding {
								label = "Done"
							}
							ui.Row(c).Height(48).Padding(0, 18).Gap(9).Radius(24).Background(s.bg).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).Focusable().OnClick(func() {
								s.adding = !s.adding
								s.query = ""
								s.cached = false
								s.selected = nil
								s.list.ScrollTo(0, ui.Start)
							}).Children(func() {
								if !adding {
									ui.Icon(c, assets.Symbols["Add"]).Size(20, 20).TextColor(s.ink)
								}
								s.text(label).Font("Onest Bold")
							})
						})
					}
				})
			})
		case 1:
			ui.Column(c).Label("Playlist search and sorting").Background(s.paper).Padding(8, 26, 8).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Column(c).Grow(1).Basis(0).Children(func() { s.findTracks(adding) })
					if len(s.selected) > 0 {
						s.action(fmt.Sprintf("Add %d", len(s.selected)), func() { s.openPicker("") })
						s.action("Edit metadata", func() { s.openMetadata("") })
					}
				})
				s.sortHeader()
			})
		default:
			ui.Column(c).Padding(0, 26).Children(func() {
				if len(ids) > 0 {
					s.row(i-2, ids[i-2])
				} else if len(s.paths) == 0 {
					s.action("Choose music folder", s.folder)
				} else {
					s.text("No matching tracks").TextColor(s.mut)
				}
			})
		}
	}).Grow(1).Basis(0)
}
func (s screen) playlistMenu(p *playlist) {
	c := s.c
	m := ui.MenuBase(c.Key("playlist-more"), &s.more)
	b := m.Trigger.Size(34, 38).Center().Radius(8).Label("Playlist options").Tooltip("Playlist options").Cursor(ui.CursorPointer)
	if b.Hovered() || m.Open() {
		b.Background(s.soft)
	}
	b.Children(func() { ui.Icon(c, assets.Symbols["More"]).Size(17, 17).TextColor(s.ink) })
	m.Popup(func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(178).Gap(2).Padding(5).Radius(12).Background(s.paper.Mix(s.soft, .7)).Border(1, s.soft.Mix(s.mut, .18)).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .18))
		for _, cmd := range []struct {
			label string
			run   func()
		}{
			{"Description", func() { s.descEdit = s.Descriptions[p.Name]; s.desc = true }},
			{"Export M3U8", func() { s.exportM3U(p) }},
			{"Duplicate playlist", func() { s.duplicatePlaylist(p) }},
			{"Delete", func() { s.removing = true }},
		} {
			row := m.Item().Height(36).Label(cmd.label).Radius(8).Padding(0, 12).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(s.paper)
			}
			row.Children(func() { s.text(cmd.label).FontSize(13) })
			if row.Clicked() {
				cmd.run()
			}
		}
	})
}
func (s screen) findTracks(adding bool) {
	prompt := "Search in playlist"
	if adding {
		prompt = "Search your library"
	}
	el := ui.TextInput(s.c, &s.query).Font("Onest").Placeholder(prompt).Label(prompt).Height(44).Padding(0, 18).Radius(22).Background(s.soft).BorderWidth(0).TextColor(s.ink)
	el.FillWidth().Tooltip(librarySearchHelp)
	if q := compileLibrarySearch(s.query); q.invalid != "" {
		s.text(q.invalid).FontSize(12).TextColor(s.mut)
	}
	if el.Changed() {
		s.list.ScrollTo(1, ui.Start)
	}
}
func (s screen) sortHeader() {
	c := s.c
	col := func(v string) ui.Element {
		b := ui.Row(c.Key("sort:" + v)).AlignItems(ui.Center).Gap(4).Height(26).Cursor(ui.CursorPointer).Focusable().Label("Sort by " + v).OnClick(func() { s.reverse = s.sortBy == v && !s.reverse; s.sortBy = v; s.cached = false; s.selected = nil })
		b.Children(func() {
			s.text(v).FontSize(12).TextColor(s.mut).Shrink(1)
			if s.sortBy == v {
				name := "Sort up"
				if s.reverse {
					name = "Sort down"
				}
				ui.Icon(c, assets.Symbols[name]).Size(10, 10).TextColor(s.ink)
			}
		})
		return b
	}
	ui.Row(c).Padding(0, 10).Gap(14).AlignItems(ui.Center).Height(26).Children(func() {
		s.text("#").Width(18).TextColor(s.mut).Cursor(ui.CursorPointer).Focusable().Label("Original order").OnClick(func() { s.sortBy = ""; s.reverse = false; s.cached = false; s.selected = nil })
		ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Center).Children(func() {
			col("Title").Grow(1.4).Basis(0)
			col("Artist").Grow(1).Basis(0)
			if s.showAlbumColumn() {
				col("Album").Grow(1).Basis(0)
			}
		})
		ui.Row(c).Width(34)
		col("Duration").Width(68)
		if p := s.current(); p != nil && p.SmartQuery == "" {
			if s.adding || len(p.Songs) == 0 {
				ui.Row(c).Width(68)
			} else {
				ui.Row(c).Width(37)
				ui.Row(c).Width(37)
			}
		} else {
			ui.Row(c).Width(37)
		}
		ui.Row(c).Width(34)
	})
}
func (a *app) sortTracks(out []string) {
	if a.sortBy == "" || len(out) < 2 {
		return
	}
	// Normalize once per track instead of allocating and looking up map
	// entries twice per comparison. Retain stable ordering for equal keys using original ordinals,
	// including missing metadata and ties when sorting in reverse.
	type sortEntry struct {
		key, text string
		duration  time.Duration
		ordinal   int
	}
	rows := make([]sortEntry, len(out))
	for i, k := range out {
		t := a.songs[k]
		row := sortEntry{key: k, ordinal: i}
		switch a.sortBy {
		case "Artist":
			row.text = strings.ToLower(t.Artist)
		case "Album":
			row.text = strings.ToLower(t.Album)
		case "Duration":
			row.duration = t.Length
		default:
			row.text = strings.ToLower(t.Title)
		}
		rows[i] = row
	}
	slices.SortFunc(rows, func(x, y sortEntry) int {
		n := strings.Compare(x.text, y.text)
		if a.sortBy == "Duration" {
			n = cmp.Compare(x.duration, y.duration)
		}
		if n == 0 {
			return cmp.Compare(x.ordinal, y.ordinal)
		}
		if a.reverse {
			return -n
		}
		return n
	})
	for i, row := range rows {
		out[i] = row.key
	}
}

type songKey string

func (s screen) drag(row ui.Element, k string) {
	p := s.current()
	if p == nil || p.SmartQuery != "" || s.adding || s.query != "" || s.sortBy != "" {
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
