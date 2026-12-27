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

func extraUIFixture(t *testing.T) *app {
	t.Helper()
	a := newApp("")
	a.Root = t.TempDir()
	a.paths = []string{filepath.Join(a.Root, "A", "Live", "one.wav"), filepath.Join(a.Root, "B", "Live", "two.flac"), filepath.Join(a.Root, "root.wav"), "tg:123:4"}
	for i, v := range []track{{Title: "First", Artist: "Ensemble", Album: "Record", Genre: "Ambient", Length: time.Minute}, {Title: "Second", Artist: "Other", Album: "Record", Genre: "Jazz", Length: 2 * time.Minute}, {Title: "Third", Artist: "Ensemble", Album: "Record", Genre: "Ambient", Length: 3 * time.Minute}, {Title: "Remote fixture", Artist: "Remote", Album: "Telegram", Genre: "Jazz", Length: 2 * time.Minute}} {
		a.songs[a.paths[i]] = v
	}
	return a
}
func TestExtraCollectionsLazy31(t *testing.T) {
	a := extraUIFixture(t)
	folders := a.collectionGroups(folderCollectionKind, "")
	if len(folders) != 3 || a.baseCollectionsReady || !a.extraCollectionsReady {
		t.Fatal("extra browsing built unrelated index", len(folders))
	}
	var branch *musicCollection
	for _, g := range folders {
		if g.artist == "A/Live" {
			branch = g
		}
	}
	if branch == nil {
		t.Fatal("folder branch missing")
	}
	route := collectionRoute(branch.key)
	if k, ok := collectionFromPage(route); !ok || k != branch.key {
		t.Fatal("invalid real route", route)
	}
	a.buildCollections()
	if !a.baseCollectionsReady || len(a.collectionTracks(route)) != 1 {
		t.Fatal("base index erased extra group")
	}
	if groups := a.collectionGroups(genreCollectionKind, "source:telegram"); len(groups) != 1 || groups[0].name != "Jazz" {
		t.Fatal("genre search result", groups)
	}
	a.invalidateCollections()
	if a.baseCollectionsReady || a.extraCollectionsReady {
		t.Fatal("stale groups retained")
	}
}
func TestExtraCollectionNative31(t *testing.T) {
	assets.RegisterFonts()
	a := extraUIFixture(t)
	a.nav("Library")
	tt := ui.NewTester(a.view, 1520, 960)
	click := func(v string) {
		t.Helper()
		if e := tt.Click(v); e != nil {
			t.Fatal(e, tt.Texts())
		}
	}
	click("Browse library")
	click("Browse Folders")
	if a.page != folderCollectionKind {
		t.Fatal("folder navigation failed", a.page)
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "A/Live") || !strings.Contains(strings.Join(tt.Texts(), " "), "B/Live") {
		t.Fatal("branches not distinguishable", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE31"); d != "" {
		snapshot(t, tt, filepath.Join(d, "31-Folders-Light.png"))
	}
	click("Folders Live A/Live")
	if collectionParent(a.page) != folderCollectionKind || len(a.visible()) != 1 || a.visible()[0] != a.paths[0] {
		t.Fatal("wrong folder playback collection", a.page, a.visible())
	}
	click("Back to folders")
	click("Browse library")
	click("Browse Genres")
	if a.page != genreCollectionKind {
		t.Fatal(a.page)
	}
	if d := os.Getenv("NADA_MILESTONE31"); d != "" {
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "31-Genres-Dark.png"))
	}
}
func TestAudioFileDrop31(t *testing.T) {
	a := newApp("")
	a.Root = t.TempDir()
	f := silentWAV19(t, "Dropped audio")
	a.dropAudioFiles([]string{f, "/does/not/exist"}, a.Root)
	if len(a.pendingOpen) != 1 || a.pendingOpen[0] != f || a.pendingOpenPlay || a.player != nil {
		t.Fatal("drop did not queue import without autoplay", a.pendingOpen)
	}
	root := a.Root
	a.dropAudioFiles([]string{t.TempDir()}, root)
	if a.Root != root || len(a.pendingOpen) != 1 {
		t.Fatal("directory drop changed root")
	}
}
