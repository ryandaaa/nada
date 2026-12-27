package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
)

func (s screen) telegramSources() {
	t := &s.tg
	c := s.c
	if t.accountID == 0 {
		if t.accountExtra == "" {
			s.action("Retry account check", s.telegramReady)
		}
		return
	}
	busy := t.syncJob != nil || t.addExtra != "" || len(t.syncQueue) > 0
	if len(t.catalog.Sources) == 0 {
		s.text("No saved audio sources.").TextColor(s.mut)
		if busy {
			s.action("Cancel refresh", s.cancelTelegramRefresh)
		}
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		s.text("Saved sources").Font("Onest Bold").Grow(1)
		if !busy {
			s.action("Refresh all", s.telegramRefreshAll)
		} else {
			s.action("Cancel refresh", s.cancelTelegramRefresh)
		}
	})
	counts, cached := map[int64]int{}, map[int64]int{}
	for key, r := range t.catalog.Records {
		counts[r.ChatID]++
		if t.cache[key] != "" {
			cached[r.ChatID]++
		}
	}
	ui.Scroll(c).Grow(1).Basis(0).Gap(8).Children(func() {
		for _, src := range t.catalog.Sources {
			ui.Row(c.Key(fmt.Sprintf("telegram-source:%d", src.ID))).AlignItems(ui.Center).Gap(12).Padding(9, 0).Children(func() {
				ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
					s.text(src.Name).Font("Onest Bold")
					n := counts[src.ID]
					unit := "tracks"
					if n == 1 {
						unit = "track"
					}
					s.text(fmt.Sprintf("%d %s, %d cached", n, unit, cached[src.ID])).FontSize(12).TextColor(s.mut)
				})
				ui.Row(c).Wrap().Gap(8).Children(func() {
					if t.removeSourceConfirm == src.ID {
						s.telegramRemoveSourceRow(src)
						return
					}
					if !busy {
						label := "Refresh"
						if src.RefreshFrom != 0 {
							label = "Continue refresh"
						}
						s.action(label, func() { s.telegramRefreshSource(src.ID, false) })
						if src.OlderFrom != 0 && !src.OlderComplete {
							s.action("Load older", func() { s.telegramRefreshSource(src.ID, true) })
						}
						s.telegramRemoveSourceRow(src)
					}
				})
			})
		}
	})
}

// Called only by an explicit playback cancel/switch. Cancel an actual
// ongoing download, never delete a file/message. Invalidates tagged
// resolve/download responses before TDLib can return their completion.
