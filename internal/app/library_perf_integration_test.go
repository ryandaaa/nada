package app

import (
	"bytes"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSearchLibraryIntegration27(t *testing.T) {
	a := newApp("")
	a.paths = []string{"a.flac", "b.mp3", "tg:4:2", "c.wav"}
	a.songs["a.flac"] = track{Title: "Quiet Horizon", Artist: "Fictional Ensemble", Album: "Low Tide", Genre: "Ambient", Year: 2025, Length: 221 * time.Second, Quality: quality("FLAC", 900, 44100)}
	a.songs["b.mp3"] = track{Title: "Quiet Passage", Artist: "Fictional Ensemble", Album: "Low Tide", Genre: "Pop", Year: 2024, Quality: quality("MP3", 320, 44100)}
	a.songs["tg:4:2"] = track{Title: "Quiet Horizon", Artist: "Other Artist", Album: "Telegram", Year: 2025}
	a.songs["c.wav"] = track{Title: "Sea", Artist: "Other Artist", Album: "Waves", Genre: "Ambient", Year: 2025}
	a.Likes["a.flac"] = true
	a.page = "Library"
	a.query = `quiet artist:"fictional ensemble" format:flac liked:yes`
	if got := a.visible(); !slices.Equal(got, []string{"a.flac"}) {
		t.Fatal(got)
	}
	a.query = "year:2025 source:telegram"
	if got := a.visible(); !slices.Equal(got, []string{"tg:4:2"}) {
		t.Fatal(got)
	}
	a.Lists = []playlist{{Name: "Demo", Songs: []string{"a.flac", "b.mp3"}}}
	a.nav("list:Demo")
	a.adding = true
	a.query = "quiet"
	if got := a.visible(); !slices.Equal(got, []string{"tg:4:2"}) {
		t.Fatal("playlist exclusions", got)
	}
	a.adding = false
	if got := a.visible(); !slices.Equal(got, []string{"a.flac", "b.mp3"}) {
		t.Fatal("stale add filter", got)
	}
	a.nav("Albums")
	if got := a.collectionGroups("Albums", "genre:ambient liked:yes"); len(got) != 1 || got[0].name != "Low Tide" {
		t.Fatal(got)
	}
	a.like("a.flac")
	if got := a.collectionGroups("Albums", "genre:ambient liked:yes"); len(got) != 0 {
		t.Fatal("stale liked collection filter", got)
	}
	a.commandQuery = "year:2025 source:telegram"
	if got := a.commandResults(); len(got) != 1 || got[0].label != "Quiet Horizon" {
		t.Fatal(got)
	}
}

func TestSearchNative27(t *testing.T) {
	assets.RegisterFonts()
	a := newApp("")
	a.Dark = true
	a.page = "Search"
	for i, entry := range []track{{Title: "Quiet Horizon", Artist: "Fictional Ensemble", Album: "Low Tide", Year: 2025, Length: 221 * time.Second, Quality: quality("FLAC", 900, 44100)}, {Title: "Passage", Artist: "Fictional Ensemble", Album: "Low Tide", Year: 2025, Length: 196 * time.Second, Quality: quality("MP3", 320, 44100)}, {Title: "Quiet Coast", Artist: "Field Notes", Album: "Sketches", Year: 2024, Quality: quality("FLAC", 900, 44100)}} {
		k := string(rune('a' + i))
		a.paths = append(a.paths, k)
		a.songs[k] = entry
	}
	a.query = `artist:"fictional ensemble" format:flac`
	tt := ui.NewTester(a.view, 1520, 960)
	content := strings.Join(tt.Texts(), " ")
	if !strings.Contains(content, "Quiet Horizon") || strings.Contains(content, "Quiet Coast") || strings.Contains(content, "Passage") {
		t.Fatal(content)
	}
	if d := os.Getenv("NADA_MILESTONE27"); d != "" {
		snapshot(t, tt, filepath.Join(d, "27-Search-Dark.png"))
		a.Dark = false
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "27-Search-Light.png"))
	}
	a.query = "liked:maybe"
	tt.Frame()
	if len(a.visible()) != 0 || !strings.Contains(strings.Join(tt.Texts(), " "), "Liked must be yes or no") {
		t.Fatal("invalid search silent", tt.Texts())
	}
}

func TestQueueViewCache27(t *testing.T) {
	a := newApp("")
	a.Queue = []string{"a", "b", "c", "d"}
	a.Last = "a"
	for _, k := range a.Queue {
		a.songs[k] = track{Title: k}
	}
	first := a.cachedUpcomingKeys()
	second := a.cachedUpcomingKeys()
	if len(first) != 3 || &first[0] != &second[0] {
		t.Fatal("warm queue rebuilt")
	}
	if !a.reorderUpcoming("d", "b") || !slices.Equal(a.cachedUpcomingKeys(), []string{"d", "b", "c"}) {
		t.Fatal("same length reorder stale", a.cachedUpcomingKeys())
	}
	a.Last = "d"
	if !slices.Equal(a.cachedUpcomingKeys(), []string{"b", "c"}) {
		t.Fatal("track advance stale")
	}
	tok, ok := a.removeQueueReference("b")
	if !ok || !slices.Equal(a.cachedUpcomingKeys(), []string{"c"}) {
		t.Fatal("remove stale")
	}
	if !a.undoClearPlaybackQueue(tok) || !slices.Equal(a.cachedUpcomingKeys(), []string{"b", "c"}) {
		t.Fatal("undo stale")
	}
	delete(a.songs, "b")
	a.invalidateCollections()
	if !slices.Equal(a.cachedUpcomingKeys(), []string{"c"}) {
		t.Fatal("library invalidation stale")
	}
}

func TestTransportAppCheckpoint27(t *testing.T) {
	a := newApp(t.TempDir())
	defer a.close()
	first := silentWAV19(t, "Position")
	a.paths = []string{first}
	a.songs[first] = readTrack(first)
	if !a.playCollection(a.paths, first) {
		t.Fatal(a.msg)
	}
	a.toggle()
	primary := filepath.Join(a.dir, statePrimary)
	before, err := os.ReadFile(primary)
	if err != nil {
		t.Fatal(err)
	}
	a.seekTo(500 * time.Millisecond)
	a.changeVolume(.31)
	after, err := os.ReadFile(primary)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("transport rewrote entire primary state")
	}
	reopened := newApp(a.dir)
	if reopened.Last != first || reopened.Position != 500*time.Millisecond || reopened.Volume != .31 {
		t.Fatal("wrong checkpoint restore", reopened.Position, reopened.Volume, reopened.Last)
	}
}
