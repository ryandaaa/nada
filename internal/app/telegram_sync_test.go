package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func syntheticTGKey() string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
}

type syntheticTG struct{ requests []object }

func fakeTG23(t *testing.T, dir string, account int64) (*app, *syntheticTG) {
	t.Helper()
	a := newApp(dir)
	fake := &syntheticTG{}
	a.tg = tgState{state: "Ready", key: syntheticTGKey(), client: &tdClient{send: func(_ uintptr, raw string) {
		var request object
		if err := json.Unmarshal([]byte(raw), &request); err != nil {
			t.Fatal(err)
		}
		fake.requests = append(fake.requests, request)
	}}}
	a.telegramReady()
	req := fake.last(t, "getMe")
	a.handleTelegramSync(tdEvent{Type: "user", Extra: req["@extra"].(string), ID: account})
	if a.tg.accountID != account || len(fake.requests) != 1 {
		t.Fatal("Ready should only read own identity, not search any chats", fake.requests)
	}
	return a, fake
}

func (f *syntheticTG) last(t *testing.T, kind string) object {
	t.Helper()
	if len(f.requests) == 0 {
		t.Fatal("no TDLib request")
	}
	req := f.requests[len(f.requests)-1]
	if req["@type"] != kind {
		t.Fatalf("expected %s got %+v", kind, req)
	}
	return req
}

