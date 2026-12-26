package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
	"time"
)

func init() {
	for name, path := range map[string]string{
		"Home": "M3 10l9-8 9 8v11h-6v-7H9v7H3Z", "Search": "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6",
		"Folder": "M2 6h7l3 3h10v11H2Z", "Queue": "M3 5h16M3 10h11M3 15h8M17 10v9a2 2 0 1 1-2-2h2l4-2",
		"Chevron": "M6 9l6 6 6-6", "Add": "M4 12h16M12 4v16", "Close": "M6 6l12 12M6 18L18 6", "Repeat one": "M4 11V6h16l-3-3M20 13v5H4l3 3M11 10l1-1v6", "Repeat": "M4 11V6h16l-3-3M20 13v5H4l3 3", "Shuffle": "M3 6h4l10 12h4l-3-3M3 18h4l10-12h4l-3 3",
		"Import": "M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5", "History": "M3 12a9 9 0 1 1 3 7M3 5v7h7M12 7v5l3 2", "Volume": "M3 9h4l5-5v16l-5-5H3ZM16 9a4 4 0 0 1 0 6M19 6a8 8 0 0 1 0 12", "Command": "M4 5h16v14H4ZM7 9l3 3-3 3m6 0h4", "Sleep": "M12 22a10 10 0 1 0 0-20a10 10 0 1 0 0 20M12 6v6l4 2", "Pencil": "M4 20l4-1L20 7l-4-4L4 15zM13 6l4 4", "Sort up": "M6 15l6-6 6 6", "Sort down": "M6 9l6 6 6-6", "Playlist": "M4 6h16M4 12h12M4 18h9", "Expand": "M3 9V3h6M15 3h6v6M21 15v6h-6M9 21H3v-6", "Remove": "M5 12h14",
	} {
		symbols[name] = svg(path)
	}
}

const panelGap = 6

type screen struct {
	*app
	c                              *ui.Context
	bg, paper, ink, sel, soft, mut ui.Color
	compact                        bool
}

func (a *app) view(c *ui.Context) {
	if a.syncGapless() {
		a.save()
	}
	if a.publish != nil {
		a.publish()
	}
	a.prepare(c)
	a.shortcutActions(c)
	if !a.modal && !a.commandOpen && c.Shortcut(0, ui.KeyEscape) {
		if a.mini {
			a.exitMini()
		} else if a.panel == "Edit metadata" {
			a.finishMetadata()
		} else if a.editing {
			a.editing = false
			a.msg = ""
		} else if a.more {
			a.more = false
		} else if a.pick != "" {
			a.pick = ""
		} else if a.sleepMenu {
			a.sleepMenu = false
		} else if a.sourceOpen {
			a.sourceOpen = false
		} else if a.browseOpen {
			a.browseOpen = false
		} else if a.immersive {
			a.full(false)
		} else if a.panel != "" {
			a.show("")
		} else {
			a.resetPage()
		}
	}
	w, _ := c.Size()
	s := screen{a, c, ui.Hex("#e1eaf5"), ui.Hex("#fafbfe"), ui.Hex("#19202b"), ui.Hex("#ffffff"), ui.Hex("#edf0f6"), ui.Hex("#596579"), w < 930}
	if a.Dark {
		s.bg, s.paper, s.ink, s.sel, s.soft, s.mut = ui.Hex("#202735"), ui.Hex("#16181d"), ui.Hex("#f1f4fa"), ui.Hex("#29292c"), ui.Hex("#272d38"), ui.Hex("#a6afbd")
	}
	s.bg = a.canvasColor()
	s.chrome()
	if a.mini {
		s.miniView()
		return
	}
	if a.immersive {
		s.stage()
		s.commands()
		return
	}
	ui.Column(c).Fill().Background(s.bg).Padding(0, panelGap, 0, 14).Children(func() {
		workspace := ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Stretch)
		a.sidebarW = 58 + 152*workspace.Animate("sidebar", flag(!a.Slim && !s.compact), 185*time.Millisecond)
		workspace.Children(func() { s.sidebar(); s.workspace() })
		s.footer()
	})
	s.removalToast()
	s.modalView()
	s.commands()
}

