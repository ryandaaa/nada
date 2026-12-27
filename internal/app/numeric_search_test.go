package app

import (
	"fmt"
	"nada/internal/assets"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNumericLibrarySearchStrictComparators(t *testing.T) {
	tr := track{Title: "Fixture", Artist: "Solo", Length: 5 * time.Minute, Year: 2024}
	for _, raw := range []string{"duration:5m", "duration:=300s", "duration:>=5m", "duration:<=5m", "duration:>299s", "duration:<1h", "duration:>=5M plays:>=10", "plays:10", "plays:=10", "plays:<=10", "plays:>9", "plays:<11", "artist:solo year:2024 duration:5m plays:10", `duration:">=5m"`} {
		q := compileLibrarySearch(raw)
		if q.invalid != "" || !q.matchesWithPlays(tr, "track", false, 10) {
			t.Errorf("valid query %q: %s", raw, q.invalid)
		}
	}
	for _, raw := range []string{"duration:>5m", "duration:<5m", "duration:4m", "plays:0", "plays:>10", "plays:<10", "duration:>=2h plays:>=10"} {
		q := compileLibrarySearch(raw)
		if q.invalid != "" || q.matchesWithPlays(tr, "track", false, 10) {
			t.Errorf("valid nonmatch %q: %s", raw, q.invalid)
		}
	}
	for _, raw := range []string{"duration:", "duration:>", "duration:5", "duration:5ms", "duration:-1s", "duration:1.5m", "duration:1m30s", "duration:=>5m", "duration:!=3m", "duration:>=9223372036854775807h", "plays:", "plays:>", "plays:-1", "plays:+1", "plays:1.1", "plays:1s", "plays:=>2", "plays:!=3", "plays:9223372036854775808", "plays:٠"} {
		q := compileLibrarySearch(raw)
		if q.invalid == "" || q.matchesWithPlays(tr, "track", false, 10) {
			t.Errorf("invalid query accepted: %q", raw)
		}
		if validateSmartQuery(raw) == nil {
			t.Errorf("invalid smart rule accepted: %q", raw)
		}
	}
	for _, raw := range []string{"duration:<90s", "duration:>=0s", "duration:0s"} {
		q := compileLibrarySearch(raw)
		if q.matchesWithPlays(track{}, "unknown", false, 0) || q.matchesWithPlays(track{Length: -time.Second}, "unknown", false, 0) {
			t.Fatal("unknown duration treated as zero", raw)
		}
	}
	if !compileLibrarySearch("plays:0").matchesWithPlays(track{}, "unknown", false, 0) {
		t.Fatal("absent stats not zero")
	}
	if !compileLibrarySearch(`"duration:5m"`).matches(track{Title: "duration:5m"}, "", false) {
		t.Fatal("quoted literal changed")
	}
	if err := validateSmartQuery("duration:>=5m plays:0"); err != nil {
		t.Fatal(err)
	}
}

func TestNumericSearchAllCachesRefreshOnPlaybackStarts(t *testing.T) {
	a := queueFixture22(t, "one", "two")
	a.songs["one"] = track{Title: "First", Artist: "Artist One", Album: "First Album", Length: 5 * time.Minute}
	a.songs["two"] = track{Title: "Second", Artist: "Artist Two", Album: "Second Album", Length: time.Minute}
	a.nav("Library")
	a.query = "plays:0"
	if got := a.visible(); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatal("initial visible", got)
	}
	if got, _ := a.smartPlaylistMatches("plays:0"); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatal("initial smart", got)
	}
	if got := a.collectionGroups("Albums", "plays:0"); len(got) != 2 {
		t.Fatal("initial album search", got)
	}
	a.commandQuery = "plays:0"
	a.commandResults()
	if !slices.Equal(a.commandTrackKeys, []string{"one", "two"}) {
		t.Fatal("initial command cache", a.commandTrackKeys)
	}
	start := a.statsEpoch
	now := time.Now()
	a.rememberLibrary(now)
	if a.statsEpoch != start+1 {
		t.Fatal("new first-seen generation", a.statsEpoch)
	}
	a.rememberLibrary(now.Add(time.Second))
	if a.statsEpoch != start+1 {
		t.Fatal("unchanged first seen invalidated", a.statsEpoch)
	}
	a.recordStart("one", now)
	if a.Stats["one"].Plays != 1 || a.statsEpoch != start+2 {
		t.Fatal("actual start not counted")
	}
	if got := a.visible(); !slices.Equal(got, []string{"two"}) {
		t.Fatal("stale visible cache", got)
	}
	if got, _ := a.smartPlaylistMatches("plays:0"); !slices.Equal(got, []string{"two"}) {
		t.Fatal("stale smart cache", got)
	}
	if got := a.collectionGroups("Albums", "plays:0"); len(got) != 1 || got[0].name != "Second Album" {
		t.Fatal("stale collections cache", got)
	}
	a.commandResults()
	if !slices.Equal(a.commandTrackKeys, []string{"two"}) {
		t.Fatal("stale command cache", a.commandTrackKeys)
	}
	a.query = "duration:>=5m plays:>=1"
	if got := a.visible(); !slices.Equal(got, []string{"one"}) {
		t.Fatal("combined typed query", got)
	}
}

