package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
)

func isExtraCollectionKind(kind string) bool {
	return kind == folderCollectionKind || kind == genreCollectionKind
}
func isCollectionKind(kind string) bool {
	return kind == "Artists" || kind == "Albums" || isExtraCollectionKind(kind)
}

func (s screen) libraryBrowseMenu() {
	c := s.c
	m := ui.MenuBase(c.Key("library-browse"), &s.browseOpen)
	label := "Tracks"
	if isExtraCollectionKind(s.page) {
		label = s.page
	}
	b := m.Trigger.Height(38).Gap(10).Padding(0, 13).Background(s.soft).Radius(19).AlignItems(ui.Center).Label("Browse library").Cursor(ui.CursorPointer)
	if b.Hovered() || m.Open() {
		b.Background(s.soft.Mix(s.ink, .07))
	}
	b.Children(func() {
		s.text(label).FontSize(13)
		ui.Icon(c, symbols["Chevron"]).Size(14, 14).TextColor(s.ink)
	})
	m.Popup(func(p ui.Element) {
		p.AttachTo(b, ui.AnchorBottomStart, ui.AnchorTopStart).Width(154).Padding(4).Gap(2).Radius(13).Background(s.paper).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .16))
		for _, kind := range []string{"Library", folderCollectionKind, genreCollectionKind} {
			name := kind
			if kind == "Library" {
				name = "Tracks"
			}
			item := m.Item().Height(38).Padding(0, 12).Gap(8).Radius(8).AlignItems(ui.Center).Label("Browse " + name).Cursor(ui.CursorPointer)
			if item.Highlighted() {
				item.Background(s.soft)
			}
			item.Children(func() {
				s.text(name).Grow(1).FontSize(13)
				if kind == s.page {
					ui.Icon(c, symbols["Check"]).Size(15, 15).TextColor(s.ink)
				}
			})
			if item.Clicked() {
				s.nav(kind)
			}
		}
	})
}

func (s screen) extraCollectionList() bool {
	if !isExtraCollectionKind(s.page) {
		return false
	}
	c := s.c
	groups := s.collectionGroups(s.page, s.query)
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		s.libraryBrowseMenu()
		ui.Spacer(c)
	})
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		s.head(s.page)
		name := strings.ToLower(s.page)
		if len(groups) == 1 {
			name = strings.TrimSuffix(name, "s")
		}
		s.text(fmt.Sprintf("%d %s", len(groups), name)).FontSize(12).TextColor(s.mut)
	})
	if len(groups) == 0 {
		s.text("No matching collections.").TextColor(s.mut)
		return true
	}
	s.list.Header = nil
	ui.List(c.Key("extra-collections:"+s.page), &s.list, len(groups), func(i int) {
		g := groups[i]
		b := ui.Row(c.Key(collectionRoute(g.key))).Height(62).Padding(0, 10).Radius(9).Gap(12).AlignItems(ui.Center).Label(g.key.Kind + " " + g.name + " " + g.artist).Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.openCollection(g) })
		if b.Hovered() || b.FocusVisible() {
			b.Background(s.soft)
		}
		b.Children(func() {
			if g.key.Kind == folderCollectionKind {
				ui.Icon(c, symbols["Folder"]).Size(20, 20).TextColor(s.mut)
			}
			ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
				s.text(g.name).Font("Onest Bold")
				if g.artist != "" {
					s.text(g.artist).FontSize(12).TextColor(s.mut).Tooltip(g.artist)
				} else if g.key.Kind == genreCollectionKind && g.key.Artist == "" {
					s.text("No genre tag").FontSize(12).TextColor(s.mut)
				}
			})
			s.text(countLabel(len(g.tracks))).FontSize(12).TextColor(s.mut)
			ui.Icon(c, symbols["Forward"]).Size(15, 15).TextColor(s.mut)
		})
	}).Grow(1).Basis(0)
	return true
}

func init() { symbols["Forward"] = svg("M9 6l6 6-6 6") }
