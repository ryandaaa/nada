package app

import (
	"encoding/json"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func tgTransferFixture(t *testing.T) (*app, *syntheticTG, string, string) {
	t.Helper()
	a, f := fakeTG23(t, t.TempDir(), 42)
	a.telegramAddSource("123")
	r := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: r["@extra"].(string), ID: 123, Title: "Test collection"})
	m1 := tgMessage23(t, 123, 100, 7, "Quiet Horizon")
	m2 := tgMessage23(t, 123, 90, 8, "Quiet Coast")
	fakePage23(t, a, f, 0, 0, m1, m2)
	t.Cleanup(a.close)
	return a, f, telegramTrackKey(123, 100), telegramTrackKey(123, 90)
}
func tgCompleteFixture(t *testing.T, a *app, f *syntheticTG, key string, id int64) tdEvent {
	t.Helper()
	req := f.last(t, "downloadFile")
	path := watchedFixture(t, filepath.Join(a.dir, "telegram", "cache"), filepath.Join("music", strings.ReplaceAll(key, ":", "-")+".wav"))
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return tdEvent{Type: "file", Extra: req["@extra"].(string), ID: id, Size: st.Size(), Local: tdSyncLocal{Path: path, Complete: true, Downloaded: st.Size()}}
}
func TestTelegramOfflineTransfer28(t *testing.T) {
	a, f, key, _ := tgTransferFixture(t)
	local := silentWAV19(t, "Local current")
	a.songs[local] = readTrack(local)
	a.paths = append(a.paths, local)
	if !a.playCollection([]string{local}, local) {
		t.Fatal(a.msg)
	}
	old := a.player
	a.downloadTelegramOffline(key)
	req := f.last(t, "downloadFile")
	if !a.tg.downloadOnly || a.tg.want != key || a.player != old || a.Last != local || req["file_id"] != float64(7) {
		t.Fatal("offline request interrupted playback", a.msg)
	}
	start := time.Now()
	var ev tdEvent
	raw := `{"@type":"updateFile","file":{"id":7,"expected_size":8000000,"local":{"downloaded_size":1000000}}}`
	if e := json.Unmarshal([]byte(raw), &ev); e != nil {
		t.Fatal(e)
	}
	if !a.updateTelegramTransfer(ev.File, start) || a.tg.transferProgress.total != 8000000 || a.tg.transferProgress.downloaded != 1000000 {
		t.Fatal("missing actual progress", a.tg.transferProgress)
	}
	ev.File.Local.Downloaded = 3000000
	a.updateTelegramTransfer(ev.File, start.Add(time.Second))
	if a.tg.transferProgress.rate < 1900000 || a.tg.transferProgress.rate > 2100000 {
		t.Fatal("incorrect measured transfer speed", a.tg.transferProgress)
	}
	ev.File.ID = 999
	if a.updateTelegramTransfer(ev.File, start.Add(2*time.Second)) {
		t.Fatal("unrelated progress accepted")
	}
	// Play/pause and starting another local track must not cancel the
	// explicit offline transfer.
	a.toggle()
	a.toggle()
	second := silentWAV19(t, "Second local")
	a.songs[second] = readTrack(second)
	a.paths = append(a.paths, second)
	if !a.playCollection([]string{local, second}, second) || a.tg.want != key || !a.tg.downloadOnly {
		t.Fatal("local play canceled offline transfer")
	}
	playing := a.player
	a.handleTelegramSync(tgCompleteFixture(t, a, f, key, 7))
	if a.tg.want != "" || a.player != playing || a.Last != second || a.telegramCachedPath(key) == "" || !strings.Contains(a.msg, "Available offline") {
		t.Fatal("offline completion autoplayed or did not cache", a.Last, a.msg)
	}
	a2, _ := fakeTG23(t, a.dir, 42)
	if a2.telegramCachedPath(key) == "" {
		t.Fatal("cache not reusable on same-account reconnect")
	}
}

