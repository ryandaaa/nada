package app

import (
	"maps"
	"nada/internal/assets"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Removing a source is a local catalog transaction. It never sends a
// Telegram request, leaves a channel, deletes a message or deletes audio.
func (a *app) telegramSourceRemovalAvailable() bool {
	t := &a.tg
	return t.client != nil && t.state == "Ready" && t.accountID != 0 &&
		!t.catalogReadOnly && t.syncJob == nil && t.addExtra == "" && len(t.syncQueue) == 0 &&
		t.want == "" && t.cacheRemove == nil && a.telegramExportJob == nil
}

func (a *app) confirmTelegramSourceRemoval(id int64) {
	if !a.telegramSourceRemovalAvailable() || a.tg.catalog.source(id) == nil {
		a.tg.note = "Finish the current Telegram operation before removing a source."
		return
	}
	a.tg.removeSourceConfirm = id
	a.tg.note = ""
}

func (a *app) removeTelegramSource(id int64) bool {
	t := &a.tg
	if t.removeSourceConfirm != id || id == 0 || !a.telegramSourceRemovalAvailable() || t.catalog.source(id) == nil {
		t.note = "Source removal unavailable. Refresh the source list and retry."
		return false
	}
	// Save a separately allocated catalog before changing visible state.
	// A failed write retains every existing source, cache and player.
	next := t.catalog
	next.Sources = slices.Clone(next.Sources)
	next.Sources = slices.DeleteFunc(next.Sources, func(src telegramSource) bool { return src.ID == id })
	next.Records = maps.Clone(next.Records)
	removed := map[string]bool{}
	for key, record := range next.Records {
		if record.ChatID == id {
			removed[key] = true
			delete(next.Records, key)
		}
	}
	if err := saveTGCatalog(a.dir, t.key, next); err != nil {
		t.note = "Could not remove source from the encrypted catalog."
		return false
	}
	t.catalog = next
	t.removeSourceConfirm = 0
	t.note = ""
	if removed[a.Last] {
		a.close()
		a.Last, a.Position = "", 0
		a.lyrics = nil
		a.lyricsTimed = false
		a.tint = ui.Transparent
		a.artwork = nil
	} else if removed[a.fadeKey] || slices.ContainsFunc(a.Queue, func(key string) bool { return removed[key] }) {
		// A queued track may be a crossfade target. Cancel the speculative
		// transition but keep playback of an unrelated current track.
		a.cancelCrossfade()
	}
	if a.pendingPlayback != nil && removed[a.pendingPlayback.key] {
		a.pendingPlayback = nil
	}
	if removed[a.detailKey] {
		a.detailKey, a.detailArt = "", nil
		a.detailQueue = nil
		if a.panel == "Track details" {
			a.show("")
		}
	}
	for _, key := range a.metadataDraft.keys {
		if removed[key] {
			a.cancelMusicBrainz()
			a.metadataDraft = metadataDraft{}
			if a.panel == "Edit metadata" {
				a.show("")
			}
			break
		}
	}
	for key := range removed {
		delete(t.tracks, key)
		delete(t.files, key)
		delete(t.cache, key)
		delete(a.songs, key)
		delete(a.metadataBase, key)
		delete(a.selected, key)
	}
	a.paths = slices.DeleteFunc(a.paths, func(key string) bool { return removed[key] })
	priorQueue := len(a.Queue)
	a.Queue = slices.DeleteFunc(a.Queue, func(key string) bool { return removed[key] })
	if priorQueue > 0 && len(a.Queue) == 0 {
		a.queueEmpty = true
	}
	// Likes, playlist references, editing overrides and listening history
	// remain reversible local references if the source is added again.
	a.cached = false
	a.invalidateCollections()
	a.invalidateTelegramCacheReview()
	t.cacheConfirmKey = ""
	a.syncShuffleOrder()
	a.telegramAutoFinished(time.Now())
	a.save()
	return true
}

func (s screen) telegramRemoveSourceRow(src telegramSource) {
	c, t := s.c, &s.tg
	if t.removeSourceConfirm == src.ID {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			s.text("Remove from Nada?").FontSize(13).TextColor(s.mut).Grow(1)
			s.action("Cancel", func() { t.removeSourceConfirm = 0; t.note = "" })
			s.option("Remove source", true, func() { s.removeTelegramSource(src.ID) })
		})
		return
	}
	if !s.telegramSourceRemovalAvailable() {
		return
	}
	b := ui.Row(c.Key("remove-source-button")).Size(38, 38).Center().Radius(8).Cursor(ui.CursorPointer).Focusable().Label("Remove source " + src.Name).Tooltip("Remove source from Nada only").OnClick(func() { s.confirmTelegramSourceRemoval(src.ID) })
	if b.Hovered() || b.FocusVisible() {
		b.Background(s.soft)
	}
	b.Children(func() { ui.Icon(c, assets.Symbols["Remove"]).Size(17, 17).TextColor(s.mut) })
}
