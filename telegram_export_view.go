package main

import "github.com/egoist/mygo/ui"

// Only show during a copy; the filesystem owns the timing, so this uses
// truthful indeterminate feedback instead of a fabricated progress percent.
func (s screen) telegramExportView() {
	j := s.telegramExportJob
	if j == nil || j.completed {
		return
	}
	ui.Row(s.c).Margin(panelGap, -panelGap, 0, -14).Height(46).Padding(0, 18).Radius(12).Background(s.paper).Gap(12).AlignItems(ui.Center).Children(func() {
		label := "Saving local copy…"
		if j.canceled {
			label = "Canceling local copy…"
		}
		s.text(label).Font("Onest Bold").FontSize(13)
		s.text(s.songs[j.source.key].Title).Grow(1).Basis(0).FontSize(13).TextColor(s.mut)
		if !j.canceled {
			s.action("Cancel local copy", s.cancelTelegramExport)
		}
	})
}