func TestTelegramOfflinePromotionAndCancel28(t *testing.T) {
	a, f, key, other := tgTransferFixture(t)
	a.downloadTelegramOffline(key)
	req := f.last(t, "downloadFile")
	n := len(f.requests)
	if !a.playCollection([]string{key, other}, key) || a.tg.downloadOnly || a.pendingPlayback == nil || len(f.requests) != n {
		t.Fatal("same transfer not promoted", a.tg, a.msg)
	}
	a.handleTelegramSync(tgCompleteFixture(t, a, f, key, 7))
	if a.player == nil || a.Last != key || !slices.Equal(a.Queue, []string{key, other}) {
		t.Fatal("promoted transfer did not commit queue", a.Last, a.Queue)
	}
	a.downloadTelegramOffline(other)
	stale := tgCompleteFixture(t, a, f, other, 8)
	a.cancelTelegramTransfer()
	cancel := f.last(t, "cancelDownloadFile")
	if cancel["file_id"] != float64(8) || a.tg.want != "" {
		t.Fatal(cancel)
	}
	old := a.player
	a.handleTelegramSync(stale)
	if a.player != old || a.Last != key || a.telegramCachedPath(other) != "" {
		t.Fatal("stale completion affected player")
	}
	if req["@extra"] == stale.Extra {
		t.Fatal("tag reused")
	}
}

func TestTelegramOfflineSwitchPriority28(t *testing.T) {
	a, f, key, other := tgTransferFixture(t)
	a.downloadTelegramOffline(key)
	old := f.last(t, "downloadFile")
	n := len(f.requests)
	a.downloadTelegramOffline(other)
	if len(f.requests) != n || a.tg.want != key {
		t.Fatal("second offline request interrupted first")
	}
	if !a.playCollection([]string{other}, other) {
		t.Fatal(a.msg)
	}
	if len(f.requests) != n+2 || f.requests[n]["@type"] != "cancelDownloadFile" || f.requests[n+1]["file_id"] != float64(8) || a.tg.downloadOnly {
		t.Fatal("play did not prioritize selected transfer", f.requests)
	}
	a.handleTelegramSync(tdEvent{Type: "file", Extra: old["@extra"].(string), ID: 7, Local: tdSyncLocal{Complete: true, Path: "/untrusted"}})
	if a.tg.want != other || a.player != nil {
		t.Fatal("stale completion interrupted new transfer")
	}
}

func TestTelegramTransferNative28(t *testing.T) {
	assets.RegisterFonts()
	a, f, key, _ := tgTransferFixture(t)
	a.nav("Library")
	a.inspectTrack(key)
	tt := ui.NewTester(a.view, 1520, 960)
	if _, ok := tt.Find("Download for offline"); !ok {
		t.Fatal("offline action missing", tt.Texts())
	}
	if e := tt.Click("Download for offline"); e != nil {
		t.Fatal(e)
	}
	f.last(t, "downloadFile")
	now := time.Now()
	a.updateTelegramTransfer(tdSyncFile{ID: 7, Size: 18000000, Local: tdSyncLocal{Downloaded: 4000000}}, now.Add(-time.Second))
	a.updateTelegramTransfer(tdSyncFile{ID: 7, Size: 18000000, Local: tdSyncLocal{Downloaded: 7500000}}, now)
	tt.Frame()
	if _, ok := tt.Find("Cancel download"); !ok || !strings.Contains(strings.Join(tt.Texts(), " "), "7.5 MB / 18.0 MB") {
		t.Fatal("progress not visible", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE28"); d != "" {
		snapshot(t, tt, filepath.Join(d, "28-Telegram-Offline-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "28-Telegram-Offline-Dark.png"))
	}
	if e := tt.Click("Cancel download"); e != nil {
		t.Fatal(e)
	}
	if a.tg.want != "" {
		t.Fatal("cancel failed")
	}
}
