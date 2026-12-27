package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFullscreenLyricsNative42(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.songs[a.Last] = track{Title: "Quiet Horizon", Artist: "Fictional Ensemble", Length: time.Minute}
	a.lyrics = parseLyrics([]byte("[00:01.00]Morning test marker\n[00:04.00]A second fictional marker\n[00:09.00]A third sample line\n[00:14.00]Fourth sample marker"), true).Lines
	a.lyricsTimed = true
	a.Position = 4500 * time.Millisecond
	a.artwork = a.sleeve(a.songs[a.Last], false)
	a.full(true)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if _, ok := tt.Find("Fullscreen lyric list"); !ok {
		t.Fatal("lyric list absent", tt.Texts())
	}
	if _, ok := tt.Find("Fullscreen seek lyric 2"); !ok {
		t.Fatal("active line not visible", tt.Texts())
	}
	if a.stageLyricIndex != 1 {
		t.Fatal(a.stageLyricIndex)
	}
	if dir := os.Getenv("NADA_FULLSCREEN_LYRICS_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Fullscreen-Lyrics-Dark.png"))
	}
	click19(t, tt, "Fullscreen seek lyric 3")
	if a.Position != 9*time.Second {
		t.Fatal(a.Position)
	}
	click19(t, tt, "Hide fullscreen lyrics")
	if !a.immersive || a.stageLyricsVisible() {
		t.Fatal("toggle left fullscreen or did not hide")
	}
	if _, ok := tt.Find("Fullscreen lyric list"); ok {
		t.Fatal("hidden overlay remained")
	}
	click19(t, tt, "Show fullscreen lyrics")
	if !a.stageLyricsVisible() || !a.immersive {
		t.Fatal("toggle")
	}
	tt.SetSize(780, 610)
	tt.Advance(time.Second)
	if r, ok := tt.Find("Fullscreen lyric list"); !ok || r.W <= 0 || r.H <= 0 || r.Y+r.H > 610-100 {
		t.Fatal("narrow lyric bounds", r, ok)
	}
	if dir := os.Getenv("NADA_FULLSCREEN_LYRICS_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Fullscreen-Lyrics-Narrow.png"))
	}
}

func TestFullscreenLyricsPlainAndMissing42(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.lyrics = parseLyrics([]byte("First example\nSecond example\nThird example"), false).Lines
	a.full(true)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Advance(time.Second)
	if _, ok := tt.Find("Fullscreen lyric list"); !ok {
		t.Fatal("plain list absent", tt.Texts())
	}
	if _, ok := tt.Find("Fullscreen seek lyric 1"); ok {
		t.Fatal("plain text offers fake seek")
	}
	a.lyrics = nil
	tt.Frame()
	click19(t, tt, "Find lyrics")
	if a.immersive || a.panel != "Lyrics" {
		t.Fatal("missing-lyrics action did not open panel", a.panel, a.immersive)
	}
}

func TestFullscreenLyricsFollowsLongTrack42(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	for i := 0; i < 100; i++ {
		a.lyrics = append(a.lyrics, line{at: time.Duration(i) * time.Second, words: "Synthetic test line"})
	}
	a.songs[a.Last] = track{Title: "Test recording", Artist: "Fictional ensemble", Length: 100 * time.Second}
	a.lyricsTimed = true
	a.Position = 44 * time.Second
	a.full(true)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Advance(time.Second)
	if a.stageLyricIndex != 44 {
		t.Fatal("active lyric", a.stageLyricIndex)
	}
	if _, ok := tt.Find("Fullscreen seek lyric 45"); !ok {
		t.Fatal("active line not scrolled into view")
	}
	a.Position = 80 * time.Second
	tt.Frame()
	tt.Advance(time.Second)
	if _, ok := tt.Find("Fullscreen seek lyric 81"); !ok {
		t.Fatal("seek did not follow to active line")
	}
	// New track resets the overlay's list state, while the normal lyrics
	// panel's manual follow choice remains independent.
	a.lyricManual = true
	a.Last = "two"
	a.lyrics = []line{{at: 0, words: "Another fictional test line"}}
	a.Position = 0
	tt.Frame()
	if a.stageLyricKey != "two" || a.stageLyricIndex != 0 || !a.lyricManual {
		t.Fatal("track reset/follow isolation")
	}
}
