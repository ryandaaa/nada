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

func overviewFixture(t *testing.T, n int) *app {
	t.Helper()
	a := fixture(1)
	a.Lists = nil
	a.Descriptions = map[string]string{}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("Collection %02d", i+1)
		a.Lists = append(a.Lists, playlist{Name: name, Offset: .5})
	}
	if n >= 3 {
		a.Lists[2].Name = "Quiet evening"
		a.Descriptions["Quiet evening"] = "Late study session"
	}
	if n >= 5 {
		a.Lists[4].Name = "Café walks"
		a.Descriptions["Café walks"] = "Weekend outside"
	}
	return a
}

func TestPlaylistOverviewNativeNavigationAndSearch(t *testing.T) {
	assets.RegisterFonts()
	a := overviewFixture(t, 12)
	a.Slim = false
	a.nav("Home")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if _, ok := tt.Find("All playlists"); !ok {
		t.Fatal("overflowing Home hid overview link", tt.Texts())
	}
	click19(t, tt, "All playlists")
	if a.page != playlistOverviewPage {
		t.Fatal("wrong route", a.page)
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("Search playlists"); !ok {
		t.Fatal("playlist-specific search missing")
	}
	click19(t, tt, "Search playlists")
	tt.Type("quiet study")
	tt.Frame()
	if _, ok := tt.Find("Playlist: Quiet evening"); !ok {
		t.Fatal("name+description search failed", tt.Texts())
	}
	if _, ok := tt.Find("Playlist: Collection 01"); ok {
		t.Fatal("unmatched tile remained")
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("CAFE\u0301")
	tt.Frame()
	if _, ok := tt.Find("Playlist: Café walks"); !ok {
		t.Fatal("Unicode search failed", tt.Texts())
	}
	click19(t, tt, "Playlist: Café walks")
	if a.page != "list:Café walks" {
		t.Fatal("tile did not open playlist", a.page)
	}
	a.nav("Library")
	tt.Frame()
	click19(t, tt, "Playlists")
	if a.page != playlistOverviewPage {
		t.Fatal("sidebar heading not clickable", a.page)
	}
	a.nav("Home")
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.Type("browse playlists")
	tt.Key(0, ui.KeyEnter)
	if a.page != playlistOverviewPage {
		t.Fatal("command palette did not navigate", a.page, tt.Texts())
	}
}
func TestPlaylistOverviewHomeLinkAndEmptyStates(t *testing.T) {
	assets.RegisterFonts()
	a := overviewFixture(t, 2)
	a.nav("Home")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if _, ok := tt.Find("All playlists"); ok {
		t.Fatal("Home shows redundant overview link when all fit")
	}
	if _, ok := tt.Find("Playlist: Collection 01"); !ok {
		t.Fatal("Home card changed")
	}
	a.Lists = nil
	a.nav(playlistOverviewPage)
	tt.Frame()
	if !tt.HasText("No playlists yet.") {
		t.Fatal("empty state", tt.Texts())
	}
	if _, ok := tt.Find("New playlist"); !ok {
		t.Fatal("create unavailable")
	}
	if _, ok := tt.Find("Import"); !ok {
		t.Fatal("import unavailable")
	}
	click19(t, tt, "New playlist")
	if a.page != "New playlist" {
		t.Fatal("create route broken", a.page)
	}
}
func TestPlaylistOverviewVirtualizedLargeListAndResize(t *testing.T) {
	assets.RegisterFonts()
	a := overviewFixture(t, 2000)
	a.nav(playlistOverviewPage)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	cols := a.playlistOverviewCols
	first, last := a.list.Visible()
	if cols < 3 || last-first > 20 || last < first {
		t.Fatal("wide grid not virtualized", cols, first, last)
	}
	sf, sl := a.sidebarPlaylistList.Visible()
	if sl-sf > 80 || sl < sf {
		t.Fatal("sidebar not virtualized", sf, sl)
	}
	if _, ok := tt.Find("Playlist: Collection 2000"); ok {
		t.Fatal("last tile constructed at start")
	}
	a.list.ScrollToEnd()
	tt.Frame()
	tt.Advance(time.Second)
	if _, ok := tt.Find("Playlist: Collection 2000"); !ok {
		f, l := a.list.Visible()
		t.Fatal("scroll to final playlist failed", f, l)
	}
	tt.SetSize(880, 760)
	tt.Advance(time.Second)
	if a.playlistOverviewCols >= cols {
		t.Fatal("narrow grid didn't reflow", a.playlistOverviewCols, cols)
	}
	first, last = a.list.Visible()
	if last-first > 20 || last < first {
		t.Fatal("narrow grid not virtualized", first, last)
	}
}
func TestPlaylistOverviewCollapsedMinimumWindowFits(t *testing.T) {
	assets.RegisterFonts()
	a := overviewFixture(t, 12)
	a.Slim = true
	a.nav(playlistOverviewPage)
	tt := ui.NewTester(a.view, 780, 610)
	tt.Advance(time.Second)
	main, ok := tt.Find("Main surface")
	if !ok {
		t.Fatal("main surface missing")
	}
	for _, label := range []string{"New playlist", "Import", "Search playlists", "Playlist: Collection 01", "Playlist: Collection 02"} {
		r, ok := tt.Find(label)
		if !ok || r.X < main.X-1 || r.X+r.W > main.X+main.W+1 {
			t.Fatal("control/tile overflows compact overview", label, r, main)
		}
	}
	if a.playlistOverviewCols != 2 {
		t.Fatal("unexpected minimum-width columns", a.playlistOverviewCols)
	}
}

func TestPlaylistOverviewThumbnailBounds(t *testing.T) {
	a := overviewFixture(t, 1)
	files, _ := assets.Photos.ReadDir("sleeves")
	b, e := assets.Photos.ReadFile("sleeves/" + files[0].Name())
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "cover.jpg")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	img, cost := decodePlaylistOverviewCover(path)
	if img == nil || cost <= 0 || cost > maxOverviewCoverPixels*4 {
		t.Fatal("invalid thumbnail size", cost)
	}
	if src := a.playlistOverviewCover(path, false); src != nil {
		t.Fatal("invisible cover loaded")
	}
	if a.playlistOverviewCover(path, true) == nil {
		t.Fatal("visible cover absent")
	}
	if len(a.overviewCovers) != 1 {
		t.Fatal("cache not populated")
	}
	for i := 0; i < 100; i++ {
		a.rememberPlaylistOverviewCover(fmt.Sprintf("fixture-%d", i), img, cost)
	}
	if len(a.overviewCovers) > maxOverviewCoverEntries || a.overviewCoverBytes > maxOverviewCoverBytes {
		t.Fatal("thumbnail cache unbounded", len(a.overviewCovers), a.overviewCoverBytes)
	}
	epoch := a.overviewCoverEpoch
	a.invalidatePlaylistOverviewCover("fixture-99")
	if _, ok := a.overviewCovers["fixture-99"]; ok || a.overviewCoverEpoch != epoch+1 {
		t.Fatal("cover invalidation failed")
	}
	if img, _ := decodePlaylistOverviewCover(filepath.Join(t.TempDir(), "missing.jpg")); img != nil {
		t.Fatal("invented missing art")
	}
}

func TestPlaylistOverviewRejectsStaleThumbnailCompletion(t *testing.T) {
	a := overviewFixture(t, 1)
	a.overviewCoverBusy = true
	epoch := a.overviewCoverEpoch
	a.invalidatePlaylistOverviewCover("changed.jpg")
	a.acceptPlaylistOverviewCover(epoch, "changed.jpg", nil, 0)
	if a.overviewCoverBusy || len(a.overviewCovers) != 0 {
		t.Fatal("stale thumbnail accepted")
	}
	a.overviewCoverBusy = true
	a.acceptPlaylistOverviewCover(a.overviewCoverEpoch, "changed.jpg", nil, 0)
	if _, ok := a.overviewCovers["changed.jpg"]; !ok || a.overviewCoverBusy {
		t.Fatal("current thumbnail completion lost")
	}
}

func TestPlaylistOverviewNativePlaySnapshot(t *testing.T) {
	assets.RegisterFonts()
	a := overviewFixture(t, 2)
	first := silentWAV19(t, "Overview first")
	second := silentWAV19(t, "Overview second")
	a.paths = []string{first, second}
	a.songs[first] = readTrack(first)
	a.songs[second] = readTrack(second)
	v := a.songs[first]
	v.Artist = "Synthetic first"
	a.songs[first] = v
	v = a.songs[second]
	v.Artist = "Synthetic second"
	a.songs[second] = v
	a.Lists[0] = playlist{Name: "Static overview", Songs: []string{first, second}}
	a.Lists[1] = playlist{Name: "Smart overview", SmartQuery: "artist:second"}
	defer a.close()
	a.nav(playlistOverviewPage)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	play := func(name string) {
		r, ok := tt.Find("Playlist: " + name)
		if !ok {
			t.Fatal("missing tile", name)
		}
		tt.Move(r.X+r.W*.5, r.Y+r.H*.4)
		tt.Advance(250 * time.Millisecond)
		click19(t, tt, "Play "+name)
	}
	play("Static overview")
	if a.page != playlistOverviewPage || a.Last != first || !slices.Equal(a.Queue, []string{first, second}) {
		t.Fatal("static hover play didn't snapshot", a.page, a.Last, a.Queue)
	}
	play("Smart overview")
	if a.page != playlistOverviewPage || a.Last != second || !slices.Equal(a.Queue, []string{second}) || a.Lists[1].SmartQuery != "artist:second" || len(a.Lists[1].Songs) != 0 {
		t.Fatal("smart hover play mutated rule or route", a.page, a.Last, a.Queue)
	}
}

func TestPlaylistOverviewScreens(t *testing.T) {
	dir := os.Getenv("NADA_PLAYLIST_OVERVIEW_SCREEN")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	a := overviewFixture(t, 12)
	names := []string{"Slow mornings", "After the rain", "Quiet evening", "Far from home", "Café walks", "Night drives", "Instrumental", "Warm sunlight", "Weekend", "Soft focus", "On repeat", "Long journeys"}
	files, _ := assets.Photos.ReadDir("sleeves")
	coverDir := t.TempDir()
	for i := range a.Lists {
		a.Lists[i].Name = names[i]
		if i%3 != 2 {
			b, e := assets.Photos.ReadFile("sleeves/" + files[i%len(files)].Name())
			if e != nil {
				t.Fatal(e)
			}
			p := filepath.Join(coverDir, fmt.Sprintf("cover-%d.jpg", i))
			if e = os.WriteFile(p, b, 0600); e != nil {
				t.Fatal(e)
			}
			a.Lists[i].Cover = p
		}
	}
	a.Descriptions["Quiet evening"] = "Late study session"
	a.Descriptions["Night drives"] = "For empty roads"
	a.Descriptions["Soft focus"] = "Everything else can wait"
	a.Lists[10].SmartQuery = "plays:>=10"
	a.nav("Home")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	snapshot(t, tt, filepath.Join(dir, "Playlist-Overview-Home.png"))
	click19(t, tt, "All playlists")
	tt.Advance(time.Second)
	snapshot(t, tt, filepath.Join(dir, "Playlist-Overview-Light.png"))
	a.Dark = true
	tt.SetSize(880, 760)
	tt.Advance(time.Second)
	snapshot(t, tt, filepath.Join(dir, "Playlist-Overview-Dark-Narrow.png"))
	if !strings.EqualFold(a.page, playlistOverviewPage) {
		t.Fatal(a.page)
	}
}

func TestPlaylistOverviewSearchCacheInvalidation(t *testing.T) {
	a := overviewFixture(t, 3)
	a.Descriptions["Quiet evening"] = "needle"
	if got := a.playlistOverviewMatches("needle"); len(got) != 1 {
		t.Fatal(got)
	}
	if got := a.playlistOverviewMatches("needle"); len(got) != 1 || !a.overviewMatchValid {
		t.Fatal(got)
	}
	a.Descriptions["Quiet evening"] = "different"
	a.save()
	if got := a.playlistOverviewMatches("needle"); len(got) != 0 {
		t.Fatal("stale description", got)
	}
}
