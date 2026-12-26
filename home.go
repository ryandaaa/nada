package main

import (
	"github.com/egoist/mygo/ui"
	"slices"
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
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		s.head("Your playlists")
		ui.Spacer(c)
		s.button("Import", "Import playlist", false, s.importM3U)
	})
	n, width := grid(s.contentW - 64)
	_, h := c.Size()
	width = min(width, h*.54)
	height := width / 2.4
	ui.Row(c).Gap(16).Height(height + 32).Children(func() {
		for i := range min(n, len(s.Lists)+1) {
			real := i < len(s.Lists)
			create := i == len(s.Lists)
			var pl playlist
			if real {
				pl = s.Lists[i]
			} else if create {
				pl.Name = "Create playlist"
			}
			b := ui.Column(c.Key(i)).Width(width).Gap(8)
			if real || create {
				b.Cursor(ui.CursorPointer).Label("Playlist: " + pl.Name).Focusable().OnClick(func() {
					if real {
						s.nav("list:" + pl.Name)
					} else {
						s.nav("New playlist")
					}
				})
			}
			hover := b.Hovered() || b.FocusVisible()
			amount := b.Animate("lift", flag(hover), 165*time.Millisecond)
			b.Children(func() {
				box := ui.Row(c).Height(height).Clip().Radius(13).Background(s.soft).Center()
				box.Children(func() {
					if img := s.cover(pl.Cover); img != nil {
						ui.Image(c, img).Size(width, height).Fit(ui.Cover).ObjectPosition(.5, float32(pl.Offset)).Scale(1+.03*amount, 1+.03*amount)
					} else if real {
						s.text(pl.Name).Font("Onest Bold").FontSize(24).TextColor(s.mut)
					} else if create {
						ui.Icon(c, symbols["Add"]).Size(30, 30).TextColor(s.mut)
					}
					if amount > 0 && (real || create) {
						ui.Row(c).Absolute().Top(0).Left(0).Size(width, height).Background(ui.RGBA(0, 0, 0, .12*amount))
						if real && len(pl.Songs) > 0 {
							ui.Row(c).Absolute().Bottom(12).Right(12).Size(46, 46).Radius(23).Background(ui.Hex("#ffffff")).Opacity(amount).Center().Cursor(ui.CursorPointer).Label("Play " + pl.Name).OnClick(func() {
								s.Queue = slices.Clone(pl.Songs)
								s.queueEmpty = false
								s.start(pl.Songs[0])
								s.show("Now playing")
							}).Children(func() { ui.Icon(c, symbols["Play"]).Size(22, 22).TextColor(ui.Hex("#151921")) })
						}
					}
				})
				s.text(pl.Name).Font("Onest Bold")
			})
		}
	})
}
