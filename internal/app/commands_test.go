package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCommandPalette21(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(2)
	a.nav("Library")
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Frame()
	if !a.commandOpen {
		t.Fatal("Ctrl+K failed", tt.Texts())
	}
	tt.Type("two")
	tt.Frame()
	if _, ok := tt.Find("Command two"); !ok {
		t.Fatal("track result absent", tt.Texts(), a.commandQuery)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.commandOpen || a.panel != "Track details" || a.detailKey != "two" || a.Last != "one" {
		t.Fatal("inspection", a.commandOpen, a.panel, a.detailKey, a.Last)
	}
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Frame()
	tt.Type("settings")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.commandOpen || a.page != "Settings" {
		t.Fatal("command dispatch", a.page)
	}
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Frame()
	tt.Type("track")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.commandIndex != 1 {
		t.Fatal("keyboard highlight", a.commandIndex)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.commandOpen {
		t.Fatal("escape")
	}
	a.nav("Library")
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Frame()
	if a.page != "Search" {
		t.Fatal(a.page)
	}
	tt.Type("two songs")
	tt.Frame()
	if a.query != "two songs" {
		t.Fatal("space interferes with search", a.query)
	}
	a.Position = 20 * time.Second
	a.Last = "one"
	tt.Key(ui.Alt, ui.KeyRight)
	tt.Frame()
	if a.Position != 30*time.Second {
		t.Fatal("seek", a.Position)
	}
	v := a.Volume
	tt.Key(ui.Ctrl, ui.KeyM)
	tt.Frame()
	if a.Volume != 0 {
		t.Fatal("mute", a.Volume)
	}
	tt.Key(ui.Ctrl, ui.KeyM)
	tt.Frame()
	if a.Volume != v {
		t.Fatal("unmute", a.Volume)
	}
}
func TestListeningHistory21(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.dir = t.TempDir()
	now := time.Now()
	a.appendHistory("one", now.Add(-time.Hour))
	a.appendHistory("two", now)
	a.recordStart("one", now)
	a.recordStart("two", now)
	a.nav("History")
	tt := ui.NewTester(a.view, 1440, 900)
	if _, ok := tt.Find("History two"); !ok {
		t.Fatal(tt.Texts())
	}
	click19(t, tt, "History two")
	tt.Advance(time.Second)
	if a.detailKey != "two" || a.Last != "one" {
		t.Fatal("history inspect")
	}
	click19(t, tt, "Clear history")
	click19(t, tt, "Cancel")
	if len(a.History) != 2 {
		t.Fatal("cancel cleared")
	}
	click19(t, tt, "Clear history")
	click19(t, tt, "Clear")
	if len(a.History) != 0 || a.Stats["one"].Plays != 0 || a.Stats["one"].FirstSeen.IsZero() {
		t.Fatal(a.History, a.Stats)
	}
	a.appendHistory("one", now)
	a.save()
	fresh := newApp(a.dir)
	if len(fresh.History) != 1 {
		t.Fatal("not persisted")
	}
}
func TestCommandHistoryScreens(t *testing.T) {
	dir := os.Getenv("NADA_MILESTONE21")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	a := playlistFixture(t)
	a.nav("Library")
	for i, k := range a.paths[:12] {
		a.appendHistory(k, time.Now().Add(-time.Duration(i)*time.Hour))
	}
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		a.nav("Library")
		tt := ui.NewTester(a.view, 1520, 960)
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Frame()
		tt.Type("song 06")
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "21-Commands-"+mode+".png"))
		tt.Key(0, ui.KeyEscape)
		a.nav("History")
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "21-History-"+mode+".png"))
	}
}
func TestPlaylistPortabilityScreens(t *testing.T) {
	dir := os.Getenv("NADA_MILESTONE21")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	first, second := silentWAV19(t, "First"), silentWAV19(t, "Second")
	a.paths = []string{first, second}
	for _, k := range a.paths {
		a.songs[k] = readTrack(k)
	}
	f := filepath.Join(t.TempDir(), "Imported evening.m3u8")
	if err := os.WriteFile(f, []byte("#EXTM3U\n"+first+"\n"+second+"\nhttps://example.invalid/music.mp3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if report, err := a.importM3UFile(f); err != nil || report.accepted != 2 {
		t.Fatal(report, err)
	}
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		tt := ui.NewTester(a.view, 1520, 960)
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		snapshot(t, tt, filepath.Join(dir, "21-Imported-"+mode+".png"))
		click19(t, tt, "Playlist options")
		if _, ok := tt.Find("Export M3U8"); !ok {
			t.Fatal("export menu missing")
		}
		snapshot(t, tt, filepath.Join(dir, "21-Export-"+mode+".png"))
		tt.Key(0, ui.KeyEscape)
	}
}
