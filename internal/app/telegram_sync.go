package app

import (
	"fmt"
	"nada/internal/telegram"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (a *app) telegramReady() {
	t := &a.tg
	if t.client == nil || t.state != "Ready" || t.accountID != 0 || t.accountExtra != "" {
		return
	}
	t.accountExtra = t.syncExtra("account")
	t.note = "Checking the connected account…"
	t.client.request("getMe", t.accountExtra, nil)
}

func (a *app) telegramBindAccount(id int64) {
	t := &a.tg
	if id <= 0 || id > tgMaxTDID {
		t.note = "Telegram did not return a valid account identifier."
		return
	}
	a.cancelTelegramExport()
	t.accountID = id
	catalog, err := loadTGCatalog(a.dir, t.key, id)
	t.catalog = catalog
	// Reopening an existing account restores its saved sources directly.
	if len(catalog.Sources) > 0 || err != nil {
		t.active = false
	}
	t.catalogReadOnly = err != nil
	t.files = map[string]int{} // TDLib numeric file IDs are session-scoped
	t.cache = map[string]string{}
	t.tracks = map[string]track{}
	for k, record := range catalog.Records {
		t.tracks[k] = record.Track
		if path := cachedTGRecordPath(a.dir, record); path != "" {
			t.cache[k] = path
		}
	}
	a.mergeTG()
	t.note = fmt.Sprintf("%d saved sources, %d indexed tracks. Refresh when ready.", len(catalog.Sources), len(catalog.Records))
	if err != nil {
		t.note = "Saved encrypted catalog could not be opened. Existing file retained; changes are session-only."
	}
	a.scheduleTelegramAuto(time.Now())
}

func (a *app) telegramCanRequest() bool {
	t := &a.tg
	if t.client == nil || t.state != "Ready" || t.accountID == 0 {
		t.note = "Connect Telegram and wait for account verification."
		return false
	}
	return true
}

func (a *app) telegramAddSaved() {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.addExtra != "" || t.syncJob != nil {
		t.note = "A source request is already running."
		return
	}
	t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), "Saved Messages", 0
	t.client.request("createPrivateChat", t.addExtra, object{"user_id": t.accountID, "force": false})
}

func (a *app) telegramAddSource(name string) {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.addExtra != "" || t.syncJob != nil {
		t.note = "A source request is already running."
		return
	}
	normalized, err := telegram.SourceInput(name)
	if err != nil {
		t.note = err.Error()
		return
	}
	raw := name
	name = normalized
	if strings.HasPrefix(name, "https://t.me/+") {
		t.addExtra, t.addLabel, t.addID = t.syncExtra("invite"), "Private channel", 0
		if t.chat == raw {
			t.chat = ""
		}
		t.client.request("checkChatInviteLink", t.addExtra, object{"invite_link": name})
		return
	}
	if strings.HasPrefix(name, "@") {
		username := strings.TrimPrefix(name, "@")
		if username == "" || len(username) > 64 || strings.IndexFunc(username, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
		}) >= 0 {
			t.note = "Enter a valid @channel username."
			return
		}
		t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), name, 0
		t.client.request("searchPublicChat", t.addExtra, object{"username": username})
	} else if id, err := strconv.ParseInt(name, 10, 64); err == nil && validTGChat(id) {
		t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), name, id
		t.client.request("getChat", t.addExtra, object{"chat_id": id})
	} else {
		t.note = "Use a channel link, @username or chat ID."
	}
}

func (a *app) telegramAcceptSource(id int64, title string) {
	t := &a.tg
	label, expected := t.addLabel, t.addID
	t.addExtra, t.addLabel, t.addID = "", "", 0
	if !validTGChat(id) || expected != 0 && expected != id {
		t.note = "Telegram returned an unexpected chat identifier."
		return
	}
	if source := t.catalog.source(id); source == nil {
		if len(t.catalog.Sources) >= tgMaxSources {
			t.note = "Saved source limit reached."
			return
		}
		name := cleanTGText(title, 300)
		if name == "" || label == "Saved Messages" {
			name = cleanTGText(label, 300)
		}
		t.catalog.Sources = append(t.catalog.Sources, telegramSource{ID: id, Name: name})
		t.note = "Source saved."
		saved := a.telegramPersist()
		if t.active {
			t.sourceAdded, t.sourceSaved = true, saved
			t.chat = ""
		}
	} else if t.active {
		t.sourceAdded, t.sourceSaved = true, !t.catalogReadOnly
		t.chat = ""
	}
	a.telegramRefreshSource(id, false)
}