func tgMessage23(t *testing.T, chat, message int64, file int, title string) tdSyncMessage {
	t.Helper()
	// Disposable metadata fixture only, no credentials or external music.
	raw, err := json.Marshal(object{"id": message, "chat_id": chat, "content": object{
		"@type": "messageAudio", "audio": object{"title": title, "performer": "Synthetic artist", "duration": 32,
			"file_name": "silent.wav", "audio": object{"id": file, "size": 0, "remote": object{"unique_id": fmt.Sprintf("fixture-%d", message)}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var m tdSyncMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func fakePage23(t *testing.T, a *app, f *syntheticTG, from, next int64, messages ...tdSyncMessage) tdEvent {
	t.Helper()
	req := f.last(t, "searchChatMessages")
	if req["from_message_id"] != float64(from) || req["limit"] != float64(tgPageSize) || req["offset"] != float64(0) ||
		req["query"] != "" || req["filter"].(map[string]any)["@type"] != "searchMessagesFilterAudio" {
		t.Fatalf("bad TDLib pagination parameters %+v", req)
	}
	ev := tdEvent{Type: "foundChatMessages", Extra: req["@extra"].(string), NextFrom: next, Messages: messages}
	a.handleTelegramSync(ev)
	return ev
}

func TestTelegramSyncPagination23(t *testing.T) {
	const chat int64 = -100123
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.telegramAddSource("@example_fixture")
	req := f.last(t, "searchPublicChat")
	if req["username"] != "example_fixture" {
		t.Fatal(req)
	}
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: "nada:tg:source:old", ID: 999, Title: "Stale source"})
	if len(a.tg.catalog.Sources) != 0 {
		t.Fatal("stale response added source")
	}
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: chat, Title: "Synthetic source"})
	if len(a.tg.catalog.Sources) != 1 || a.tg.catalog.Sources[0].ID != chat {
		t.Fatal("explicit source not saved")
	}
	if req := f.last(t, "searchChatMessages"); req["chat_id"] != float64(chat) {
		t.Fatal("searched wrong chat")
	}
	old := fakePage23(t, a, f, 0, 90, tgMessage23(t, chat, 100, 100, "First"))
	count := len(f.requests)
	a.handleTelegramSync(old)
	if len(f.requests) != count {
		t.Fatal("stale page issued another request")
	}
	for _, from := range []int64{90, 80, 70, 60} {
		fakePage23(t, a, f, from, from-10, tgMessage23(t, chat, from, int(from), fmt.Sprintf("Track %d", from)))
	}
	src := a.tg.catalog.source(chat)
	if a.tg.syncJob != nil || src.Newest != 100 || src.OlderFrom != 50 || src.OlderComplete ||
		len(a.tg.catalog.Records) != 5 || len(a.paths) != 5 {
		t.Fatalf("bounded initial index: %+v records=%d requests=%d", src, len(a.tg.catalog.Records), len(f.requests))
	}
	a.telegramRefreshSource(chat, false)
	fakePage23(t, a, f, 0, 90, tgMessage23(t, chat, 120, 120, "Newest"), tgMessage23(t, chat, 100, 100, "Updated first"))
	if a.tg.syncJob != nil || src.Newest != 120 || src.OlderFrom != 50 || len(a.paths) != 6 ||
		a.songs[telegramTrackKey(chat, 100)].Title != "Updated first" {
		t.Fatalf("incremental dedup/update: %+v tracks=%v", src, a.songs)
	}
	a.telegramRefreshSource(chat, true)
	fakePage23(t, a, f, 50, 0, tgMessage23(t, chat, 50, 50, "Older"))
	if !src.OlderComplete || src.OlderFrom != 0 || src.Newest != 120 || len(a.paths) != 7 {
		t.Fatalf("older pagination: %+v tracks=%d", src, len(a.paths))
	}
	for _, request := range f.requests {
		switch request["@type"] {
		case "getMe", "searchPublicChat", "searchChatMessages":
		default:
			t.Fatalf("unexpected network action during indexing: %+v", request)
		}
	}
}

func TestTelegramRefreshGapResume23(t *testing.T) {
	const chat int64 = 123
	dir := t.TempDir()
	a, f := fakeTG23(t, dir, 42)
	a.telegramAddSource("123")
	req := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: 999, Title: "Wrong"})
	if len(a.tg.catalog.Sources) != 0 {
		t.Fatal("numeric mismatch saved source")
	}
	a.telegramAddSource("123")
	req = f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: chat, Title: "Explicit source"})
	fakePage23(t, a, f, 0, 0, tgMessage23(t, chat, 100, 10, "Known"))
	a.telegramRefreshSource(chat, false)
	for i, from := range []int64{0, 900, 800, 700, 600} {
		msg := from
		if i == 0 {
			msg = 1000
		}
		fakePage23(t, a, f, from, msg-100, tgMessage23(t, chat, msg, int(msg), "New"))
	}
	src := a.tg.catalog.source(chat)
	if a.tg.syncJob != nil || src.Newest != 100 || src.RefreshFrom != 500 || src.RefreshHigh != 1000 || len(a.paths) != 6 {
		t.Fatalf("refresh high-water advanced over a gap: %+v", src)
	}
	b, g := fakeTG23(t, dir, 42)
	if len(b.paths) != 6 || len(b.tg.files) != 0 || len(g.requests) != 1 {
		t.Fatal("reconnect lost metadata, persisted ephemeral IDs, or auto-fetched sources")
	}
	b.telegramRefreshSource(chat, false)
	fakePage23(t, b, g, 500, 90, tgMessage23(t, chat, 500, 500, "Resume"), tgMessage23(t, chat, 100, 100, "Known"))
	src = b.tg.catalog.source(chat)
	if src.Newest != 1000 || src.RefreshFrom != 0 || src.RefreshHigh != 0 || len(b.paths) != 7 {
		t.Fatalf("resumed gap did not complete: %+v paths=%d", src, len(b.paths))
	}
	other, _ := fakeTG23(t, dir, 43)
	if len(other.paths) != 0 || len(other.tg.catalog.Sources) != 0 {
		t.Fatal("different account can see previous catalog")
	}
}

