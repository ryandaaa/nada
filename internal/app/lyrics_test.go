package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLyrics22Parse(t *testing.T) {
	doc := parseLyrics([]byte("\ufeff[ti:Fixture]\r\n[00:02.50][00:08.25]Second line\r\n[00:01.25]First line\r\n[offset:-250]\r\n[bad]ignored"), true)
	if !doc.Timed || len(doc.Lines) != 3 || doc.Lines[0].at != time.Second || doc.Lines[1].at != 2250*time.Millisecond || doc.Lines[2].at != 8*time.Second {
		t.Fatal(doc)
	}
	text := parseLyrics([]byte("First test line\n\nSecond test line"), false)
	if text.Timed || len(text.Lines) != 2 {
		t.Fatal(text)
	}
}
func TestLyrics22Import(t *testing.T) {
	a := fixture(1)
	a.dir = t.TempDir()
	p := filepath.Join(t.TempDir(), "fixture.lrc")
	data := []byte("[00:01.00]Synthetic marker A\n[00:03.00]Synthetic marker B")
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.importLyrics("one", p); err != nil {
		t.Fatal(err)
	}
	if !a.lyricsTimed || len(a.lyrics) != 2 || !validLyricName(a.LyricImports["one"]) {
		t.Fatal(a.lyrics, a.LyricImports)
	}
	a.adjustLyricDelay(250, false)
	if a.activeLyric(1100*time.Millisecond) != -1 || a.activeLyric(1300*time.Millisecond) != 0 || a.lyricPosition(1) != 3250*time.Millisecond {
		t.Fatal("delay", a.lyricDelay())
	}
	a.seekTo(a.lyricPosition(1))
	if a.Position != 3250*time.Millisecond {
		t.Fatal(a.Position)
	}
	f := newApp(a.dir)
	f.songs = a.songs
	f.loadLyrics("one", "one")
	if !f.lyricsTimed || f.lyricDelay() != 250*time.Millisecond {
		t.Fatal("reopen", f.lyrics, f.LyricOffsets)
	}
	a.adjustLyricDelay(0, true)
	a.removeLyricsOverride()
	if len(a.lyrics) != 0 || a.LyricImports["one"] != "" {
		t.Fatal("reset", a.lyrics)
	}
	if b, e := os.ReadFile(p); e != nil || string(b) != string(data) {
		t.Fatal("source mutated")
	}
}
func TestLyrics22Native(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.dir = t.TempDir()
	a.Last = "one"
	file := filepath.Join(t.TempDir(), "fixture.lrc")
	if err := os.WriteFile(file, []byte("[00:01.00]Marker one\n[00:03.50]Marker two\n[00:05.00]Marker three\n[00:09.00]Marker four"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.importLyrics("one", file); err != nil {
		t.Fatal(err)
	}
	a.show("Lyrics")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "Delay lyrics 0.25 seconds")
	if a.lyricDelay() != 250*time.Millisecond {
		t.Fatal(a.lyricDelay())
	}
	click19(t, tt, "Seek lyric 2")
	if a.Position != 3750*time.Millisecond {
		t.Fatal(a.Position)
	}
	click19(t, tt, "Follow")
	if !a.lyricManual {
		t.Fatal("follow")
	}
	if dir := os.Getenv("NADA_MILESTONE22"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "22-Lyrics-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "22-Lyrics-Dark.png"))
	}
	click19(t, tt, "Lyrics options")
	click19(t, tt, "Use sidecar")
	if len(a.lyrics) != 0 {
		t.Fatal(a.lyrics)
	}
}

func TestLyricsCompactControls43(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.dir = t.TempDir()
	p := filepath.Join(t.TempDir(), "fixture.lrc")
	if e := os.WriteFile(p, []byte("[00:01.00]Fictional marker one\n[00:03.50]Fictional marker two\n[00:06.00]Fictional marker three"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := a.importLyrics(a.Last, p); e != nil {
		t.Fatal(e)
	}
	a.Dark = true
	a.show("Lyrics")
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Advance(time.Second)
	if formatLyricDelay(a.lyricDelay()) != "0.00s" {
		t.Fatal("zero delay formatting", tt.Texts())
	}
	if _, ok := tt.Find("Find lyrics"); ok {
		t.Fatal("unnecessary loaded-lyrics button")
	}
	if _, ok := tt.Find("Import lyrics"); ok {
		t.Fatal("unnecessary loaded-lyrics button")
	}
	if dir := os.Getenv("NADA_COMPACT_LYRICS_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Lyrics-Compact.png"))
	}
	click19(t, tt, "Lyrics options")
	for _, label := range []string{"Find lyrics", "Import lyrics", "Use sidecar"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing menu item", label, tt.Texts())
		}
	}
	if dir := os.Getenv("NADA_COMPACT_LYRICS_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Lyrics-Menu.png"))
	}
	click19(t, tt, "Find lyrics")
	if !a.lrclibOpen || a.lyricsMenuOpen {
		t.Fatal("open search/dropdown state")
	}
	a.cancelLRCLIB()
	tt.Frame()
	click19(t, tt, "Delay lyrics 0.25 seconds")
	if formatLyricDelay(a.lyricDelay()) != "+0.25s" {
		t.Fatal("positive delay must remain explicit")
	}
	click19(t, tt, "Reset lyric delay")
	if formatLyricDelay(a.lyricDelay()) != "0.00s" {
		t.Fatal("reset delay")
	}
}