func (a *app) telegramRefreshAll() {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.syncJob != nil || t.addExtra != "" || len(t.syncQueue) > 0 {
		t.note = "A source request is already running."
		return
	}
	for _, source := range t.catalog.Sources {
		t.syncQueue = append(t.syncQueue, source.ID)
	}
	a.telegramNextSource()
}

func (a *app) telegramNextSource() {
	t := &a.tg
	if len(t.syncQueue) == 0 || t.autoRunning && (t.want != "" || t.cacheRemove != nil) {
		return
	}
	id := t.syncQueue[0]
	t.syncQueue = t.syncQueue[1:]
	a.telegramRefreshSource(id, false)
}

func (a *app) telegramRefreshSource(id int64, older bool) {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.syncJob != nil || t.addExtra != "" {
		t.note = "A source request is already running."
		return
	}
	src := t.catalog.source(id)
	if src == nil {
		t.note = "Choose a saved audio source first."
		return
	}
	job := &telegramSyncJob{source: id, before: src.Newest, high: src.Newest}
	switch {
	case older:
		if src.OlderComplete || src.OlderFrom == 0 {
			t.note = "No older page is available."
			return
		}
		job.mode, job.from = "older", src.OlderFrom
	case src.Newest == 0 && !src.OlderComplete:
		job.mode = "initial"
	default:
		job.mode, job.from = "refresh", src.RefreshFrom
		job.high = max(job.high, src.RefreshHigh)
	}
	t.syncJob = job
	a.telegramRequestPage()
}

func (a *app) telegramRequestPage() {
	t := &a.tg
	job := t.syncJob
	if job == nil || t.client == nil || t.state != "Ready" || t.accountID == 0 {
		return
	}
	job.extra = t.syncExtra("page")
	t.note = fmt.Sprintf("Indexing audio metadata (%d/%d pages)…", job.pages+1, tgPagesPerRun)
	t.client.request("searchChatMessages", job.extra, object{
		"chat_id": job.source, "query": "", "from_message_id": job.from,
		"offset": 0, "limit": tgPageSize, "filter": object{"@type": "searchMessagesFilterAudio"},
	})
}

func (a *app) telegramRememberCache(key string, record *telegramRecord, local tdSyncLocal) bool {
	if !local.Complete || local.Path == "" {
		return false
	}
	rel, info, ok := checkedTGCache(a.dir, local.Path, record.Size)
	if !ok {
		return false
	}
	prior := a.tg.catalog.Records[key]
	record.CacheRel, record.CacheSize, record.CacheModified = rel, info.Size(), info.ModTime().UnixNano()
	a.tg.cache[key] = filepath.Clean(local.Path)
	if prior.CacheRel != record.CacheRel || prior.CacheSize != record.CacheSize || prior.CacheModified != record.CacheModified {
		a.invalidateTelegramCacheReview()
	}
	return true
}

func (a *app) telegramApplyAudio(m tdSyncMessage) (key string, accepted, added, updated bool) {
	t := &a.tg
	v := m.Content.Audio
	if t.catalog.source(m.ChatID) == nil || !validTGMessage(m.ID) || m.Content.Type != "messageAudio" ||
		!validTGFileID(v.Audio.ID) || v.Audio.Size < 0 {
		return "", false, false, false
	}
	key = telegramTrackKey(m.ChatID, m.ID)
	old, exists := t.catalog.Records[key]
	if !exists && len(t.catalog.Records) >= tgMaxRecords {
		return "", false, false, false
	}
	name := cleanTGText(v.Title, 300)
	if name == "" {
		name = cleanTGText(v.FileName, 300)
	}
	if name == "" {
		name = "Telegram audio"
	}
	remoteID := strings.ToLower(v.Audio.Remote.ID)
	record := telegramRecord{
		ChatID: m.ChatID, MessageID: m.ID, Size: v.Audio.Size,
		UniqueID:   cleanTGText(v.Audio.Remote.UniqueID, 512),
		RemoteHTTP: strings.HasPrefix(remoteID, "http://") || strings.HasPrefix(remoteID, "https://"),
		Track: track{Title: name, Artist: cleanTGText(v.Performer, 300), Album: "Telegram",
			Length: time.Duration(max(0, min(v.Duration, 86400))) * time.Second},
	}
	// Retain a previous cache only when its recorded media identity has
	// not changed and its file passes validation again.
	oldID := t.files[key]
	sameMedia := record.UniqueID != "" && old.UniqueID == record.UniqueID ||
		record.UniqueID == "" && old.UniqueID == "" && old.Track == record.Track && (oldID == 0 || oldID == v.Audio.ID)
	if exists && sameMedia && (old.Size == record.Size || record.Size == 0) {
		if path := cachedTGRecordPath(a.dir, old); path != "" {
			record.CacheRel, record.CacheSize, record.CacheModified = old.CacheRel, old.CacheSize, old.CacheModified
			t.cache[key] = path
		}
	}
	if record.CacheRel == "" {
		delete(t.cache, key)
	}
	a.telegramRememberCache(key, &record, v.Audio.Local)
	t.catalog.Records[key] = record
	if j := a.telegramExportJob; j != nil && j.source.key == key {
		a.cancelTelegramExportIfStale()
	}
	t.files[key] = v.Audio.ID
	t.tracks[key] = record.Track
	return key, true, !exists, exists && old != record
}

