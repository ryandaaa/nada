package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
)

func (s screen) metadataArtworkMenu(bulk bool) {
	c := s.c
	d := &s.metadataDraft
	m := ui.MenuBase(c.Key("metadata-artwork-menu"), &s.metadataArtworkMenuOpen)
	b := m.Trigger.Height(38).Gap(10).Padding(0, 13).Background(s.soft).Radius(19).AlignItems(ui.Center).Label("Artwork options").Cursor(ui.CursorPointer)
	if b.Hovered() || m.Open() {
		b.Background(s.soft.Mix(s.ink, .07))
	}
	b.Children(func() {
		s.text("Artwork").FontSize(13).Grow(1)
		ui.Icon(c, assets.Symbols["Chevron"]).Size(14, 14).TextColor(s.ink)
	})
	m.Popup(func(p ui.Element) {
		p.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(188).Padding(4).Gap(2).Radius(13).Background(s.paper.Mix(s.soft, .8)).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .20))
		item := func(label string, fn func()) {
			row := m.Item().Height(37).Padding(0, 12).AlignItems(ui.Center).Radius(8).Label(label).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(s.soft)
			}
			row.Children(func() { s.text(label).FontSize(13) })
			if row.Clicked() {
				s.metadataArtworkMenuOpen = false
				fn()
			}
		}
		item("Choose artwork", s.pickMetadataArt)
		if !bulk && s.mbCoverAvailable() {
			item("Find album cover", s.openMBCover)
		}
		hasArt := len(d.art) > 0
		for _, k := range d.keys {
			hasArt = hasArt || s.MetadataOverrides[k].Art != ""
		}
		if hasArt && !d.removeArt {
			item("Use original artwork", func() { d.art = nil; d.preview = nil; d.removeArt = true; d.message = "" })
		}
	})
}
