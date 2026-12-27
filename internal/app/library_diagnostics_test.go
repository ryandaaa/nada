package app

import (
	"context"
	"encoding/json"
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

func badAudioFixture35(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not audio: deliberately invalid test fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func replaceWithSilence35(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(silentWAV19(t, "diagnostic-silence"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func diagForIndex35(root string, index libraryIndex) libraryScanDiagnostics {
	return collectLibraryScanDiagnostics([]string{root}, map[string]libraryIndex{root: index}, []libraryRootStatus{{Root: root, Available: true}}, libraryDiagnosticLimit)
}

func TestLibraryDiagnosticsCandidates35(t *testing.T) {
	root := t.TempDir()
	valid := watchedFixture(t, root, "valid.wav")
	invalidNames := []string{"broken.wav", "broken.mp3", "broken.ogg", "broken.flac", "broken.aiff", "broken.aif", "broken.aifc", "nested/résumé [test] #1.m4a"}
	unsupportedNames := []string{"bytes.AAC", "file.opus", "file.wma", "file.ape"}
	for _, name := range append(slices.Clone(invalidNames), unsupportedNames...) {
		badAudioFixture35(t, root, name)
	}
	badAudioFixture35(t, root, "notes.txt")
	badAudioFixture35(t, root, "movie.mp4")
	// Nested symlinks are not scanned or counted.
	_ = os.Symlink(valid, filepath.Join(root, "linked.wav"))
	reads := 0
	idx, res := updateLibraryIndex(context.Background(), root, nil, false, func(path string) track {
		if !musicFile(path) {
			t.Fatalf("unsupported/unrelated file read: %q", path)
		}
		reads++
		return readTrack(path)
	})
	if res.err != nil || reads != len(invalidNames)+1 || !slices.Equal(res.paths, []string{valid}) || res.unsupported != len(invalidNames)+len(unsupportedNames) || len(idx) != 1+res.unsupported {
		t.Fatalf("scan %+v reads=%d index=%d", res, reads, len(idx))
	}
	diag := diagForIndex35(root, idx)
	if diag.Total != res.unsupported || diag.Invalid != len(invalidNames) || diag.UnsupportedExtensions != len(unsupportedNames) || diag.ScannedRoots != 1 || len(diag.Items) != diag.Total {
		t.Fatalf("diagnostic counts %+v", diag)
	}
	for _, issue := range diag.Items {
		if issue.Root != root || !withinRoot(root, issue.Path) {
			t.Fatalf("unscoped issue %+v", issue)
		}
		if issue.Kind == libraryIssueExtension && !unsupportedAudioExtension(issue.Path) {
			t.Fatalf("wrong extension category %+v", issue)
		}
		if issue.Kind == libraryIssueDecoder && !musicFile(issue.Path) {
			t.Fatalf("wrong decoder category %+v", issue)
		}
	}
	paths, _, err := scan(root)
	if err != nil || !slices.Equal(paths, []string{valid}) {
		t.Fatalf("direct scan advertised invalid audio %v %v", paths, err)
	}
}

func TestLibraryDiagnosticsIncrementalCache35(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	invalid := badAudioFixture35(t, root, "broken.wav")
	unsupported := badAudioFixture35(t, root, "file.opus")
	reads := 0
	read := func(path string) track {
		if path == unsupported {
			t.Fatal("unsupported extension opened")
		}
		reads++
		return readTrack(path)
	}
	idx, result := updateLibraryIndex(context.Background(), root, nil, false, read)
	if result.err != nil || reads != 1 || result.unsupported != 2 || len(result.paths) != 0 {
		t.Fatalf("first %+v reads=%d", result, reads)
	}
	if err := saveRootLibraryIndexCache(cache, root, idx); err != nil {
		t.Fatal(err)
	}
	disk, err := loadRootLibraryIndexDisk(cache, root)
	if err != nil || disk.Version != metadataIndexVersion || len(disk.Entries) != 2 {
		t.Fatalf("cache %+v %v", disk, err)
	}
	cached, err := loadRootLibraryIndexCache(cache, root, false)
	if err != nil || len(cached) != 2 {
		t.Fatalf("cache load %+v %v", cached, err)
	}
	idx, result = updateLibraryIndex(context.Background(), root, cached, false, read)
	if result.err != nil || reads != 1 || result.unsupported != 2 || result.changed() {
		t.Fatalf("unchanged rejected files re-read %+v reads=%d", result, reads)
	}
	replaceWithSilence35(t, invalid)
	idx, result = updateLibraryIndex(context.Background(), root, idx, false, read)
	if result.err != nil || reads != 2 || result.unsupported != 1 || !slices.Equal(result.paths, []string{invalid}) || !slices.Equal(result.updated, []string{invalid}) {
		t.Fatalf("repaired file %+v reads=%d", result, reads)
	}
	if err = os.Rename(unsupported, filepath.Join(root, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	idx, result = updateLibraryIndex(context.Background(), root, idx, false, read)
	if result.err != nil || reads != 2 || result.unsupported != 0 || !slices.Equal(result.removed, []string{unsupported}) || diagForIndex35(root, idx).Total != 0 {
		t.Fatalf("removed candidate %+v reads=%d", result, reads)
	}
}

func TestLibraryDiagnosticsLegacyCacheMigration35(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	a, b := watchedFixture(t, root, "legacy-zero.wav"), watchedFixture(t, root, "valid.wav")
	idx, result := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if result.err != nil {
		t.Fatal(result.err)
	}
	// Recreate the old v1 behavior: a zero-duration WAV was admitted despite
	// its failed/incomplete decode. A valid positive-duration row should not
	// be decoded again merely because the diagnostics schema changed.
	old := idx[a]
	old.track.Length = 0
	idx[a] = old
	if err := saveLibraryIndexCache(cache, root, idx); err != nil {
		t.Fatal(err)
	}
	disk, err := loadRootLibraryIndexDisk(cache, root)
	if err != nil {
		t.Fatal(err)
	}
	disk.Version = 1
	raw, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cache, metadataIndexFilename), raw, 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := loadRootLibraryIndexCache(cache, root, false)
	if err != nil || restored[a].info != nil || restored[b].info == nil {
		t.Fatalf("v1 migration %+v %v", restored, err)
	}
	reads := 0
	next, res := updateLibraryIndex(context.Background(), root, restored, false, func(path string) track {
		reads++
		if path != a {
			t.Fatalf("valid row reopened: %s", path)
		}
		return readTrack(path)
	})
	if res.err != nil || reads != 1 || len(next) != 2 || len(res.paths) != 2 || res.unsupported != 0 {
		t.Fatalf("v1 revalidate %+v reads=%d", res, reads)
	}
	now, e := currentLibraryRootIdentity(root)
	if e != nil || !disk.identity().sameLocation(now) {
		t.Fatalf("v1 root identity lost %v", e)
	}
}

func TestLibraryDiagnosticsBoundAndOffline35(t *testing.T) {
	const n = 50000
	roots := []string{"/synthetic-a", "/synthetic-unavailable"}
	indexes := map[string]libraryIndex{roots[0]: make(libraryIndex, n), roots[1]: {}}
	for i := 0; i < n; i++ {
		ext := ".wav"
		if i%2 == 0 {
			ext = ".opus"
		}
		key := filepath.Join(roots[0], fmt.Sprintf("track-%06d%s", i, ext))
		indexes[roots[0]][key] = indexedTrack{}
	}
	for i := 0; i < 200; i++ {
		indexes[roots[1]][filepath.Join(roots[1], fmt.Sprintf("bad-%03d.wav", i))] = indexedTrack{}
	}
	statuses := []libraryRootStatus{{Root: roots[0], Available: true}, {Root: roots[1], Error: "Drive unavailable"}}
	first := collectLibraryScanDiagnostics(roots, indexes, statuses, libraryDiagnosticLimit)
	second := collectLibraryScanDiagnostics(roots, indexes, statuses, libraryDiagnosticLimit)
	if first.Total != n || first.Invalid != n/2 || first.UnsupportedExtensions != n/2 || len(first.Items) != libraryDiagnosticLimit || first.ScannedRoots != 1 || !slices.Equal(first.UnavailableRoots, roots[1:]) || !slices.Equal(first.Items, second.Items) {
		t.Fatal("bounded count or order incorrect", first.Total, first.Invalid, len(first.Items))
	}
	if !strings.HasSuffix(first.Items[0].Path, "track-000000.opus") || !strings.HasSuffix(first.Items[499].Path, "track-000499.wav") {
		t.Fatalf("non-deterministic bounded prefix %q %q", first.Items[0].Path, first.Items[499].Path)
	}
	res := aggregateLibraryWatchResult(libraryWatchRequest{root: roots[0], generation: 1}, roots, nil, indexes, statuses, false)
	if res.unsupported != n || res.diagnostics.Total != n || len(res.paths) != 0 {
		t.Fatalf("aggregate included inaccessible root: %d %d %d", res.unsupported, res.diagnostics.Total, len(res.paths))
	}
}

func TestLibraryDiagnosticsNoStaleExplicit35(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	invalid := badAudioFixture35(t, root, "formerly-valid.wav")
	external := watchedFixture(t, other, "loose.wav")
	a := newApp("")
	a.Root = root
	a.generation = 1
	a.explicitTracks = map[string]track{invalid: {Title: "Stale", Length: time.Second}, external: {Title: "Loose", Length: time.Second}}
	a.LooseFiles = []string{external}
	idx, r := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if r.err != nil {
		t.Fatal(r.err)
	}
	res := aggregateLibraryWatchResult(libraryWatchRequest{root: root, generation: 1}, []string{root}, nil, map[string]libraryIndex{root: idx}, []libraryRootStatus{{Root: root, Available: true, Unsupported: 1}}, false)
	a.applyWatchResult(res)
	if _, ok := a.songs[invalid]; ok || slices.Contains(a.paths, invalid) {
		t.Fatal("stale explicit file resurrected")
	}
	if _, ok := a.songs[external]; !ok || a.scanDiagnostics.Total != 1 {
		t.Fatal("loose file or diagnostics lost")
	}
	if _, err := os.Stat(invalid); err != nil {
		t.Fatal("source modified", err)
	}
}

func TestLibraryDiagnosticsNative35(t *testing.T) {
	assets.RegisterFonts()
	a := newApp("")
	base := t.TempDir()
	root, offline := filepath.Join(base, "Fictional collection"), filepath.Join(base, "Detached archive")
	a.Root = root
	a.AdditionalRoots = []string{offline}
	a.generation = 1
	watchedFixture(t, root, "valid silence.wav")
	for _, name := range []string{"broken recording.wav", "incomplete transfer.flac", "invalid header.mp3", "nested/damaged archive.m4a", "nested/archived track.opus", "nested/old format.wma"} {
		badAudioFixture35(t, root, name)
	}
	idx, scan := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if scan.err != nil {
		t.Fatal(scan.err)
	}
	// Use actual scanner output from this disposable synthetic collection.
	result := aggregateLibraryWatchResult(libraryWatchRequest{root: root, generation: 1}, []string{root, offline}, nil, map[string]libraryIndex{root: idx, offline: {}},
		[]libraryRootStatus{{Root: root, Available: true, Tracks: len(scan.paths), Unsupported: scan.unsupported}, {Root: offline, Error: "Not connected"}}, false)
	a.applyWatchResult(result)
	if a.scanDiagnostics.Total != 6 || a.scanDiagnostics.Invalid != 4 || a.scanDiagnostics.UnsupportedExtensions != 2 {
		t.Fatal(a.scanDiagnostics)
	}
	a.nav("Library")
	tt := ui.NewTester(a.view, 1280, 820)
	click19(t, tt, "Review scan diagnostics")
	tt.Advance(time.Second)
	if a.page != libraryDiagnosticsPage || !tt.HasText("Scan diagnostics") || !tt.HasText("broken recording.wav") || !tt.HasText("File extension not supported by this build") || !tt.HasText("6 skipped audio files") {
		t.Fatalf("diagnostic view missing %s %v", a.page, tt.Texts())
	}
	if _, ok := tt.Find("Delete"); ok {
		t.Fatal("destructive action in diagnostics")
	}
	if dir := os.Getenv("NADA_MILESTONE35"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "35-Scan-Diagnostics-Light.png"))
		a.Dark = true
		a.ThemeMode = "Dark"
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "35-Scan-Diagnostics-Dark.png"))
	}
	click19(t, tt, "Music folders")
	tt.Advance(time.Second)
	if a.page != "Settings" || a.settingsSection != "Library" {
		t.Fatalf("reconnect path %s/%s", a.page, a.settingsSection)
	}
}

func TestLibraryDiagnosticsGeneration35(t *testing.T) {
	root := t.TempDir()
	invalid := badAudioFixture35(t, root, "broken.wav")
	results := make(chan libraryWatchResult, 10)
	w := newLibraryWatcher(25*time.Millisecond, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.unsupported != 1 || first.diagnostics.Total != 1 || first.diagnostics.Items[0].Path != invalid {
		t.Fatalf("published issue %+v", first)
	}
	a := newApp("")
	a.Root = root
	a.generation = 1
	a.applyWatchResult(first)
	replaceWithSilence35(t, invalid)
	repaired := waitRootResult33(t, results, root, func(s libraryRootStatus) bool { return s.Available && s.Unsupported == 0 && s.Tracks == 1 })
	if repaired.diagnostics.Total != 0 || len(repaired.paths) != 1 {
		t.Fatalf("repair not published %+v", repaired)
	}
	a.applyWatchResult(repaired)
	a.generation = 2
	a.applyWatchResult(first)
	if a.scanDiagnostics.Total != 0 || len(a.paths) != 1 {
		t.Fatal("stale diagnostics overwrote current scan")
	}
}

func TestLibraryDiagnosticsExplicitNewerVersion35(t *testing.T) {
	root := t.TempDir()
	path := badAudioFixture35(t, root, "repaired.wav")
	idx, r := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if r.err != nil || r.unsupported != 1 {
		t.Fatal(r)
	}
	request := libraryWatchRequest{root: root, generation: 1}
	old := aggregateLibraryWatchResult(request, []string{root}, nil, map[string]libraryIndex{root: idx}, []libraryRootStatus{{Root: root, Available: true, Unsupported: 1}}, false)
	// Repair a file and open its valid newer version after the completed
	// watcher snapshot observed the earlier broken bytes.
	replaceWithSilence35(t, path)
	a := newApp("")
	a.Root = root
	a.generation = 1
	opened := indexExplicitFiles([]string{path})
	if len(opened.keys) != 1 || opened.infos[path] == nil {
		t.Fatal("valid explicit open failed")
	}
	a.applyOpenedFiles(opened, false)
	a.applyWatchResult(old)
	if _, ok := a.songs[path]; !ok || !slices.Contains(a.paths, path) {
		t.Fatal("newer valid version lost to older rejected scan")
	}
	// A brand-new explicit file that did not exist during the old walk
	// also survives the older result.
	// Each watcher publication transfers its songs map to the UI. Build a
	// fresh publication of the old walk instead of reusing the UI-mutated
	// map from the earlier result.
	staleWalk := aggregateLibraryWatchResult(request, []string{root}, nil, map[string]libraryIndex{root: idx}, []libraryRootStatus{{Root: root, Available: true, Unsupported: 1}}, false)
	added := watchedFixture(t, root, "new.wav")
	a.applyOpenedFiles(indexExplicitFiles([]string{added}), false)
	a.applyWatchResult(staleWalk)
	if !slices.Contains(a.paths, added) {
		t.Fatal("recent explicit creation lost")
	}
	// Now actually damage the previously valid file. This rejected version
	// is current, so it must not survive through stale explicit metadata.
	if err := os.WriteFile(path, []byte("different invalid bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	next, r := updateLibraryIndex(context.Background(), root, idx, false, readTrack)
	if r.err != nil || r.unsupported != 1 {
		t.Fatal(r)
	}
	latest := aggregateLibraryWatchResult(request, []string{root}, map[string]libraryIndex{root: idx}, map[string]libraryIndex{root: next}, []libraryRootStatus{{Root: root, Available: true, Unsupported: 1}}, false)
	a.applyWatchResult(latest)
	if _, ok := a.songs[path]; ok || slices.Contains(a.paths, path) {
		t.Fatal("known rejected current version resurrected")
	}
	if !slices.Contains(a.paths, added) {
		t.Fatal("healthy explicit file lost")
	}
}