func TestTelegramCatalogAndCache23(t *testing.T) {
	dir := t.TempDir()
	const account int64 = 42
	const chat int64 = -101
	const message int64 = 100
	key := telegramTrackKey(chat, message)
	a, f := fakeTG23(t, dir, account)
	a.telegramAddSource("-101")
	req := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: chat, Title: "Private synthetic source"})
	base := filepath.Join(dir, "telegram", "cache")
	local := watchedFixture(t, base, "music/test.wav")
	info, err := os.Stat(local)
	if err != nil {
		t.Fatal(err)
	}
	m := tgMessage23(t, chat, message, 11, "Private synthetic title")
	m.Content.Audio.Audio.Local = tdSyncLocal{Path: local, Complete: true}
	m.Content.Audio.Audio.Size = info.Size()
	fakePage23(t, a, f, 0, 0, m)
	record := a.tg.catalog.Records[key]
	if record.CacheRel != "music"+string(filepath.Separator)+"test.wav" || a.telegramCachedPath(key) != local {
		t.Fatal("valid cache not recorded", record)
	}
	_, path, err := tgCatalogPath(dir, syntheticTGKey(), account)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("Private synthetic")) || bytes.Contains(data, []byte(local)) {
		t.Fatal("catalog persisted plaintext metadata/path", err)
	}
	b, g := fakeTG23(t, dir, account)
	if b.telegramCachedPath(key) != local || len(b.tg.files) != 0 {
		t.Fatal("cache not restored", b.tg.cache)
	}
	if path, ok := b.telegramPlaybackPath(key); !ok || path != local || len(g.requests) != 1 {
		t.Fatal("valid offline cache requires network", path, ok, g.requests)
	}
	outside := watchedFixture(t, dir, "outside.wav")
	if _, _, ok := checkedTGCache(dir, outside, 0); ok {
		t.Fatal("outside cache path accepted")
	}
	if _, _, ok := checkedTGCache(dir, filepath.Join(base, "..", "..", "outside.wav"), 0); ok {
		t.Fatal("traversal accepted")
	}
	if _, _, ok := checkedTGCache(dir, local, info.Size()+1); ok {
		t.Fatal("wrong-size cache accepted")
	}
	link := filepath.Join(base, "alias.wav")
	if err := os.Symlink(outside, link); err == nil {
		if _, _, ok := checkedTGCache(dir, link, 0); ok {
			t.Fatal("symlink accepted")
		}
	}
	if err := os.Chtimes(local, time.Now().Add(time.Second), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if b.telegramCachedPath(key) != "" {
		t.Fatal("modified cache reused")
	}
	data[len(data)-1] ^= 0x01
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTGCatalog(dir, syntheticTGKey(), account); err == nil {
		t.Fatal("tampered catalog authenticated")
	}
	c, _ := fakeTG23(t, dir, account)
	if !c.tg.catalogReadOnly || len(c.paths) != 0 {
		t.Fatal("invalid persisted metadata loaded")
	}
}

func TestTelegramPlaybackGuards23(t *testing.T) {
	dir := t.TempDir()
	const chat int64 = 123
	key := telegramTrackKey(chat, 100)
	a, f := fakeTG23(t, dir, 42)
	a.telegramAddSource("123")
	req := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: chat, Title: "Fixture"})
	fakePage23(t, a, f, 0, 0, tgMessage23(t, chat, 100, 7, "Audio"))
	// On reconnect, a numeric TDLib file identifier is deliberately not
	// trusted; an explicit Play resolves only the indexed message.
	a, f = fakeTG23(t, dir, 42)
	if _, ok := a.telegramPlaybackPath(key); ok {
		t.Fatal("uncached path considered playable")
	}
	req = f.last(t, "getMessage")
	if req["chat_id"] != float64(chat) || req["message_id"] != float64(100) {
		t.Fatal("resolved a different message", req)
	}
	m := tgMessage23(t, chat, 100, 99, "Audio")
	ev := tdEvent{Type: "message", Extra: req["@extra"].(string), ID: m.ID, ChatID: m.ChatID, Content: m.Content}
	a.handleTelegramSync(ev)
	download := f.last(t, "downloadFile")
	if download["file_id"] != float64(99) || download["synchronous"] != true {
		t.Fatal(download)
	}
	a.cancelTelegramPlayback()
	cancel := f.last(t, "cancelDownloadFile")
	if cancel["file_id"] != float64(99) || cancel["only_if_pending"] != false || a.tg.want != "" {
		t.Fatal(cancel)
	}
	// Stale resolve/download completions must neither autoplay nor
	// initiate another download, even if the completion names a file.
	count := len(f.requests)
	a.handleTelegramSync(ev)
	a.handleTelegramSync(tdEvent{Type: "file", Extra: download["@extra"].(string), ID: 99, Local: tdSyncLocal{Path: filepath.Join(dir, "untrusted.wav"), Complete: true}})
	if len(f.requests) != count || a.player != nil || a.Last != "" {
		t.Fatal("stale completion caused playback or fetching")
	}
	if _, ok := a.telegramPlaybackPath(key); ok {
		t.Fatal("uncached path")
	}
	download = f.last(t, "downloadFile")
	a.handleTelegramSync(tdEvent{Type: "file", Extra: download["@extra"].(string), ID: 999, Local: tdSyncLocal{Path: filepath.Join(dir, "untrusted.wav"), Complete: true}})
	if a.tg.want != "" || a.telegramCachedPath(key) != "" || a.player != nil {
		t.Fatal("mismatched response accepted")
	}
}

