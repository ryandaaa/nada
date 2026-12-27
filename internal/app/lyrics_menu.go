package app

import (
	"fmt"
	"nada/internal/assets"
	"time"

	"github.com/egoist/mygo/ui"
)

func formatLyricDelay(delay time.Duration) string {
	if delay == 0 {
		return "0.00s"
	}
	return fmt.Sprintf("%+.2fs", delay.Seconds())
}

// The less frequent source-management actions sit in one header menu,
// keeping the actual lyric and its follow/offset controls in focus.
func (s screen) lyricsMenu() {
	c := s.c
	m := ui.MenuBase(c.Key("lyrics-options"), &s.lyricsMenuOpen)
	b := m.Trigger.Size(38, 38).Radius(8).Center().Label("Lyrics options").Tooltip("Lyrics options").Cursor(ui.CursorPointer)
	if b.Hovered() || m.Open() {
		b.Background(s.soft)
	}
	b.Children(func() {
		ui.Icon(c, assets.Symbols["More"]).Size(17, 17).TextColor(s.ink)
	})
	m.Popup(func(p ui.Element) {
		p.AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Width(174).Padding(4).Gap(2).Radius(13).Background(s.paper.Mix(s.soft, .8)).Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, .20))
		item := func(label string, fn func()) {
			row := m.Item().Height(37).Padding(0, 12).AlignItems(ui.Center).Radius(8).Label(label).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(s.soft)
			}
			row.Children(func() { s.text(label).FontSize(13) })
			if row.Clicked() {
				s.lyricsMenuOpen = false
				fn()
			}
		}
		item("Find lyrics", s.openLRCLIB)
		item("Import lyrics", func() { s.chooseLyrics(s.Last) })
		if s.LyricImports[s.Last] != "" {
			item("Use sidecar", s.removeLyricsOverride)
		}
	})
}
