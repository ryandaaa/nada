package app

import (
	"fmt"
)

func (a *app) telegramPlaybackPath(key string) (string, bool) {
	return a.requestTelegramTransfer(key, false)
}
func (a *app) requestTelegramTransfer(key string, offline bool) (string, bool) {
	t := &a.tg
	if t.cacheRemove != nil {
		a.msg = "Wait for the selected local cache removal to finish."
		return "", false
	}
	record, exists := t.catalog.Records[key]
	if !exists || t.accountID == 0 {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "Reconnect the Telegram account and refresh this source."
		return "", false
	}
	if path := a.telegramCachedPath(key); path != "" {
		return path, true
	}
	if !a.telegramCanRequest() {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "Reconnect Telegram to download this audio."
		return "", false
	}
	if record.RemoteHTTP {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "This audio points to an external URL; Nada only plays Telegram files."
		return "", false
	}
	if t.want != "" {
		if t.want == key {
			// Keep the selected request and its exact tagged response;
			// explicit Play upgrades offline caching to playback.
			if !offline {
				t.downloadOnly = false
			}
			return "", false
		}
		if offline {
			a.msg = "Finish or cancel the current Telegram download first."
			return "", false
		}
		// Explicit Play of another uncached source wins over offline cache.
		intent := a.pendingPlayback
		a.cancelTelegramTransfer()
		a.pendingPlayback = intent
	}
	t.want, t.playKey, t.downloadOnly = key, key, offline
	t.transferProgress = telegramTransferProgress{}
	if id := t.files[key]; validTGFileID(id) {
		a.telegramRequestDownload(id)
	} else {
		t.playExtra, t.playFileID = t.syncExtra("resolve"), 0
		a.msg = ""
		t.client.request("getMessage", t.playExtra, object{"chat_id": record.ChatID, "message_id": record.MessageID})
	}
	return "", false
}

func (a *app) telegramRequestDownload(id int) {
	t := &a.tg
	if t.client == nil || t.want == "" || t.want != t.playKey || !validTGFileID(id) {
		return
	}
	t.playExtra, t.playFileID = t.syncExtra("download"), id
	t.client.progressFile.Store(int64(id))
	t.transferProgress = telegramTransferProgress{total: t.catalog.Records[t.playKey].Size}
	a.msg = ""
	// Synchronous returns only on success, failure or cancellation; no
	// partial file is ever treated as playable.
	t.client.request("downloadFile", t.playExtra, object{
		"file_id": id, "priority": 16, "offset": 0, "limit": 0, "synchronous": true,
	})
}

func (a *app) telegramPlaybackFail(message string) {
	if !a.tg.downloadOnly {
		a.pendingPlayback = nil
	}
	a.resetTelegramTransfer()
	a.msg = message
}

func (a *app) telegramHandlePlayback(ev tdEvent) {
	t := &a.tg
	key := t.playKey
	if key == "" || t.want != key || ev.Extra != t.playExtra {
		return
	}
	record, exists := t.catalog.Records[key]
	if !exists || t.accountID == 0 {
		a.telegramPlaybackFail("This Telegram audio is no longer indexed.")
		return
	}
	if ev.Type == "error" {
		a.telegramPlaybackFail(fmt.Sprintf("Telegram audio request failed (%d). Refresh the source and retry.", ev.Code))
		return
	}
	if t.playFileID == 0 {
		if ev.Type != "message" || ev.ChatID != record.ChatID || ev.ID != record.MessageID ||
			ev.Content.Type != "messageAudio" {
			a.telegramPlaybackFail("Telegram returned an unexpected audio message.")
			return
		}
		_, accepted, _, _ := a.telegramApplyAudio(tdSyncMessage{ID: ev.ID, ChatID: ev.ChatID, Content: ev.Content})
		if !accepted {
			a.telegramPlaybackFail("This Telegram audio is no longer available.")
			return
		}
		a.mergeTG()
		persisted := a.telegramPersist()
		if a.telegramCachedPath(key) != "" {
			a.completeTelegramTransfer(key, persisted)
		} else if id := t.files[key]; validTGFileID(id) {
			a.telegramRequestDownload(id)
		} else {
			a.telegramPlaybackFail("Could not resolve the Telegram file identifier.")
		}
		return
	}
	if ev.Type != "file" || ev.ID != int64(t.playFileID) || !ev.Local.Complete ||
		record.Size > 0 && ev.Size > 0 && ev.Size != record.Size {
		a.telegramPlaybackFail("Telegram did not return a complete matching audio file.")
		return
	}
	if record.Size == 0 && ev.Size > 0 {
		record.Size = ev.Size
	}
	if !a.telegramRememberCache(key, &record, ev.Local) {
		a.telegramPlaybackFail("Downloaded file is missing or outside Nada's Telegram cache.")
		return
	}
	t.catalog.Records[key] = record
	if j := a.telegramExportJob; j != nil && j.source.key == key {
		a.cancelTelegramExportIfStale()
	}
	persisted := a.telegramPersist()
	a.completeTelegramTransfer(key, persisted)
}

// Tagged extras separate account, source, page and playback requests from
// unrelated TDLib responses. Old responses cannot change a new request,
// add another source, or begin playback after cancellation.
