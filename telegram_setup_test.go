package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const fakeSetupHash = "00000000000000000000000000000000"

func TestTelegramSetupLocal46(t *testing.T) {
	dir := t.TempDir()
	if _, e := readTelegramSetup(dir); !errors.Is(e, errTelegramSetupMissing) {
		t.Fatal(e)
	}
	v, e := createTelegramSetup(dir, "12345", fakeSetupHash, "")
	if e != nil || v.APIID != 12345 || !validTelegramKey(v.Key) {
		t.Fatal("setup failed", e)
	}
	w, e := readTelegramSetup(dir)
	if e != nil || w != v {
		t.Fatal("reopen failed", e)
	}
	w, e = createTelegramSetup(dir, "12345", fakeSetupHash, "")
	if e != nil || w != v {
		t.Fatal("setup regenerated key", e)
	}
	if _, e = createTelegramSetup(dir, "987", fakeSetupHash, ""); e == nil {
		t.Fatal("changed identity")
	}
	path, _ := telegramSetupPath(dir)
	st, e := os.Stat(path)
	if e != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("credentials not private", e)
	}
	if runtime.GOOS != "windows" {
		if e = os.Chmod(path, 0644); e != nil {
			t.Fatal(e)
		}
		if _, e = readTelegramSetup(dir); e == nil {
			t.Fatal("read public setup file")
		}
	}
}

func TestTelegramSetupPriorDatabase46(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "telegram")
	if e := os.Mkdir(db, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(db, "existing"), []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := createTelegramSetup(dir, "12345", fakeSetupHash, ""); e == nil {
		t.Fatal("regenerated key for existing database")
	}
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	v, e := createTelegramSetup(dir, "12345", fakeSetupHash, key)
	if e != nil || v.Key != key {
		t.Fatal("migration failed", e)
	}
	if _, e = createTelegramSetup(dir, "12345", fakeSetupHash, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))); e == nil {
		t.Fatal("replaced existing key")
	}
}

func TestTelegramSetupSymlink46(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require elevation")
	}
	dir, other := t.TempDir(), t.TempDir()
	if e := os.Symlink(other, filepath.Join(dir, "telegram-setup")); e != nil {
		t.Fatal(e)
	}
	if _, e := createTelegramSetup(dir, "12345", fakeSetupHash, ""); e == nil {
		t.Fatal("followed setup symlink")
	}
	if entries, e := os.ReadDir(other); e != nil || len(entries) != 0 {
		t.Fatal("wrote outside setup root", e)
	}
}

func TestTelegramSetupNative46(t *testing.T) {
	if !telegramSupported() {
		t.Skip("no Telegram native backend")
	}
	for _, k := range []string{"NADA_API_ID", "NADA_API_HASH", "NADA_DB_KEY"} {
		t.Setenv(k, "")
	}
	fonts()
	a := newApp(t.TempDir())
	a.nav("Telegram")
	tt := ui.NewTester(a.view, 1280, 800)
	click19(t, tt, "Connect Telegram")
	for _, label := range []string{"Telegram API ID", "Telegram API hash", "Save and connect", "Get API credentials"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %s: %v", label, tt.Texts())
		}
	}
	if _, ok := tt.Find("Existing Telegram database key"); ok {
		t.Fatal("fresh setup asked for database key")
	}
	if _, e := readTelegramSetup(a.dir); !errors.Is(e, errTelegramSetupMissing) {
		t.Fatal("wrote before confirmation")
	}
	click19(t, tt, "Cancel")
	if a.tg.setupOpen {
		t.Fatal("setup did not close")
	}
	tt.Advance(time.Second)
}

func TestTelegramChannelLinks46(t *testing.T) {
	for input, want := range map[string]string{
		"https://t.me/example_fixture": "@example_fixture", "t.me/example_fixture": "@example_fixture",
		"https://telegram.me/example_fixture/": "@example_fixture", "https://t.me/s/example_fixture": "@example_fixture",
		"@example_fixture": "@example_fixture", "-100123": "-100123",
		"https://t.me/c/1234567890/42": "-1001234567890", "t.me/c/123/4/5": "-1000000000123",
		"https://t.me/+synthetic_fixture": "https://t.me/+synthetic_fixture", "https://t.me/joinchat/synthetic_fixture": "https://t.me/+synthetic_fixture",
	} {
		got, e := telegramSourceInput(input)
		if e != nil || got != want {
			t.Fatalf("%s: %q %v", input, got, e)
		}
	}
	for _, bad := range []string{"https://t.me.evil.test/foo", "https://user@t.me/foo", "https://t.me:443/foo", "https://t.me/+bad!token", "https://t.me/+joinchat/foo", "https://t.me/joinchat/abc/foo", "https://t.me/c/123/-456", "https://t.me/c/0/1", "https://t.me/c/9999999999999/1", "https://t.me/foo/123", "https://t.me/foo?start=abc", "https://t.me/%2Bfoo", "http://t.me/foo"} {
		if _, e := telegramSourceInput(bad); e == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestTDLibAuto46(t *testing.T) {
	if os.Getenv("NADA_TEST_TDLIB_AUTO") != "1" {
		t.Skip("requires system TDLib")
	}
	t.Setenv("NADA_TDJSON", "")
	c, e := openTD()
	if e != nil {
		t.Fatal(e)
	}
	defer c.destroy(c.id)
	c.request("getAuthorizationState", "test", nil)
	for i := 0; i < 10; i++ {
		if strings.Contains(c.receive(c.id, .25), "authorizationStateWaitTdlibParameters") {
			return
		}
	}
	t.Fatal("TDLib did not initialize without explicit path")
}

func TestTelegramSetupEnvConflict46(t *testing.T) {
	for _, k := range []string{"NADA_API_ID", "NADA_API_HASH", "NADA_DB_KEY"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	v, e := createTelegramSetup(dir, "12345", fakeSetupHash, "")
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("NADA_DB_KEY", v.Key)
	if loaded, e := telegramConnectionSetup(dir); e != nil || loaded != v {
		t.Fatal("matching environment failed", e)
	}
	t.Setenv("NADA_DB_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if _, e = telegramConnectionSetup(dir); e == nil {
		t.Fatal("accepted conflicting key")
	}
	t.Setenv("NADA_DB_KEY", "")
	if loaded, e := telegramConnectionSetup(dir); e != nil || loaded != v {
		t.Fatal("saved setup changed", e)
	}
}