func (a *app) telegramFinishPage(next int64, stop, stalled bool) {
	t := &a.tg
	job := t.syncJob
	src := t.catalog.source(job.source)
	if src == nil {
		t.syncJob = nil
		t.syncQueue = nil
		a.telegramAutoFinished(time.Now())
		return
	}
	if !stalled {
		switch job.mode {
		case "initial":
			if stop || job.pages >= tgPagesPerRun {
				src.Newest, src.OlderFrom, src.OlderComplete = job.high, next, next == 0
			}
		case "older":
			src.OlderFrom, src.OlderComplete = next, next == 0
		case "refresh":
			if stop {
				src.Newest, src.RefreshFrom, src.RefreshHigh = job.high, 0, 0
			} else {
				src.RefreshFrom, src.RefreshHigh = next, job.high
			}
		}
	}
	if !stop && !stalled && job.pages < tgPagesPerRun {
		job.from = next
		a.telegramRequestPage()
		return
	}
	t.syncJob = nil
	a.mergeTG()
	t.note = fmt.Sprintf("Indexed %d audio tracks (%d new, %d updated).", len(t.catalog.Records), job.added, job.updated)
	switch {
	case stalled && len(t.catalog.Records) >= tgMaxRecords:
		t.note += " Local catalog track limit reached."
	case stalled:
		t.note += " Stopped at an invalid pagination cursor; retry to continue."
	case !stop && job.pages >= tgPagesPerRun:
		if job.mode == "refresh" {
			t.note += " More new tracks remain; refresh again to continue."
		} else {
			t.note += " Older tracks remain; use Load older."
		}
	}
	a.telegramPersist()
	if len(t.syncQueue) > 0 {
		a.telegramNextSource()
	} else {
		a.telegramAutoFinished(time.Now())
	}
}

func (a *app) telegramHandlePage(ev tdEvent) {
	t := &a.tg
	job := t.syncJob
	if job == nil || ev.Extra != job.extra {
		return
	}
	if ev.Type != "foundChatMessages" && ev.Type != "messages" || len(ev.Messages) > tgPageSize {
		t.note = "Unexpected Telegram audio-index response."
		t.syncJob, t.syncQueue = nil, nil
		a.telegramAutoFinished(time.Now())
		a.mergeTG()
		a.telegramPersist()
		return
	}
	for _, m := range ev.Messages {
		if m.ChatID != job.source {
			t.note = "Telegram returned audio for an unexpected source; refresh stopped."
			t.syncJob, t.syncQueue = nil, nil
			a.telegramAutoFinished(time.Now())
			a.mergeTG()
			a.telegramPersist()
			return
		}
	}
	job.pages++
	reached := false
	minID := int64(0)
	for _, m := range ev.Messages {
		if m.ChatID != job.source || !validTGMessage(m.ID) || m.Content.Type != "messageAudio" {
			continue
		}
		if minID == 0 || m.ID < minID {
			minID = m.ID
		}
		job.high = max(job.high, m.ID)
		if job.mode == "refresh" && m.ID <= job.before {
			reached = true
		}
		_, accepted, added, updated := a.telegramApplyAudio(m)
		if accepted {
			if added {
				job.added++
			}
			if updated {
				job.updated++
			}
		}
	}
	next := ev.NextFrom
	if ev.Type == "messages" && next == 0 && len(ev.Messages) > 0 {
		// Old TDLib result types omit a cursor. Deduplicate the inclusive
		// boundary and stop if it cannot make progress.
		next = minID
	}
	stalled := next < 0 || next > tgMaxTDID || next > 0 && job.from > 0 && next >= job.from
	stop := next == 0 || reached || len(t.catalog.Records) >= tgMaxRecords
	if len(t.catalog.Records) >= tgMaxRecords {
		// Don't advance the high-water mark across tracks we could not
		// store. Report the bound clearly, and preserve indexed entries.
		stalled = true
	}
	a.telegramFinishPage(next, stop, stalled)
}

// A numeric File ID is obtained from a fresh search response or by resolving
// the exact indexed chat/message after reconnect. No media download starts
// until playback asks for that track.
