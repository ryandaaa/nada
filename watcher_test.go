package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func watchedFixture(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(silentWAV19(t, "fixture"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func updateFixture(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte{0, 0})
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

func TestLibraryIndexIncremental20(t *testing.T) {
	root := t.TempDir()
	a := watchedFixture(t, root, "nested/a.wav")
	b := watchedFixture(t, root, "b.WAV")
	if err := os.WriteFile(filepath.Join(root, "not-music.txt"), []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	count := 0
	read := func(p string) track {
		count++
		return readTrack(p)
	}
	ctx := context.Background()
	index, first := updateLibraryIndex(ctx, root, nil, true, read)
	if first.err != nil || count != 2 || len(index) != 2 || !slices.Equal(first.paths, []string{b, a}) ||
		first.songs[a].Length != 2*time.Second || first.songs[b].Length != 2*time.Second {
		t.Fatalf("initial: reads=%d, index=%v, result=%+v", count, index, first)
	}
	index, same := updateLibraryIndex(ctx, root, index, false, read)
	if same.err != nil || same.changed() || count != 2 {
		t.Fatalf("unchanged decoded again: reads=%d result=%+v", count, same)
	}
	// App mutations to a published map never corrupt the signature cache.
	same.songs[a] = track{Title: "UI override"}
	updateFixture(t, a)
	c := watchedFixture(t, root, "new/nested/c.waV")
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	index, changed := updateLibraryIndex(ctx, root, index, false, read)
	if changed.err != nil || count != 4 || !slices.Equal(changed.updated, []string{a}) ||
		!slices.Equal(changed.added, []string{c}) || !slices.Equal(changed.removed, []string{b}) ||
		!slices.Equal(changed.paths, []string{a, c}) || changed.songs[a].Title != "a" {
		t.Fatalf("changes: reads=%d, result=%+v", count, changed)
	}
	_, forced := updateLibraryIndex(ctx, root, index, true, read)
	if forced.err != nil || count != 6 || forced.changed() {
		t.Fatalf("manual refresh should reread: reads=%d, result=%+v", count, forced)
	}
	// Unmounting a folder should not report that every song was deleted.
	gone, offline := updateLibraryIndex(ctx, filepath.Join(root, "unavailable"), index, false, read)
	if offline.err == nil || offline.changed() || len(gone) != 2 {
		t.Fatalf("offline root: result=%+v cache=%v", offline, gone)
	}
}

func TestLibraryIndexUnstableFile20(t *testing.T) {
	root := t.TempDir()
	a := watchedFixture(t, root, "copy.wav")
	ctx := context.Background()
	index, partial := updateLibraryIndex(ctx, root, nil, false, func(p string) track {
		tr := readTrack(p)
		updateFixture(t, p)
		return tr
	})
	if partial.err != nil || len(index) != 0 || partial.changed() {
		t.Fatalf("copy in progress should not appear yet: %+v", partial)
	}
	index, stable := updateLibraryIndex(ctx, root, index, false, readTrack)
	if stable.err != nil || len(index) != 1 || !slices.Equal(stable.added, []string{a}) {
		t.Fatalf("stable copy: %+v", stable)
	}
	updateFixture(t, a)
	index, unstable := updateLibraryIndex(ctx, root, index, false, func(p string) track {
		tr := readTrack(p)
		updateFixture(t, p)
		return tr
	})
	if unstable.err != nil || len(index) != 1 || unstable.changed() || len(unstable.songs) != 1 {
		t.Fatalf("existing entry should survive: %+v", unstable)
	}
	_, stable = updateLibraryIndex(ctx, root, index, false, readTrack)
	if stable.err != nil || !slices.Equal(stable.updated, []string{a}) {
		t.Fatalf("updated stable copy: %+v", stable)
	}
}

func TestLibraryIndexSymlinkRoot20(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "actual")
	a := watchedFixture(t, target, "nested/a.wav")
	other := watchedFixture(t, base, "elsewhere/b.wav")
	logical := filepath.Join(base, "logical")
	if err := os.Symlink(target, logical); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	if err := os.Symlink(other, filepath.Join(target, "linked.wav")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	var opened []string
	_, result := updateLibraryIndex(context.Background(), logical, nil, true, func(p string) track {
		opened = append(opened, p)
		return readTrack(p)
	})
	// The logical library key stays exactly as selected, but the actual read
	// uses the fully resolved target. macOS may expand /var to /private/var,
	// and Windows may expand an 8.3 short path in the temporary directory.
	resolvedA, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatal(err)
	}
	if result.err != nil || !slices.Equal(result.paths, []string{filepath.Join(logical, "nested/a.wav")}) ||
		!slices.Equal(opened, []string{resolvedA}) {
		t.Fatalf("symlink root should preserve logical path, skip nested links: %+v; opened=%v", result, opened)
	}
}

func nextWatchResult(t *testing.T, results <-chan libraryWatchResult) libraryWatchResult {
	t.Helper()
	select {
	case r := <-results:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not publish")
		return libraryWatchResult{}
	}
}

func assertWatchQuiet(t *testing.T, results <-chan libraryWatchResult, duration time.Duration) {
	t.Helper()
	select {
	case r := <-results:
		t.Fatalf("unexpected publication: %+v", r)
	case <-time.After(duration):
	}
}

func TestLibraryWatcherPolling20(t *testing.T) {
	root := t.TempDir()
	a := watchedFixture(t, root, "a.wav")
	interval := 20 * time.Millisecond
	results := make(chan libraryWatchResult, 20)
	var reads atomic.Int32
	w := makeLibraryWatcher(interval, func(p string) track {
		reads.Add(1)
		return readTrack(p)
	}, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.err != nil || first.automatic || first.generation != 1 || !slices.Equal(first.paths, []string{a}) {
		t.Fatalf("first scan: %+v", first)
	}
	assertWatchQuiet(t, results, 5*interval)
	if reads.Load() != 1 {
		t.Fatalf("unchanged polling decoded %d times", reads.Load())
	}
	b := watchedFixture(t, root, "nested/b.wav")
	added := nextWatchResult(t, results)
	if !added.automatic || added.err != nil || !slices.Equal(added.added, []string{b}) || len(added.paths) != 2 {
		t.Fatalf("automatic nested discovery: %+v", added)
	}
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	removed := nextWatchResult(t, results)
	if !removed.automatic || removed.err != nil || !slices.Equal(removed.removed, []string{a}) ||
		!slices.Equal(removed.paths, []string{b}) {
		t.Fatalf("automatic removal: %+v", removed)
	}
	w.submit(libraryWatchRequest{root: root, generation: 2, watch: false})
	disabled := nextWatchResult(t, results)
	if disabled.err != nil || disabled.automatic || disabled.generation != 2 {
		t.Fatalf("disabling watcher: %+v", disabled)
	}
	watchedFixture(t, root, "c.wav")
	assertWatchQuiet(t, results, 5*interval)
	w.close()
	select {
	case <-w.done:
	case <-time.After(time.Second):
		t.Fatal("worker did not shut down")
	}
}

func TestLibraryWatcherCoalesces20(t *testing.T) {
	aRoot, bRoot, cRoot := t.TempDir(), t.TempDir(), t.TempDir()
	a := watchedFixture(t, aRoot, "a.wav")
	watchedFixture(t, bRoot, "b.wav")
	c := watchedFixture(t, cRoot, "c.wav")
	results := make(chan libraryWatchResult, 5)
	opened := make(chan string, 5)
	release := make(chan struct{})
	var active atomic.Int32
	var overlapping atomic.Bool
	w := makeLibraryWatcher(time.Hour, func(p string) track {
		if active.Add(1) != 1 {
			overlapping.Store(true)
		}
		defer active.Add(-1)
		opened <- p
		if p == a {
			<-release
		}
		return readTrack(p)
	}, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: aRoot, generation: 1})
	select {
	case got := <-opened:
		if got != a {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first scan did not start")
	}
	w.submit(libraryWatchRequest{root: bRoot, generation: 2})
	w.submit(libraryWatchRequest{root: cRoot, generation: 3})
	close(release)
	got := nextWatchResult(t, results)
	if got.err != nil || got.root != cRoot || got.generation != 3 || !slices.Equal(got.paths, []string{c}) ||
		overlapping.Load() {
		t.Fatalf("stale/overlapping scan result: %+v overlap=%v", got, overlapping.Load())
	}
	if next := <-opened; next != c {
		t.Fatalf("pending superseded request was not coalesced: %v", next)
	}
	assertWatchQuiet(t, results, 50*time.Millisecond)
}

func TestLibraryWatcherRecovery20(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "music")
	path := watchedFixture(t, root, "a.wav")
	results := make(chan libraryWatchResult, 5)
	w := newLibraryWatcher(25*time.Millisecond, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.err != nil || !slices.Equal(first.paths, []string{path}) {
		t.Fatalf("initial: %+v", first)
	}
	offline := filepath.Join(parent, "offline")
	if err := os.Rename(root, offline); err != nil {
		t.Fatal(err)
	}
	failed := nextWatchResult(t, results)
	if !failed.automatic || failed.err == nil || failed.changed() {
		t.Fatalf("unavailable folder should not report mass removal: %+v", failed)
	}
	assertWatchQuiet(t, results, 100*time.Millisecond)
	if err := os.Rename(offline, root); err != nil {
		t.Fatal(err)
	}
	recovered := nextWatchResult(t, results)
	if recovered.err != nil || !recovered.automatic || recovered.changed() || !slices.Equal(recovered.paths, []string{path}) {
		t.Fatalf("recovery should publish retained library even if unchanged: %+v", recovered)
	}
}

func TestApplyWatchResult20(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	first := watchedFixture(t, root, "first.wav")
	second := watchedFixture(t, root, "second.wav")
	a := newApp(dir)
	a.Root = root
	a.generation = 7
	a.Last = first
	a.Position = time.Second
	a.Queue = []string{first, second, "tg:fixture"}
	a.paths = []string{first}
	a.songs[first] = readTrack(first)
	a.cached = true
	a.visibleKeys = slices.Clone(a.paths)
	a.scanning = true
	a.nav("Library")
	// Neither stale generations nor a different root may finish the
	// current scan or change the visible library.
	a.scanning = true
	a.applyWatchResult(libraryWatchResult{root: root, generation: 6, paths: []string{second}, songs: map[string]track{second: readTrack(second)}})
	a.applyWatchResult(libraryWatchResult{root: "other", generation: 7, paths: []string{second}, songs: map[string]track{second: readTrack(second)}})
	if !a.scanning || !slices.Equal(a.paths, []string{first}) || a.Last != first {
		t.Fatalf("stale result changed state: %+v", a.paths)
	}
	// An unmounted drive retains the exact state including queue and
	// current resume position. It must not prune by the empty result.
	a.applyWatchResult(libraryWatchResult{root: root, generation: 7, err: os.ErrNotExist})
	if a.scanning || !slices.Equal(a.paths, []string{first}) || a.Last != first ||
		a.Position != time.Second || !slices.Equal(a.Queue, []string{first, second, "tg:fixture"}) || a.msg == "" {
		t.Fatalf("offline state lost: paths=%v queue=%v current=%q position=%v", a.paths, a.Queue, a.Last, a.Position)
	}
	// Automatic recovery uses a complete raw snapshot, adds the newly
	// discovered track to visible rows/history, and clears the error.
	before := a.visible()
	if len(before) != 1 {
		t.Fatal(before)
	}
	a.applyWatchResult(libraryWatchResult{
		root: root, generation: 7, automatic: true,
		paths: []string{first, second}, songs: map[string]track{first: readTrack(first), second: readTrack(second)}, added: []string{second},
	})
	if a.msg != "" || a.scanning || !slices.Equal(a.visible(), []string{first, second}) ||
		a.Stats[second].FirstSeen.IsZero() || a.Last != first || a.Position != time.Second {
		t.Fatalf("recovery not reflected: paths=%v visible=%v current=%s position=%v msg=%s", a.paths, a.visible(), a.Last, a.Position, a.msg)
	}
	// A confirmed deletion, unlike a transient folder error, prunes the
	// removed local file from the queue, preserves unresolved Telegram
	// references, and clears the deleted current track.
	a.applyWatchResult(libraryWatchResult{
		root: root, generation: 7, automatic: true,
		paths: []string{second}, songs: map[string]track{second: readTrack(second)}, removed: []string{first},
	})
	if !slices.Equal(a.visible(), []string{second}) || !slices.Equal(a.Queue, []string{second, "tg:fixture"}) ||
		a.Last != "" || a.Position != 0 {
		t.Fatalf("confirmed removal: visible=%v queue=%v current=%s position=%v", a.visible(), a.Queue, a.Last, a.Position)
	}
	restored := newApp(dir)
	if !slices.Equal(restored.Queue, a.Queue) || restored.Last != "" || restored.Stats[second].FirstSeen.IsZero() {
		t.Fatal("watcher state not saved")
	}
}