func TestNumericSmartRuleUpdatesAfterNativeHistoryClear(t *testing.T) {
	assets.RegisterFonts()
	a := queueFixture22(t, "one", "two")
	a.songs["one"] = track{Title: "First", Artist: "Artist", Length: 5 * time.Minute}
	a.songs["two"] = track{Title: "Second", Artist: "Artist", Length: 6 * time.Minute}
	if !a.createSmartPlaylist("Never played long", "duration:>=5m plays:0") {
		t.Fatal(a.msg)
	}
	a.recordStart("one", time.Now())
	a.appendHistory("one", time.Now())
	if got := a.playlistKeys(a.current()); !slices.Equal(got, []string{"two"}) {
		t.Fatal("rule not live", got)
	}
	before := a.statsEpoch
	a.nav("History")
	tt := ui.NewTester(a.view, 1280, 820)
	click19(t, tt, "Clear history")
	click19(t, tt, "Clear")
	if a.statsEpoch != before+1 || a.Stats["one"].Plays != 0 || len(a.History) != 0 {
		t.Fatal("history clear did not invalidate counts")
	}
	a.nav("list:Never played long")
	if got := a.playlistKeys(a.current()); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatal("smart cache stale after history clear", got)
	}
	restored := newApp(a.dir)
	if len(restored.Lists) != 1 || restored.Lists[0].SmartQuery != "duration:>=5m plays:0" {
		t.Fatal("typed saved rule not restored", restored.Lists)
	}
}
func BenchmarkNumericSearch100k(b *testing.B) {
	q := compileLibrarySearch("duration:>=5m plays:>=10")
	tracks := make([]track, 100000)
	plays := make([]int, len(tracks))
	for i := range tracks {
		tracks[i] = track{Title: fmt.Sprint(i), Length: time.Duration(i%500) * time.Second}
		plays[i] = i % 20
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for i, tr := range tracks {
			_ = q.matchesWithPlays(tr, "track", false, plays[i])
		}
	}
}

func TestNumericSearchStatsLookupOnlyWhenNeeded(t *testing.T) {
	a := newApp("")
	key := "track"
	tr := track{Title: "Quiet", Length: 5 * time.Minute}
	a.Stats = map[string]listenStat{key: {Plays: 9}}
	for _, raw := range []string{"", "Quiet", "duration:>=5m", "\"plays:9\""} {
		q := compileLibrarySearch(raw)
		if q.usesPlays {
			t.Fatal("unnecessary stats lookup", raw)
		}
	}
	q := compileLibrarySearch("Quiet plays:9")
	if !q.usesPlays || !q.matchesAppTrack(a, tr, key) {
		t.Fatal("numeric match lost")
	}
	q = compileLibrarySearch("plays:0")
	if !q.usesPlays || q.matchesAppTrack(a, tr, key) {
		t.Fatal("play count was not consulted")
	}
}
