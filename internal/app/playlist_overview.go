package app

import (
	"nada/internal/assets"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const playlistOverviewPage = "Playlists"

type playlistOverviewState struct {
	playlistOverviewCoverState
	sidebarPlaylistList   ui.ListState
	playlistOverviewCols  int
	playlistOverviewQuery string
	overviewMatchQuery    string
	overviewMatchCount    int
	overviewMatches       []int
	overviewMatchValid    bool
}

// Search is ordinary folded text, scoped only to playlist names and user
// descriptions. Smart queries remain rules, not hidden search metadata.
func (a *app) playlistOverviewMatches(query string) []int {
	if len(query) > maxLibrarySearchBytes || !utf8.ValidString(query) {
		return nil
	}
	terms := strings.Fields(librarySearchFold(query))
	if len(terms) == 0 || len(terms) > maxLibrarySearchTerms {
		return nil
	}
	if a.overviewMatchValid && a.overviewMatchQuery == query && a.overviewMatchCount == len(a.Lists) {
		return a.overviewMatches
	}
	out := make([]int, 0, min(len(a.Lists), 64))
	for i, p := range a.Lists {
		name := librarySearchFold(p.Name)
		desc := librarySearchFold(a.Descriptions[p.Name])
		match := true
		for _, term := range terms {
			if !strings.Contains(name, term) && !strings.Contains(desc, term) {
				match = false
				break
			}
		}
		if match {
			out = append(out, i)
		}
	}
	a.overviewMatchQuery, a.overviewMatchCount, a.overviewMatches, a.overviewMatchValid = query, len(a.Lists), out, true
	return out
}
func (s screen) allPlaylistsLink() {
	c := s.c
	b := ui.Row(c.Key("all-playlists")).Height(38).Padding(0, 8).Radius(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Label("All playlists").OnClick(func() { s.nav(playlistOverviewPage) })
	if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() { s.text("All playlists").FontSize(13).TextColor(s.mut) })
}
func (s screen) playlistSidebarHeading() {
	c := s.c
	b := ui.Row(c.Key("playlist-overview-heading")).Grow(1).Height(38).Radius(8).Padding(0, 4).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Label("Playlists").Tooltip("Browse playlists").OnClick(func() { s.nav(playlistOverviewPage) })
	if s.page == playlistOverviewPage {
		b.Background(s.sel)
	} else if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() {
		text := s.text("Playlists").FontSize(12).TextColor(s.sidebarMuted())
		if s.page == playlistOverviewPage {
			text.Font("Onest Bold").TextColor(s.ink)
		}
	})
}
func (s screen) playlistOverview() {
	c := s.c
	ui.Column(c).Grow(1).Basis(0).Padding(20, 32, 10).Gap(16).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			s.head("Playlists")
			ui.Spacer(c)
			s.action("New playlist", func() { s.nav("New playlist") })
			s.button("Import", "Import playlist", false, s.importM3U)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(5).Grow(1).Basis(0).Height(45).Padding(0, 16).Background(s.soft).Radius(24).Children(func() {
				ui.Icon(c, assets.Symbols["Search"]).Size(18, 18).TextColor(s.mut)
				input := ui.TextInput(c.Key("playlist-overview-search"), &s.query).Label("Search playlists").Placeholder("Search playlists").Font("Onest").TextColor(s.ink).Grow(1).Background(s.soft).BorderWidth(0)
				if input.Changed() {
					s.list.ScrollTo(0, ui.Start)
				}
			})
			s.button("Command", "", false, s.openCommands)
			s.button("Theme", "", false, func() { s.Dark = !s.Dark; s.ThemeMode = ""; s.save() })
		})
		if s.msg != "" {
			s.text(s.msg).TextColor(s.mut)
		}
		if len(s.Lists) == 0 {
			s.text("No playlists yet.").TextColor(s.mut)
			return
		}
		if len(s.query) > maxLibrarySearchBytes || !utf8.ValidString(s.query) {
			s.text("Search is too long or invalid.").TextColor(s.mut)
			return
		}
		if len(strings.Fields(s.query)) > maxLibrarySearchTerms {
			s.text("Use at most 48 search terms.").TextColor(s.mut)
			return
		}
		search := strings.TrimSpace(s.query) != ""
		matches := s.playlistOverviewMatches(s.query)
		count := len(s.Lists)
		if search {
			count = len(matches)
		}
		if count == 0 {
			s.text("No matching playlists.").TextColor(s.mut)
			return
		}
		cols, width := grid(max(80, s.contentW-64-8))
		_, h := c.Size()
		width = min(width, h*.54)
		height := width / 2.4
		rows := (count + cols - 1) / cols
		// Preserve the leading item's approximate position when a resize
		// changes the number of cards per virtualized row.
		if s.playlistOverviewQuery != s.query {
			s.list.ScrollTo(0, ui.Start)
		} else if old := s.playlistOverviewCols; old > 0 && old != cols {
			first, _ := s.list.Visible()
			s.list.ScrollTo(min(rows-1, max(0, first)*old/cols), ui.Start)
		}
		s.playlistOverviewCols = cols
		s.playlistOverviewQuery = s.query
		s.list.Header = nil
		first, last := s.list.Visible()
		if first < 0 || last < first {
			first, last = 0, min(rows-1, 1)
		}
		indexAt := func(i int) int {
			if search {
				return matches[i]
			}
			return i
		}
		ui.List(c.Key("playlist-overview-grid"), &s.list, rows, func(row int) {
			start, end := row*cols, min((row+1)*cols, count)
			rowHeight := height + 44
			for i := start; i < end; i++ {
				if s.Descriptions[s.Lists[indexAt(i)].Name] != "" {
					rowHeight = height + 64
					break
				}
			}
			ui.Row(c).Height(rowHeight).Gap(16).AlignItems(ui.Start).Children(func() {
				for i := start; i < end; i++ {
					p := s.Lists[indexAt(i)]
					// Only visible rows may schedule a fresh thumbnail.
					// Overscan can use already cached actual covers.
					img := s.playlistOverviewCover(p.Cover, row >= first && row <= last)
					s.playlistTile(c.Key(p.Name), p, width, height, false, true, s.Descriptions[p.Name], img)
				}
			})
		}).Grow(1).Basis(0)
	})
}
