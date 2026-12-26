package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TDLib's deleteFile deletes only its local cache. We use a freshly
// resolved exact message and a matching validated cache path; no direct
// os.Remove on user media and no remote message deletion.
// https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1delete_file.html
type telegramCacheRemoval struct {
	key, path, rel, extra, phase string
	account                      int64
	fileID                       int
}
type telegramCacheRemovalState struct {
	cacheRemove        *telegramCacheRemoval
	cacheConfirmKey    string
	cacheRemoveMessage string
}

const telegramCachePage = "Cached Telegram audio"

func sameCachePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, xe := os.Stat(a)
	y, ye := os.Stat(b)
	return xe == nil && ye == nil && x.Mode().IsRegular() && y.Mode().IsRegular() && os.SameFile(x, y)
}
func (a *app) protectedCachePath(key, path string, id int) bool {
	if a.player != nil {
		if a.Last == key {
			return true
		}
		current := a.Last
		if strings.HasPrefix(current, "tg:") {
			if id > 0 && a.tg.files[current] == id {
				return true
			}
			current = a.telegramCachedPath(current)
		}
		if sameCachePath(current, path) {
			return true
		}
	}
	if r := a.gaplessActive(); r != nil {
		for _, k := range r.keys {
			if sameCachePath(k, path) {
				return true
			}
		}
	}
	if a.fadeIncoming != nil || a.fadeOpening {
		if sameCachePath(a.fadePath, path) || a.fadeKey == key {
			return true
		}
		if id > 0 && a.tg.files[a.fadeKey] == id {
			return true
		}
	}
	return false
}
func (a *app) cacheRemoveFail(message string) {
	a.tg.cacheRemove = nil
	a.tg.cacheRemoveMessage = message
	a.msg = message
	a.refresh()
}
func (a *app) beginCacheRemoval(key string) bool {
	t := &a.tg
	t.cacheConfirmKey = ""
	if t.cacheRemove != nil || t.want != "" {
		t.cacheRemoveMessage = "Finish the current transfer or cache removal first."
		return false
	}
	if !a.telegramCanRequest() || t.catalogReadOnly {
		a.cacheRemoveFail("Reconnect Telegram with a writable account catalog.")
		return false
	}
	rec, ok := t.catalog.Records[key]
	path := a.telegramCachedPath(key)
	if !ok || path == "" {
		a.cacheRemoveFail("This downloaded copy is no longer available.")
		return false
	}
	if a.protectedCachePath(key, path, t.files[key]) {
		a.cacheRemoveFail("This audio is open by the player. Play a different track before removing its cache.")
		return false
	}
	t.cacheRemoveMessage = ""
	j := &telegramCacheRemoval{key: key, path: path, rel: rec.CacheRel, account: t.accountID, phase: "resolve", extra: t.syncExtra("cache-resolve")}
	t.cacheRemove = j
	t.client.request("getMessage", j.extra, object{"chat_id": rec.ChatID, "message_id": rec.MessageID})
	return true
}
func (a *app) cancelCacheRemoval() {
	t := &a.tg
	t.cacheConfirmKey = ""
	if t.cacheRemove != nil && t.cacheRemove.phase == "resolve" {
		t.cacheRemove = nil
		t.cacheRemoveMessage = "Cache removal canceled."
	}
}
func (a *app) handleCacheRemoval(ev tdEvent) {
	t := &a.tg
	j := t.cacheRemove
	if j == nil || j.extra != ev.Extra || j.account != t.accountID {
		return
	}
	if ev.Type == "error" {
		a.cacheRemoveFail(fmt.Sprintf("TDLib could not remove this local copy (%d).", ev.Code))
		return
	}
	rec, exists := t.catalog.Records[j.key]
	if !exists || t.client == nil || t.state != "Ready" {
		a.cacheRemoveFail("The saved audio source is no longer available.")
		return
	}
	if j.phase == "resolve" {
		file := ev.Content.Audio.Audio
		path := a.telegramCachedPath(j.key)
		// Confirm the current TDLib file id and exact validated cache
		// identity, including size, saved path, and remote unique id.
		if ev.Type != "message" || ev.ChatID != rec.ChatID || ev.ID != rec.MessageID || ev.Content.Type != "messageAudio" ||
			!validTGFileID(file.ID) || !file.Local.Complete || !file.Local.CanBeDeleted ||
			rec.UniqueID != "" && file.Remote.UniqueID != rec.UniqueID ||
			path == "" || filepath.Clean(path) != filepath.Clean(j.path) || filepath.Clean(file.Local.Path) != filepath.Clean(j.path) ||
			rec.CacheRel != j.rel || file.Size > 0 && file.Size != rec.CacheSize {
			a.cacheRemoveFail("TDLib could not verify a removable matching cached file. Refresh and retry.")
			return
		}
		if t.want != "" || a.protectedCachePath(j.key, j.path, file.ID) {
			a.cacheRemoveFail("This audio is currently open or downloading.")
			return
		}
		j.fileID = file.ID
		j.phase = "delete"
		j.extra = t.syncExtra("cache-delete")
		// Stop a preview analysis of this same cached audio before the
		// authorized local-only TDLib operation.
		if w := a.waveformRunning; w != nil && sameCachePath(w.key.path, j.path) {
			w.cancel()
		}
		t.client.request("deleteFile", j.extra, object{"file_id": j.fileID})
		return
	}
	if j.phase != "delete" || ev.Type != "ok" {
		a.cacheRemoveFail("TDLib returned an unexpected cache-removal response.")
		return
	}
	// Never report freed disk space merely from the API's success.
	// Confirm that the original path is absent; if retained, display it.
	_, err := os.Lstat(j.path)
	if err == nil {
		a.cacheRemoveFail("TDLib accepted the request, but the local file is still present. Refresh the cache list.")
		return
	}
	var affected []string
	for key, r := range t.catalog.Records {
		if r.CacheRel != j.rel && t.files[key] != j.fileID {
			continue
		}
		if cachedTGRecordPath(a.dir, r) != "" {
			continue
		}
		r.CacheRel, r.CacheSize, r.CacheModified = "", 0, 0
		t.catalog.Records[key] = r
		delete(t.cache, key)
		affected = append(affected, key)
	}
	a.cancelTelegramExportIfStale()
	a.invalidateWaveformTracks(affected, nil)
	persisted := a.telegramPersist()
	t.cacheRemove = nil
	if errors.Is(err, os.ErrNotExist) {
		t.cacheRemoveMessage = "Local downloaded copy removed. Telegram messages are unchanged."
		a.notice = "Local copy removed"
		a.until = time.Now().Add(2200 * time.Millisecond)
	} else {
		t.cacheRemoveMessage = "Cache path is unavailable; removal could not be verified."
	}
	if !persisted {
		t.cacheRemoveMessage += " The local cache index could not be saved."
	}
	a.msg = t.cacheRemoveMessage
	a.invalidateTelegramCacheReview()
	if a.page == telegramCachePage {
		a.startTelegramCacheReview()
	}
	a.refresh()
}
