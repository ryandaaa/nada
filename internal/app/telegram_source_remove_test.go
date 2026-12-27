package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func removalFixture47(t *testing.T) (*app, *syntheticTG, string, string, string) {
	t.Helper()
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.tg.catalog.Sources = []telegramSource{{ID: -100123, Name: "Private fixture"}, {ID: 123, Name: "Second fixture"}}
	key, ok, _, _ := a.telegramApplyAudio(tgMessage23(t, -100123, 11, 100, "First song"))
	if !ok {
		t.Fatal("fixture first")
	}
	other, ok, _, _ := a.telegramApplyAudio(tgMessage23(t, 123, 12, 101, "Second song"))
	if !ok {
		t.Fatal("fixture second")
	}
	cache := filepath.Join(a.dir, "telegram", "cache", "music", "silent.wav")
	if err := os.MkdirAll(filepath.Dir(cache), 0700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("synthetic cached file; no audio content")
	if err := os.WriteFile(cache, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := a.tg.catalog.Records[key]
	r.Size = int64(len(raw))
	if !a.telegramRememberCache(key, &r, tdSyncLocal{Path: cache, Complete: true}) {
		t.Fatal("cache fixture rejected")
	}
	a.tg.catalog.Records[key] = r
	a.mergeTG()
	if !a.telegramPersist() {
		t.Fatal("fixture persist")
	}
	a.paths = append(a.paths, "local.wav")
	a.songs["local.wav"] = track{Title: "Local"}
	a.Queue = []string{key, other, "local.wav"}
	a.Lists = []playlist{{Name: "Personal", Songs: []string{key, other}}}
	a.Likes[key] = true
	return a, f, key, other, cache
}

func TestTelegramRemoveSourceTransaction47(t *testing.T) {
	a, f, key, other, cache := removalFixture47(t)
	before := len(f.requests)
	if a.removeTelegramSource(-100123) {
		t.Fatal("removed without confirmation")
	}
	a.confirmTelegramSourceRemoval(-100123)
	if !a.removeTelegramSource(-100123) {
		t.Fatal(a.tg.note)
	}
	if a.tg.catalog.source(-100123) != nil || a.tg.catalog.source(123) == nil {
		t.Fatal("removed wrong source")
	}
	if _, ok := a.songs[key]; ok || slices.Contains(a.paths, key) || slices.Contains(a.Queue, key) {
		t.Fatal("removed source track remains")
	}
	if _, ok := a.songs[other]; !ok || !slices.Contains(a.Queue, other) || !slices.Contains(a.Queue, "local.wav") {
		t.Fatal("unrelated music removed")
	}
	if !a.Likes[key] || !slices.Contains(a.Lists[0].Songs, key) {
		t.Fatal("playlist or likes lost")
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatal("cached file was deleted", err)
	}
	if len(f.requests) != before {
		t.Fatalf("unexpected TDLib call: %v", f.requests[before:])
	}
	reopened, e := loadTGCatalog(a.dir, a.tg.key, 42)
	if e != nil || reopened.source(-100123) != nil || reopened.source(123) == nil || len(reopened.Records) != 1 {
		t.Fatal("catalog not persisted", e)
	}
}

func TestTelegramRemoveSourceRollback47(t *testing.T) {
	a, f, key, _, cache := removalFixture47(t)
	before := len(f.requests)
	_, path, e := tgCatalogPath(a.dir, a.tg.key, 42)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(path, path+".saved"); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	a.confirmTelegramSourceRemoval(-100123)
	if a.removeTelegramSource(-100123) {
		t.Fatal("removal ignored failed persistence")
	}
	if a.tg.catalog.source(-100123) == nil || !slices.Contains(a.paths, key) || !slices.Contains(a.Queue, key) {
		t.Fatal("failure mutated source or queue")
	}
	if _, e = os.Stat(cache); e != nil {
		t.Fatal(e)
	}
	if len(f.requests) != before {
		t.Fatal("failure sent request")
	}
}

func TestTelegramRemoveSourceActiveAndBusy47(t *testing.T) {
	a, f, key, other, _ := removalFixture47(t)
	a.Last = key
	a.Position = 12 * time.Second
	a.inspectTrack(key)
	a.tg.syncJob = &telegramSyncJob{source: 123}
	a.confirmTelegramSourceRemoval(-100123)
	if a.tg.removeSourceConfirm != 0 || a.removeTelegramSource(-100123) {
		t.Fatal("busy removal accepted")
	}
	a.tg.syncJob = nil
	before := len(f.requests)
	a.confirmTelegramSourceRemoval(-100123)
	if !a.removeTelegramSource(-100123) {
		t.Fatal(a.tg.note)
	}
	if a.Last != "" || a.Position != 0 || a.detailKey != "" || a.panel != "" || a.player != nil {
		t.Fatal("removed active source left stale playback/detail")
	}
	if !slices.Equal(a.Queue, []string{other, "local.wav"}) {
		t.Fatal(a.Queue)
	}
	if len(f.requests) != before {
		t.Fatal("removed source changed Telegram")
	}
}

func TestTelegramRemoveSourceNative47(t *testing.T) {
	assets.RegisterFonts()
	a, _, key, _, _ := removalFixture47(t)
	a.nav("Telegram")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "Remove source Private fixture")
	if !tt.HasText("Remove from Nada?") {
		t.Fatal(tt.Texts())
	}
	click19(t, tt, "Cancel")
	if a.tg.catalog.source(-100123) == nil {
		t.Fatal("cancel removed source")
	}
	click19(t, tt, "Remove source Private fixture")
	click19(t, tt, "Remove source")
	if a.tg.catalog.source(-100123) != nil || slices.Contains(a.paths, key) {
		t.Fatal("native removal failed")
	}
	if _, ok := tt.Find("Remove source Second fixture"); !ok {
		t.Fatal("other source disappeared")
	}
}

func TestTelegramPrivateLinks47(t *testing.T) {
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.telegramAddSource("https://t.me/c/1234567890/42")
	req := f.last(t, "getChat")
	if req["chat_id"] != float64(-1001234567890) {
		t.Fatalf("wrong channel ID: %v", req)
	}
	a.cancelTelegramRefresh()
	for _, info := range []tdEvent{{Type: "chatInviteLinkInfo", ChatID: 0}, {Type: "chatInviteLinkInfo", ChatID: -100123, AccessibleFor: 60}} {
		a.telegramAddSource("https://t.me/+synthetic_fixture")
		invite := f.last(t, "checkChatInviteLink")
		if invite["invite_link"] != "https://t.me/+synthetic_fixture" {
			t.Fatal("wrong invite")
		}
		info.Extra = invite["@extra"].(string)
		n := len(f.requests)
		a.handleTelegramSync(info)
		if a.tg.addExtra != "" || len(a.tg.catalog.Sources) != 0 || len(f.requests) != n {
			t.Fatal("temporary/private preview was joined or indexed")
		}
	}
	a.telegramAddSource("https://t.me/joinchat/synthetic_fixture")
	invite := f.last(t, "checkChatInviteLink")
	a.handleTelegramSync(tdEvent{Type: "chatInviteLinkInfo", Extra: invite["@extra"].(string), ChatID: -100123})
	req = f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: -100123, Title: "Private fixture"})
	if src := a.tg.catalog.source(-100123); src == nil || src.Name != "Private fixture" {
		t.Fatal("joined channel not saved")
	}
	f.last(t, "searchChatMessages")
	for _, req := range f.requests {
		if req["@type"] == "joinChatByInviteLink" || req["@type"] == "joinChat" {
			t.Fatal("unexpected join")
		}
	}
}
