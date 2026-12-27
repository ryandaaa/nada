package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func smartPlaylistFixture(t *testing.T) *app {
	t.Helper()
	a := newApp(t.TempDir())
	a.paths = []string{"a.flac", "b.mp3", "c.flac", "tg:42:1"}
	for i, track := range []track{
		{Title: "Quiet Horizon", Artist: "Fictional Ensemble", Album: "Low Tide", Genre: "Ambient", Year: 2025, Length: 221 * time.Second, Quality: quality("FLAC", 850, 44100)},
		{Title: "Passage", Artist: "Fictional Ensemble", Album: "Low Tide", Genre: "Pop", Year: 2025, Length: 196 * time.Second, Quality: quality("MP3", 320, 44100)},
		{Title: "Quiet Coast", Artist: "Field Notes", Album: "Sketches", Genre: "Ambient", Year: 2024, Length: 250 * time.Second, Quality: quality("FLAC", 900, 44100)},
		{Title: "Saved audio", Artist: "Field Notes", Album: "Telegram", Genre: "Ambient", Length: 110 * time.Second},
	} {
		a.songs[a.paths[i]] = track
	}
	a.Likes["a.flac"] = true
	a.Lists = []playlist{{Name: "Static", Songs: []string{"a.flac"}}}
	return a
}
func TestSmartPlaylistRules30(t *testing.T) {
	a := smartPlaylistFixture(t)
	if a.createSmartPlaylist("Invalid", "year:no") || len(a.Lists) != 1 {
		t.Fatal("invalid smart rule accepted")
	}
	if !a.createSmartPlaylist("Ambient favorites", "genre:ambient liked:yes") {
		t.Fatal(a.msg)
	}
	p := a.current()
	if p == nil || p.SmartQuery == "" || len(p.Songs) != 0 || !slices.Equal(a.visible(), []string{"a.flac"}) {
		t.Fatal("rule not applied", p, a.visible())
	}
	a.like("c.flac")
	if !slices.Equal(a.visible(), []string{"a.flac", "c.flac"}) {
		t.Fatal("liked change didn't update", a.visible())
	}
	a.query = "artist:\"field notes\""
	if !slices.Equal(a.visible(), []string{"c.flac"}) {
		t.Fatal("refinement did not intersect", a.visible())
	}
	a.query = ""
	a.removeReference(p.Name, "a.flac", false)
	if len(p.Songs) != 0 || len(a.visible()) != 2 {
		t.Fatal("dynamic list mutated as static")
	}
	if !a.updateSmartRule(p, "source:telegram") {
		t.Fatal(a.msg)
	}
	if !slices.Equal(a.visible(), []string{"tg:42:1"}) || len(p.Songs) != 0 {
		t.Fatal("updated rule not reflected", a.visible())
	}
	a.invalidateCollections()
	delete(a.songs, "tg:42:1")
	if len(a.visible()) != 0 {
		t.Fatal("removed source still matches")
	}
	reopened := newApp(a.dir)
	if len(reopened.Lists) != 2 || reopened.Lists[1].SmartQuery != "source:telegram" || len(reopened.Lists[1].Songs) != 0 {
		t.Fatal("rule persistence failed", reopened.Lists)
	}
}
func TestSmartPlaylistNative30(t *testing.T) {
	assets.RegisterFonts()
	a := smartPlaylistFixture(t)
	a.nav("Search")
	a.query = `genre:ambient format:flac`
	tt := ui.NewTester(a.view, 1520, 960)
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatal(e, tt.Texts())
		}
	}
	click("Save search")
	if a.page != "New smart playlist" || a.smartDraftRule != `genre:ambient format:flac` {
		t.Fatal("search not captured", a.page, a.smartDraftRule)
	}
	click("Smart playlist name")
	tt.Type("Late Night")
	click("Create smart playlist")
	p := a.current()
	if p == nil || p.Name != "Late Night" || len(a.visible()) != 2 || len(p.Songs) != 0 {
		t.Fatal("smart create failed", p, a.visible(), tt.Texts())
	}
	if _, ok := tt.Find("Add songs"); ok {
		t.Fatal("smart exposes manual add")
	}
	if _, ok := tt.Find("Remove"); ok {
		t.Fatal("smart exposes manual remove")
	}
	if d := os.Getenv("NADA_MILESTONE30"); d != "" {
		snapshot(t, tt, filepath.Join(d, "30-Smart-Playlist-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "30-Smart-Playlist-Dark.png"))
	}
	click("Edit rule")
	click("Edit smart playlist rule")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("format:mp3")
	click("Save rule")
	if a.current().SmartQuery != "format:mp3" || !slices.Equal(a.visible(), []string{"b.mp3"}) {
		t.Fatal("rule edit failed", a.current(), a.visible(), tt.Texts())
	}
	// Add-to-playlist dialog offers only manual lists.
	a.inspectTrack("b.mp3")
	tt.Frame()
	tt.Advance(time.Second)
	click("Add to playlist")
	if len(a.pending) != 1 || a.pending[0].Name != "Static" {
		t.Fatal("dynamic list offered for manual additions", a.pending)
	}
}
func TestSmartPlaylistM3UAndQueue30(t *testing.T) {
	a := newApp(t.TempDir())
	root := t.TempDir()
	a.Root = root
	k1 := watchedFixture(t, root, "one.wav")
	k2 := watchedFixture(t, root, "two.wav")
	a.paths = []string{k1, k2}
	a.songs[k1] = readTrack(k1)
	a.songs[k2] = readTrack(k2)
	a.Likes[k1] = true
	if !a.createSmartPlaylist("Favorites", "liked:yes") {
		t.Fatal(a.msg)
	}
	p := a.current()
	path := filepath.Join(t.TempDir(), "favorites.m3u8")
	_, report, err := a.buildM3U(path, p)
	if err != nil || report.accepted != 1 {
		t.Fatal("dynamic M3U snapshot", report, err)
	}
	if !a.playSavedPlaylist(p) || !slices.Equal(a.Queue, []string{k1}) {
		t.Fatal("dynamic queue snapshot failed")
	}
	t.Cleanup(a.close)
	a.like(k2)
	if len(a.visible()) != 2 || !slices.Equal(a.Queue, []string{k1}) {
		t.Fatal("live rule changed already playing queue")
	}
	if len(p.Songs) != 0 {
		t.Fatal("materialized rule persisted")
	}
}
func TestSmartPickerStaleGuard30(t *testing.T) {
	a := smartPlaylistFixture(t)
	a.Lists = append(a.Lists, playlist{Name: "Smart", SmartQuery: "liked:yes"})
	a.pending = []playlist{{Name: "Smart"}}
	a.changes = map[string]bool{"Smart": true}
	a.targets = []string{"b.mp3"}
	a.commitPicker()
	if a.Lists[1].SmartQuery != "liked:yes" || len(a.Lists[1].Songs) != 0 {
		t.Fatal("stale picker converted smart list")
	}
	a.removed = removalUndo{key: "b.mp3", list: "Smart", until: time.Now().Add(time.Minute)}
	if a.undoRemoval() || len(a.Lists[1].Songs) != 0 {
		t.Fatal("stale undo mutated smart list")
	}
	if strings.TrimSpace(a.Lists[1].SmartQuery) == "" {
		t.Fatal("rule vanished")
	}
}
