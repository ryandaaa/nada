package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTelegramAutoRefresh29(t *testing.T) {
	a, f, key, _ := tgTransferFixture(t)
	a.telegramAddSource("321")
	r := f.last(t, "getChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: r["@extra"].(string), ID: 321, Title: "Second source"})
	fakePage23(t, a, f, 0, 0, tgMessage23(t, 321, 100, 9, "Test second source"))
	now := time.Now()
	count := len(f.requests)
	if a.telegramAutoTick(now.Add(time.Hour)) || len(f.requests) != count {
		t.Fatal("default not off")
	}
	a.setTelegramAuto(15, now)
	if a.tg.catalog.AutoRefreshMinutes != 15 || a.tg.autoNext != now.Add(15*time.Minute) {
		t.Fatal("not scheduled")
	}
	if a.telegramAutoTick(now.Add(14*time.Minute)) || len(f.requests) != count {
		t.Fatal("checked early")
	}
	a.downloadTelegramOffline(key)
	if a.telegramAutoTick(now.Add(16 * time.Minute)) {
		t.Fatal("auto interrupted offline transfer")
	}
	a.cancelTelegramTransfer()
	if !a.telegramAutoTick(now.Add(16*time.Minute)) || !a.tg.autoRunning {
		t.Fatal("didn't refresh saved source")
	}
	req := f.last(t, "searchChatMessages")
	if req["chat_id"] != float64(123) {
		t.Fatal("searched unexpected chat", req)
	}
	a.downloadTelegramOffline(key)
	page := tdEvent{Type: "foundChatMessages", Extra: req["@extra"].(string), Messages: []tdSyncMessage{tgMessage23(t, 123, 110, 10, "New")}}
	before := len(f.requests)
	a.handleTelegramSync(page)
	if a.tg.syncJob != nil || len(a.tg.syncQueue) != 1 || len(f.requests) != before {
		t.Fatal("auto did not pause between sources", a.tg.syncJob, a.tg.syncQueue)
	}
	a.cancelTelegramTransfer()
	if !a.telegramAutoTick(now.Add(17 * time.Minute)) {
		t.Fatal("auto did not resume")
	}
	req = f.last(t, "searchChatMessages")
	if req["chat_id"] != float64(321) {
		t.Fatal("bad second source", req)
	}
	a.handleTelegramSync(tdEvent{Type: "foundChatMessages", Extra: req["@extra"].(string)})
	if a.tg.autoRunning || a.tg.syncJob != nil || len(a.tg.syncQueue) != 0 {
		t.Fatal("auto cycle never finished")
	}
	// The preference is encrypted, account-bound and default-off elsewhere.
	b, g := fakeTG23(t, a.dir, 42)
	if b.tg.catalog.AutoRefreshMinutes != 15 || len(g.requests) != 1 {
		t.Fatal("preference not restored or auto ran on connect")
	}
	c, _ := fakeTG23(t, a.dir, 43)
	if c.tg.catalog.AutoRefreshMinutes != 0 {
		t.Fatal("account preference leaked")
	}
}
func TestTelegramAutoCancel29(t *testing.T) {
	a, f, _, _ := tgTransferFixture(t)
	now := time.Now()
	a.setTelegramAuto(15, now)
	a.telegramAutoTick(now.Add(time.Hour))
	req := f.last(t, "searchChatMessages")
	n := len(f.requests)
	a.setTelegramAuto(0, now)
	if a.tg.autoRunning || a.tg.syncJob != nil || a.tg.catalog.AutoRefreshMinutes != 0 {
		t.Fatal("off didn't cancel automatic batch")
	}
	a.handleTelegramSync(tdEvent{Type: "foundChatMessages", Extra: req["@extra"].(string), Messages: []tdSyncMessage{tgMessage23(t, 123, 111, 99, "Stale")}})
	if len(f.requests) != n || a.tg.catalog.Records[telegramTrackKey(123, 111)].MessageID != 0 {
		t.Fatal("stale auto response applied")
	}
	b, _ := fakeTG23(t, a.dir, 42)
	if b.tg.catalog.AutoRefreshMinutes != 0 {
		t.Fatal("off not persisted")
	}
	b.setTelegramAuto(42, now)
	if b.tg.catalog.AutoRefreshMinutes != 0 {
		t.Fatal("invalid interval accepted")
	}
}
func TestTelegramAutoNative29(t *testing.T) {
	assets.RegisterFonts()
	a, _, _, _ := tgTransferFixture(t)
	a.nav("Telegram")
	tt := ui.NewTester(a.view, 1520, 960)
	if e := tt.Click("30 min"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	if a.tg.catalog.AutoRefreshMinutes != 30 {
		t.Fatal("setting action didn't save")
	}
	if d := os.Getenv("NADA_MILESTONE29"); d != "" {
		snapshot(t, tt, filepath.Join(d, "29-Telegram-Auto-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "29-Telegram-Auto-Dark.png"))
	}
}