func (s screen) text(v string) ui.Element {
	return ui.Text(s.c, v).Font("Onest").FontSize(14).TextColor(s.ink).SingleLine().Ellipsis("…")
}
func (s screen) head(v string) { s.text(v).Font("Onest Bold").FontSize(22) }
func (s screen) button(name, label string, active bool, fn func()) {
	b := ui.Row(s.c.Key(name + label)).Height(38).Radius(8).Padding(10).Gap(9).AlignItems(ui.Center).Label(name).Tooltip(name).Cursor(ui.CursorPointer).Focusable().OnClick(fn)
	if label == "" {
		b.Justify(ui.Center)
	}
	if active {
		b.Background(s.sel)
	} else if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() {
		ui.Icon(s.c, symbols[name]).Size(17, 17).TextColor(s.ink)
		if label != "" {
			s.text(label).FontSize(12)
		}
	})
}
func (s screen) sidebar() {
	c := s.c
	slim := s.Slim || s.compact
	w := s.sidebarW
	ui.Column(c).Label("Navigation sidebar").Width(w).Shrink(0).Clip().Padding(0, 14, 0, 0).Children(func() {
		ui.Row(c).Height(45).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			if !slim {
				ui.Image(c, wordmark).Size(78, 27).Margin(0, 0, 0, 9).TextColor(s.ink).Label("Nada")
				ui.Column(c).Grow(1)
			}
			if !s.compact {
				s.button("Sidebar", "", false, func() { s.Slim = !s.Slim; s.save() })
			} else {
				ui.Image(c, monogram).Size(24, 23).TextColor(s.ink).Label("Nada")
			}
		})
		ui.Column(c).Height(14)
		for _, v := range []string{"Home", "Search", "Library", "Artists", "Albums", "Liked Songs"} {
			label := v
			if slim {
				label = ""
			}
			s.button(v, label, s.page == v || collectionParent(s.page) == v || v == "Library" && isExtraCollectionKind(collectionParent(s.page)) || v == "Home" && (strings.HasPrefix(s.page, "smart:") || s.page == "History"), func() { s.nav(v) })
		}
		if !slim {
			ui.Row(c).Padding(16, 0, 4, 10).AlignItems(ui.Center).Children(func() {
				s.playlistSidebarHeading()
				s.button("Add", "", false, func() { s.nav("New playlist") })
			})
		}
		ui.List(c.Key("sidebar-playlists"), &s.sidebarPlaylistList, len(s.Lists), func(i int) {
			name := s.Lists[i].Name
			b := ui.Row(c.Key("list:"+name)).Height(36).AlignItems(ui.Center).Radius(8).Padding(0, 10).Label("Open playlist " + name).Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.nav("list:" + name) })
			if slim {
				b.Justify(ui.Center)
			}
			if s.page == "list:"+name {
				b.Background(s.sel)
			} else if b.Hovered() {
				b.Background(s.soft)
			}
			b.Children(func() {
				if slim {
					ui.Icon(c, symbols["Playlist"]).Size(17, 17).TextColor(s.ink).Tooltip(name)
				} else {
					s.text(name).FontSize(12)
				}
			})
		}).Grow(1).Basis(0)

		if slim {
			s.button("Add", "", false, func() { s.nav("New playlist") })
		}
		settingsLabel := "Settings"
		if slim {
			settingsLabel = ""
		}
		s.button("Settings", settingsLabel, s.page == "Settings", func() { s.nav("Settings") })
	})
}
func (s screen) content() {
	c := s.c
	ui.Column(c).Grow(1).Basis(0).Label("Main surface").Background(s.paper).Radius(23).Clip().Children(func() {
		if s.stateWriteError != "" && s.stateWriteError != s.stateStore.warning {
			ui.Row(c).Margin(8, 18, 0).Padding(10, 12).Radius(10).Background(s.soft).AlignItems(ui.Center).Label("Settings write warning").Children(func() {
				ui.Text(c, s.stateWriteError).Font("Onest").FontSize(13).TextColor(s.ink).Grow(1).Basis(0)
			})
		}
		if s.stateStore.warning != "" {
			ui.Row(c).Margin(8, 18, 0).Padding(10, 12).Radius(10).Background(s.soft).AlignItems(ui.Center).Gap(8).Label("Settings recovery warning").Children(func() { ui.Text(c, s.stateStore.warning).Font("Onest").FontSize(13).TextColor(s.ink).Grow(1).Basis(0) })
		}

		if s.page == libraryDiagnosticsPage {
			s.libraryScanDiagnosticsView()
			return
		}
		if s.page == libraryHealthPage {
			s.libraryHealthView()
			return
		}
		if s.page == "Telegram" {
			ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(16).Children(s.telegram)
			return
		}
		if s.page == telegramCachePage {
			s.telegramCacheView()
			return
		}
		if s.page == playlistOverviewPage {
			s.playlistOverview()
			return
		}
		if s.page == "New smart playlist" {
			ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(16).Children(s.smartCreatePage)
			return
		}
		if s.page == "New playlist" {
			ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(16).Children(func() { s.extra() })
			return
		}
		if s.page == "Settings" {
			s.preferences()
			return
		}
		if s.current() != nil {
			s.playlistPage()
			return
		}
		ui.Column(c).Grow(1).Basis(0).Padding(20, 32, 10).Gap(16).Children(func() {
			ui.Row(c).Margin(0, -8, 0, 0).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Grow(1).Basis(0).Height(45).Padding(0, 16).Background(s.soft).Radius(24).Children(func() {
					ui.Icon(c, symbols["Search"]).Size(18, 18).TextColor(s.mut).Tooltip(librarySearchHelp)
					input := ui.TextInput(c.Key("search:"+s.page), &s.query).Label("Search music").Placeholder("Search songs, artists, albums").Font("Onest").TextColor(s.ink).Grow(1).Background(s.soft).BorderWidth(0)
					if s.page == "Search" {
						input.AutoFocus()
					}
					if input.Changed() {
						s.list.ScrollTo(0, ui.Start)
					}
				})
				if s.page == "Library" || len(s.paths) == 0 {
					s.button("Folder", "", false, s.folder)
					s.button("Refresh", "", false, s.reload)
				}
				s.button("Command", "", false, s.openCommands)
				s.button("Theme", "", false, func() { s.Dark = !s.Dark; s.ThemeMode = ""; s.save() })
			})
			if q := compileLibrarySearch(s.query); q.invalid != "" {
				s.text(q.invalid).TextColor(s.mut)
			} else if s.page == "Search" && q.empty() {
				s.text("Try artist:\"Name\", duration:>=5m or plays:0").FontSize(12).TextColor(s.mut)
			}
			if s.scanning {
				s.text("Reading music folders…")
			} else if s.msg != "" {
				s.text(s.msg).TextColor(s.mut)
			}
			if s.page == "History" {
				s.historyPage()
				return
			}
			if s.page == "Library" {
				s.libraryScanDiagnosticsLink()
				ui.Row(c).Gap(8).Children(func() {
					s.sourceDropdown()
					s.libraryBrowseMenu()
					ui.Spacer(c)
					s.action("Manage Telegram", func() { s.nav("Telegram") })
				})
			}
			if s.collectionGrid() {
				return
			}
			if s.extra() {
				return
			}
			title := strings.TrimPrefix(s.page, "list:")
			if strings.HasPrefix(s.page, "smart:") {
				title = smartTitle(s.page)
				s.smartLinks()
			}
			if s.page == "Home" {
				title = "Recently played"
				if len(s.Recent) == 0 {
					title = "Library"
				}
			}
			if s.query != "" || s.page == "Search" {
				title = "Search results"
			}
			if s.source == "Telegram" || s.source == "Local" {
				title = s.source
			}
			if !s.collectionHeading() {
				s.heading(title)
			}
			ids := s.visible()
			if len(ids) == 0 && !s.scanning {
				if len(s.paths) == 0 {
					s.button("Folder", "Add music folder", false, s.folder)
				} else {
					s.text("No tracks here yet.").TextColor(s.mut)
				}
			}
			s.list.Header = nil
			s.sortHeader()
			ui.List(c, &s.list, len(ids), func(j int) { s.row(j, ids[j]) }).Grow(1).Basis(0)
		})
	})
}
func (s screen) row(i int, k string) {
	c := s.c
	t := s.songs[k]
	offline := s.libraryRootUnavailable(k)
	row := ui.Row(c.Key("track:"+k)).Height(54).AlignItems(ui.Center).Padding(0, 10).Gap(14).Radius(9)
	if k == s.Last || row.Hovered() || s.selected[k] || s.panel == "Track details" && s.detailKey == k {
		row.Background(s.soft)
	}
	s.drag(row, k)
	row.Children(func() {
		play := ui.Row(c.Key("play:" + k)).Width(18).Height(38).Center()
		if !offline {
			play.Cursor(ui.CursorPointer).Focusable().Label("Play " + t.Title).Tooltip("Play " + t.Title).OnClick(func() { s.play(k) })
		} else {
			play.Tooltip("Music folder unavailable")
		}
		play.Children(func() {
			if !offline && (row.Hovered() || play.FocusVisible()) {
				ui.Icon(c, symbols["Play"]).Size(15, 15).TextColor(s.ink)
			} else if k == s.Last && s.player != nil {
				s.meter()
			} else {
				s.text(fmt.Sprint(i + 1)).TextColor(s.mut)
			}
		})
		ui.Row(c).Grow(1).Basis(0).Height(44).AlignItems(ui.Center).Focusable().Label("Details " + t.Title).Cursor(ui.CursorPointer).OnClick(func() { s.choose(i, k) }).Children(func() {
			title := s.text(t.Title).Font("Onest Bold").Grow(1.4).Basis(0)
			if offline {
				title.TextColor(s.mut)
			}
			s.text(t.Artist).TextColor(s.mut).Grow(1).Basis(0)
			if s.showAlbumColumn() {
				s.text(t.Album).TextColor(s.mut).Grow(1).Basis(0)
			}
		})
		s.heart(k)
		if offline {
			s.text("Offline").TextColor(s.mut).Width(68).Tooltip("Music folder unavailable")
		} else {
			s.text(clock(t.Length)).TextColor(s.mut).Width(68)
		}
		s.rowActions(k)
	})
}

func (s screen) showAlbumColumn() bool { return !s.compact && s.contentW >= 680 }