func TestTelegramWrongChatAndCursor23(t *testing.T) {
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.telegramAddSource("123")
	req := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: 123, Title: "Fixture"})
	fakePage23(t, a, f, 0, 90, tgMessage23(t, 999, 100, 1, "Wrong chat"))
	if len(a.paths) != 0 || a.tg.syncJob != nil {
		t.Fatal("unexpected chat page accepted")
	}
	a.telegramRefreshSource(123, false)
	fakePage23(t, a, f, 0, 90, tgMessage23(t, 123, 100, 1, "Correct"))
	fakePage23(t, a, f, 90, 90, tgMessage23(t, 123, 90, 2, "Duplicate cursor"))
	if a.tg.syncJob != nil || !strings.Contains(a.tg.note, "invalid pagination cursor") || a.tg.catalog.source(123).Newest != 0 {
		t.Fatal("cursor stalled without preserving previous checkpoint", a.tg.note)
	}
}

func TestTelegramSourcesNative23(t *testing.T) {
	assets.RegisterFonts()
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.telegramAddSource("-100123")
	req := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: -100123, Title: "Listening collection"})
	for _, from := range []int64{0, 90, 80, 70, 60} {
		id := from
		if id == 0 {
			id = 100
		}
		fakePage23(t, a, f, from, id-10, tgMessage23(t, -100123, id, int(id), "Synthetic song"))
	}
	a.telegramAddSaved()
	req = f.last(t, "createPrivateChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: 42, Title: "Fixture self"})
	cached := tgMessage23(t, 42, 100, 110, "Cached synthetic song")
	path := watchedFixture(t, filepath.Join(a.dir, "telegram", "cache"), "music/silent.wav")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cached.Content.Audio.Audio.Size = info.Size()
	cached.Content.Audio.Audio.Local = tdSyncLocal{Path: path, Complete: true}
	fakePage23(t, a, f, 0, 0, cached, tgMessage23(t, 42, 90, 111, "Synthetic song"))
	a.telegramAddSource("-100987")
	req = f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: -100987, Title: "Music archive"})
	fakePage23(t, a, f, 0, 0, tgMessage23(t, -100987, 100, 121, "Synthetic song"), tgMessage23(t, -100987, 90, 122, "Synthetic song"))
	a.nav("Telegram")
	builder := ui.NewTester(a.view, 1520, 960)
	builder.Advance(time.Second)
	if _, ok := builder.Find("Refresh all"); !ok {
		t.Fatal("saved source refresh unavailable", builder.Texts())
	}
	if !builder.HasText("Listening collection") {
		t.Fatal("saved source missing", builder.Texts())
	}
	if dir := os.Getenv("NADA_MILESTONE23"); dir != "" {
		snapshot(t, builder, filepath.Join(dir, "23-Telegram-Sources-Light.png"))
		a.Dark = true
		builder.Frame()
		snapshot(t, builder, filepath.Join(dir, "23-Telegram-Sources-Dark.png"))
	}
	click19(t, builder, "Refresh all")
	if req := f.last(t, "searchChatMessages"); req["chat_id"] != float64(-100123) {
		t.Fatal("wrong refreshed source", req)
	}
	// Explicit disconnect/logout cancels pending source pagination; a
	// late response must not trigger more requests for any saved source.
	req = f.last(t, "searchChatMessages")
	a.cancelTelegramSync()
	count := len(f.requests)
	a.handleTelegramSync(tdEvent{Type: "foundChatMessages", Extra: req["@extra"].(string), NextFrom: 80,
		Messages: []tdSyncMessage{tgMessage23(t, -100123, 110, 130, "Stale song")}})
	if len(f.requests) != count || a.tg.syncJob != nil || len(a.tg.catalog.Records) != 9 {
		t.Fatal("cancelled metadata request resumed or inserted stale tracks")
	}
}
