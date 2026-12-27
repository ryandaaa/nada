package app

import (
	"fmt"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCollectionGroupingAndAlbumOrder(t *testing.T) {
	a := newApp("")
	a.paths = []string{"z", "a", "same-name", "compilation-1", "compilation-2", "unknown", "literal", "a", "missing"}
	a.songs["z"] = track{Title: "Second", Artist: "Aster", Album: "Quiet Roads", Disc: 1, Number: 2}
	a.songs["a"] = track{Title: "First", Artist: " aster ", Album: "Quiet Roads", Disc: 1, Number: 1}
	a.songs["same-name"] = track{Title: "Other", Artist: "Beryl", Album: "Quiet Roads"}
	a.songs["compilation-1"] = track{Title: "Second disc", Artist: "Different performer", AlbumArtist: "Various Artists", Album: "Selected Works", Disc: 2, Number: 1}
	a.songs["compilation-2"] = track{Title: "First disc", Artist: "Another performer", AlbumArtist: "Various Artists", Album: "Selected Works", Disc: 1, Number: 10}
	a.songs["unknown"] = track{Title: "Unlabelled"}
	a.songs["literal"] = track{Title: "Literal", Artist: "Unknown artist", Album: "Unknown album"}
	albums := a.collectionGroups("Albums", "")
	if len(albums) != 5 {
		t.Fatalf("albums conflated: %v", albums)
	}
	if got := a.collectionTracks(collectionRoute(collectionKey{Kind: "Albums", Artist: "aster", Album: "quiet roads"})); !slices.Equal(got, []string{"a", "z"}) {
		t.Fatalf("track order/deduplication: %v", got)
	}
	if got := a.collectionTracks(collectionRoute(collectionKey{Kind: "Albums", Artist: "various artists", Album: "selected works"})); !slices.Equal(got, []string{"compilation-2", "compilation-1"}) {
		t.Fatalf("album artist grouping or disc order: %v", got)
	}
	if got := a.collectionGroups("Albums", "quiet roads"); len(got) != 2 {
		t.Fatalf("same title artists missing: %d", len(got))
	}
	if got := a.collectionGroups("Artists", "Aster"); len(got) != 1 || len(got[0].tracks) != 2 {
		t.Fatal("normalized artist grouping")
	}
	if albums[len(albums)-1].key.Album != "" {
		t.Fatal("unknown albums should sort last")
	}
	if got := a.collectionGroups("Albums", "Different performer"); len(got) != 1 || got[0].name != "Selected Works" {
		t.Fatal("search must match album artist and actual performers")
	}
	k := collectionKey{Kind: "Albums", Artist: "an:artist / with dots", Album: "album:α — b"}
	if decoded, ok := collectionFromPage(collectionRoute(k)); !ok || decoded != k {
		t.Fatal("route encoding")
	}
	// An edit moves a track between cached groups after invalidation.
	a.songs["a"] = track{Title: "First", Artist: "Beryl", Album: "Quiet Roads", Number: 1}
	a.invalidateCollections()
	if got := a.collectionTracks(collectionRoute(collectionKey{Kind: "Albums", Artist: "beryl", Album: "quiet roads"})); len(got) != 2 {
		t.Fatalf("stale index after edit: %v", got)
	}
}
func TestCollectionsArtCacheBound(t *testing.T) {
	a := newApp(t.TempDir())
	data := testMetadataPNG(t)
	name, err := a.storeMetadataArtwork(data)
	if err != nil {
		t.Fatal(err)
	}
	art := loadCollectionArtwork("fixture.wav", a.dir, "fixture.wav", metadataOverride{Art: name})
	if art == nil {
		t.Fatal("local cover thumbnail unavailable")
	}
	for i := range collectionCoverCacheSize + 10 {
		a.rememberCollectionArtwork(fmt.Sprint(i), art)
	}
	if len(a.collectionsArt) != collectionCoverCacheSize || len(a.collectionsArtOrder) != collectionCoverCacheSize {
		t.Fatal("cache exceeds limit")
	}
	if _, ok := a.collectionsArt["0"]; ok {
		t.Fatal("oldest entry not evicted")
	}
	if x := loadCollectionArtwork("", a.dir, "fixture.wav", metadataOverride{Art: "../bad.img"}); x != nil {
		t.Fatal("unsafe art path accepted")
	}
	a.invalidateCollections()
	if len(a.collectionsArt) != 0 {
		t.Fatal("stale artwork after reload")
	}
}
func collectionFixture(t *testing.T) *app {
	t.Helper()
	a := newApp("")
	seed := silentWAV19(t, "silent")
	a.paths = []string{seed}
	a.songs[seed] = track{Title: "A quiet beginning", Artist: "Aster", Album: "Quiet Roads", Number: 1, Length: time.Second}
	other := silentWAV19(t, "silent-b")
	a.paths = append(a.paths, other)
	a.songs[other] = track{Title: "Night Drive", Artist: "Aster", Album: "Quiet Roads", Number: 2, Length: time.Second}
	for i, row := range [][2]string{{"Beryl", "Quiet Roads"}, {"Field Notes", "Still Water"}, {"Harbor Lights", "Northbound"}, {"Serein", "Early Bloom"}, {"Aster", "At Dusk"}, {"Fictional Ensemble", "Low Tide"}, {"Juniper", "Amber Sky"}, {"Aster", "Afterglow"}, {"Field Notes", "Echoes"}, {"The Trails", "Open Window"}, {"Serein", "Daybreak"}} {
		k := fmt.Sprintf("fixture-%d.wav", i)
		a.paths = append(a.paths, k)
		a.songs[k] = track{Title: row[1] + " track", Artist: row[0], Album: row[1], Number: 1, Length: time.Duration(160+i) * time.Second}
	}
	return a
}
func TestCollectionsNativeNavigation(t *testing.T) {
	assets.RegisterFonts()
	a := collectionFixture(t)
	defer a.close()
	a.nav("Albums")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if !tt.HasText("Quiet Roads") {
		t.Fatal("albums not rendered", tt.Texts())
	}
	// Titles are duplicated deliberately; action labels identify group owner.
	if _, ok := tt.Find("Album Quiet Roads by Aster"); !ok {
		tt.Scroll(750, 600, 0, 600)
		tt.Advance(time.Second)
	}
	if _, ok := tt.Find("Album Quiet Roads by Aster"); !ok {
		t.Fatal("Aster album missing", tt.Texts())
	}
	if dir := os.Getenv("NADA_COLLECTION_SCREEN"); dir != "" {
		a.list.ScrollTo(0, ui.Start)
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "21-Albums-Light.png"))
	}
	click19(t, tt, "Search music")
	tt.Type("Quiet Roads")
	tt.Advance(time.Second)
	if !tt.HasText("Aster") || !tt.HasText("Beryl") {
		t.Fatal("album search should preserve both albums", tt.Texts())
	}
	click19(t, tt, "Album Quiet Roads by Aster")
	tt.Advance(time.Second)
	if collectionParent(a.page) != "Albums" || len(a.visible()) != 2 || !tt.HasText("A quiet beginning") {
		t.Fatal("collection detail route/track filter", a.page, a.visible(), tt.Texts())
	}
	if dir := os.Getenv("NADA_COLLECTION_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "21-Album-Tracks-Light.png"))
	}
	if a.player != nil {
		t.Fatal("opening collection should not start playback")
	}
	click19(t, tt, "Play all")
	if a.player == nil || a.Last != a.paths[0] || !slices.Equal(a.Queue, a.paths[:2]) {
		t.Fatal("album should start ordered collection playback", a.msg, a.Queue)
	}
	a.close()
	a.show("")
	click19(t, tt, "Collections back")
	if a.page != "Albums" || a.query != "Quiet Roads" {
		t.Fatalf("back must restore collection search: %s %s", a.page, a.query)
	}
	click19(t, tt, "Artists")
	tt.Advance(time.Second)
	if a.page != "Artists" || !tt.HasText("Aster") {
		t.Fatal("artist navigation")
	}
	a.Dark = true
	tt.Frame()
	if dir := os.Getenv("NADA_COLLECTION_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "21-Artists-Dark.png"))
	}
	click19(t, tt, "Artist Aster")
	if collectionParent(a.page) != "Artists" || len(a.visible()) != 4 {
		t.Fatal("artist collection routes wrong", a.visible())
	}
	for _, k := range a.visible() {
		if !strings.EqualFold(a.songs[k].Artist, "Aster") {
			t.Fatal("unrelated artist")
		}
	}
}
func TestLargeCollectionGridVirtualized(t *testing.T) {
	assets.RegisterFonts()
	a := newApp("")
	a.nav("Albums")
	for i := range 5000 {
		k := fmt.Sprintf("test-%05d", i)
		a.paths = append(a.paths, k)
		a.songs[k] = track{Title: k, Artist: "Fixture Artist", Album: fmt.Sprintf("Album %05d", i)}
	}
	tt := ui.NewTester(a.view, 1200, 820)
	tt.Advance(time.Second)
	if len(a.collectionGroups("Albums", "")) != 5000 {
		t.Fatal("large library grouping incomplete")
	}
	first, last := a.list.Visible()
	if last-first > 10 || len(tt.Texts()) > 1000 {
		t.Fatalf("grid did not virtualize: visible rows %d-%d, built labels %d", first, last, len(tt.Texts()))
	}
	if a.collectionsActiveLoads != 0 {
		t.Fatal("headless renderer must not spawn background artwork reads")
	}
}
