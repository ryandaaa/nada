package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
)

func sourceLabel(v string) string {
	if v == "" {
		return "All sources"
	}
	return v
}

func (s screen) sourceDropdown() {
	c := s.c
	sel := ui.SelectBaseOpen(c.Key("library-source"), &s.source, &s.sourceOpen)
	trigger := sel.Trigger.Height(38).Gap(2).AlignItems(ui.Center).Label("Music source").Cursor(ui.CursorPointer)
	bg := s.soft
	if trigger.Hovered() || sel.Open() {
		bg = s.soft.Mix(s.ink, .07)
	}
	trigger.Children(func() {
		ui.Row(c).Height(38).Padding(0, 13).Radius(19, 5, 5, 19).AlignItems(ui.Center).Background(bg).Children(func() {
			s.text(sourceLabel(s.source)).FontSize(13)
		})
		ui.Row(c).Size(32, 38).Radius(5, 19, 19, 5).Center().Background(bg).Children(func() {
			ui.Icon(c, assets.Symbols["Chevron"]).Size(15, 15).TextColor(s.ink)
		})
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Gap(2).Radius(13).Background(s.paper).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .16))
		for _, value := range []string{"", "Local", "Telegram"} {
			item := sel.Item(value).Height(38).Padding(0, 12).Gap(8).Radius(8).AlignItems(ui.Center).Label(sourceLabel(value)).Cursor(ui.CursorPointer)
			if item.Highlighted() {
				item.Background(s.soft)
			}
			item.Children(func() {
				s.text(sourceLabel(value)).FontSize(13).Grow(1)
				if s.source == value {
					ui.Icon(c, assets.Symbols["Check"]).Size(15, 15).TextColor(s.ink)
				}
			})
		}
	})
	if trigger.Changed() {
		s.list.ScrollTo(0, ui.Start)
		s.cached = false
	}
}
