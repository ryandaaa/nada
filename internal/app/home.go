package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"time"
)

func grid(w float32) (int, float32) {
	n := 1
	for _, v := range []float32{560, 840, 1200, 1560} {
		if w >= v {
			n++
		}
	}
	return n, min(360, (w-16*float32(n-1))/float32(n))
}
func (s screen) home() {
	c := s.c
	s.smartLinks()
	n, width := grid(s.contentW - 64)
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		s.head("Your playlists")
		ui.Spacer(c)
		if len(s.Lists) > n {
			s.allPlaylistsLink()
		}
		s.button("Import", "Import playlist", false, s.importM3U)
	})
	_, h := c.Size()
	width = min(width, h*.54)
	height := width / 2.4
	ui.Row(c).Gap(16).Height(height + 32).Children(func() {
		for i := range min(n, len(s.Lists)+1) {
			real := i < len(s.Lists)
			var pl playlist
			if real {
				pl = s.Lists[i]
			} else {
				pl.Name = "Create playlist"
			}
			s.playlistTile(c.Key(i), pl, width, height, !real, false, "", s.cover(pl.Cover))
		}
	})
}

// One tile design for Home and the full overview. A missing cover stays
// typography on the normal surface; no borrowed or invented artwork.
func (s screen) playlistTile(c *ui.Context, pl playlist, width, height float32, create, overview bool, description string, img ui.ImageSource) {
	b := ui.Column(c).Width(width).Gap(8).Cursor(ui.CursorPointer).Label("Playlist: " + pl.Name).Focusable().OnClick(func() {
		if create {
			s.nav("New playlist")
		} else {
			s.nav("list:" + pl.Name)
		}
	})
	hover := b.Hovered() || b.FocusVisible()
	amount := b.Animate("lift", flag(hover), 165*time.Millisecond)
	b.Children(func() {
		box := ui.Row(c).Height(height).Clip().Radius(13).Background(s.soft).Center()
		box.Children(func() {
			if img != nil {
				ui.Image(c, img).Size(width, height).Fit(ui.Cover).ObjectPosition(.5, float32(pl.Offset)).Scale(1+.03*amount, 1+.03*amount)
			} else if create {
				ui.Icon(c, assets.Symbols["Add"]).Size(30, 30).TextColor(s.mut)
			} else if overview {
				// One quiet native placeholder, with title below like
				// every covered tile. No repeated title or extra icon box.
				ui.Icon(c, assets.Symbols["Playlist"]).Size(29, 29).TextColor(s.mut).Opacity(.65)
			} else {
				// Preserve existing Home card typography, with a safe
				// inset for long names in narrow grid columns.
				s.text(pl.Name).Font("Onest Bold").FontSize(24).TextColor(s.mut).Width(max(1, width-28)).TextAlign(ui.Center)
			}
			if amount > 0 {
				ui.Row(c).Absolute().Top(0).Left(0).Size(width, height).Background(ui.RGBA(0, 0, 0, .12*amount))
				if !create && (len(pl.Songs) > 0 || pl.SmartQuery != "") {
					ui.Row(c).Absolute().Bottom(12).Right(12).Size(46, 46).Radius(23).Background(ui.Hex("#ffffff")).Opacity(amount).Center().Cursor(ui.CursorPointer).Label("Play " + pl.Name).OnClick(func() { s.playSavedPlaylist(&pl) }).Children(func() { ui.Icon(c, assets.Symbols["Play"]).Size(22, 22).TextColor(ui.Hex("#151921")) })
				}
			}
		})
		s.text(pl.Name).Font("Onest Bold")
		if description != "" {
			s.text(description).FontSize(12).TextColor(s.mut)
		}
	})
}
