package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func cachedRemovalFixture(t *testing.T) (*app, *syntheticTG, string, string, string) {
	t.Helper()
	a, f, k, other := tgTransferFixture(t)
	a.downloadTelegramOffline(k)
	a.handleTelegramSync(tgCompleteFixture(t, a, f, k, 7))
	path := a.telegramCachedPath(k)
	if path == "" {
		t.Fatal("fixture cache missing", a.msg)
	}
	return a, f, k, other, path
}
func cacheResolveEvent(t *testing.T, a *app, f *syntheticTG, key, path string, id int, deletable bool) tdEvent {
	t.Helper()
	req := f.last(t, "getMessage")
	rec := a.tg.catalog.Records[key]
	if req["chat_id"] != float64(rec.ChatID) || req["message_id"] != float64(rec.MessageID) {
		t.Fatal("wrong fresh message", req)
	}
	m := tgMessage23(t, rec.ChatID, rec.MessageID, id, rec.Track.Title)
	m.Content.Audio.Audio.Size = rec.CacheSize
	m.Content.Audio.Audio.Remote.UniqueID = rec.UniqueID
	m.Content.Audio.Audio.Local = tdSyncLocal{Path: path, Complete: true, CanBeDeleted: deletable, Downloaded: rec.CacheSize}
	return tdEvent{Type: "message", Extra: req["@extra"].(string), ID: m.ID, ChatID: m.ChatID, Content: m.Content}
}
func waitCacheReview(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		a.pollTelegramCacheReview()
		if a.tg.cacheReviewJob == nil && !a.tg.cacheReviewRescan {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("review did not finish")
}
func TestTelegramCacheRemovalExact32(t *testing.T) {
	a, f, k, _, path := cachedRemovalFixture(t)
	a.openTelegramCacheReview()
	waitCacheReview(t, a)
	r := a.tg.cacheReview
	if r == nil || len(r.Rows) != 1 || r.CachedTracks != 1 || r.TotalBytes <= 0 {
		t.Fatal("bad review", r, a.tg.cacheReviewMessage)
	}
	n := len(f.requests)
	a.confirmTelegramCacheCopy(k)
	if len(f.requests) != n || a.tg.cacheRemove != nil {
		t.Fatal("review confirmation performed action")
	}
	if !a.beginCacheRemoval(k) {
		t.Fatal(a.msg)
	}
	req := f.last(t, "getMessage")
	if req["message_id"] != float64(100) {
		t.Fatal(req)
	}
	a.handleTelegramSync(cacheResolveEvent(t, a, f, k, path, 77, true))
	del := f.last(t, "deleteFile")
	if del["file_id"] != float64(77) || a.tg.cacheRemove.phase != "delete" {
		t.Fatal("old session id used", del)
	}
	n = len(f.requests)
	if a.start(k) || len(f.requests) != n || a.telegramCachedPath(k) == "" {
		t.Fatal("play during removal admitted")
	}
	// Only the synthetic test fixture is removed to simulate TDLib's
	// observed local response; application code never unlinks it itself.
	if e := os.Remove(path); e != nil {
		t.Fatal(e)
	}
	a.handleTelegramSync(tdEvent{Type: "ok", Extra: del["@extra"].(string)})
	waitCacheReview(t, a)
	if a.tg.cacheRemove != nil || a.telegramCachedPath(k) != "" || a.tg.catalog.Records[k].CacheRel != "" || a.songs[k].Title == "" {
		t.Fatal("removed local copy erased metadata or stale cache", a.tg.cacheRemoveMessage)
	}
	if a.tg.cacheReview == nil || len(a.tg.cacheReview.Rows) != 0 || a.tg.cacheReview.TotalBytes != 0 {
		t.Fatal("review stale after removal", a.tg.cacheReview)
	}
	for _, r := range f.requests {
		if r["@type"] == "deleteMessages" {
			t.Fatal("remote message deletion")
		}
	}
	b, _ := fakeTG23(t, a.dir, 42)
	if b.tg.catalog.Records[k].MessageID != 100 || b.telegramCachedPath(k) != "" {
		t.Fatal("cache removal not persisted or metadata lost")
	}
}
func TestTelegramCacheRemovalGuards32(t *testing.T) {
	a, f, k, other, path := cachedRemovalFixture(t)
	// Alias a shared file in the same catalog to protect the actual
	// open path even if the selected message key is different.
	r := a.tg.catalog.Records[k]
	o := a.tg.catalog.Records[other]
	o.CacheRel, o.CacheSize, o.CacheModified = r.CacheRel, r.CacheSize, r.CacheModified
	a.tg.catalog.Records[other] = o
	if !a.playCollection([]string{k, other}, k) {
		t.Fatal(a.msg)
	}
	n := len(f.requests)
	if a.beginCacheRemoval(other) || len(f.requests) != n {
		t.Fatal("active shared cache file deletion allowed")
	}
	a.close()
	if !a.beginCacheRemoval(other) {
		t.Fatal(a.msg)
	}
	stale := cacheResolveEvent(t, a, f, other, path, 9, true)
	a.cancelCacheRemoval()
	n = len(f.requests)
	a.handleTelegramSync(stale)
	if len(f.requests) != n || a.tg.cacheRemove != nil {
		t.Fatal("canceled resolve sent delete")
	}
	if !a.beginCacheRemoval(other) {
		t.Fatal(a.msg)
	}
	ev := cacheResolveEvent(t, a, f, other, path, 9, false)
	n = len(f.requests)
	a.handleTelegramSync(ev)
	if len(f.requests) != n || a.tg.cacheRemove != nil || a.telegramCachedPath(other) == "" {
		t.Fatal("non-removable file admitted")
	}
	if !a.beginCacheRemoval(other) {
		t.Fatal(a.msg)
	}
	ev = cacheResolveEvent(t, a, f, other, filepath.Join(a.dir, "outside.wav"), 9, true)
	n = len(f.requests)
	a.handleTelegramSync(ev)
	if len(f.requests) != n || a.tg.cacheRemove != nil {
		t.Fatal("wrong path admitted")
	}
}
func TestTelegramCacheRemovalUnverified32(t *testing.T) {
	a, f, k, _, path := cachedRemovalFixture(t)
	if !a.beginCacheRemoval(k) {
		t.Fatal(a.msg)
	}
	a.handleTelegramSync(cacheResolveEvent(t, a, f, k, path, 77, true))
	del := f.last(t, "deleteFile")
	a.handleTelegramSync(tdEvent{Type: "ok", Extra: del["@extra"].(string)})
	if a.telegramCachedPath(k) == "" || !strings.Contains(a.tg.cacheRemoveMessage, "still present") {
		t.Fatal("claimed deletion without file evidence", a.tg.cacheRemoveMessage)
	}
}
func TestTelegramCacheReviewNative32(t *testing.T) {
	assets.RegisterFonts()
	a, f, k, _, _ := cachedRemovalFixture(t)
	a.nav("Telegram")
	tt := ui.NewTester(a.view, 1520, 960)
	click := func(v string) {
		t.Helper()
		if e := tt.Click(v); e != nil {
			t.Fatal(e, tt.Texts())
		}
	}
	click("Review cache")
	waitCacheReview(t, a)
	tt.Frame()
	if a.page != telegramCachePage || a.tg.cacheReview == nil {
		t.Fatal(a.page, a.tg.cacheReview)
	}
	if d := os.Getenv("NADA_MILESTONE32"); d != "" {
		snapshot(t, tt, filepath.Join(d, "32-Cache-Review-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "32-Cache-Review-Dark.png"))
	}
	n := len(f.requests)
	click("Remove cached Quiet Horizon")
	if a.tg.cacheConfirmKey != k || len(f.requests) != n {
		t.Fatal("confirmation did not guard removal")
	}
	if d := os.Getenv("NADA_MILESTONE32"); d != "" {
		snapshot(t, tt, filepath.Join(d, "32-Cache-Confirm-Dark.png"))
	}
	click("Cancel")
	if a.tg.cacheConfirmKey != "" || len(f.requests) != n {
		t.Fatal("confirmation cancel failed")
	}
}
