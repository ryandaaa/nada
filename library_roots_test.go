package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func rootStatusFor(t *testing.T, r libraryWatchResult, root string) libraryRootStatus {
	t.Helper()
	for _, s := range r.rootStatuses {
		if s.Root == root {
			return s
		}
	}
	t.Fatalf("missing root %q in %+v", root, r.rootStatuses)
	return libraryRootStatus{}
}

func TestMultipleLibraryRootsConfiguration33(t *testing.T) {
	a := newApp("")
	base := t.TempDir()
	r1, r2 := filepath.Join(base, "main"), filepath.Join(base, "archive")
	song := watchedFixture(t, r1, "a.wav")
	loose := watchedFixture(t, r1, "explicit.wav")
	watchedFixture(t, r2, "b.wav")
	if changed, e := a.configureLibraryRoot(r1); e != nil || !changed {
		t.Fatal(changed, e)
	}
	if changed, e := a.configureLibraryRoot(r2); e != nil || !changed {
		t.Fatal(changed, e)
	}
	if changed, e := a.configureLibraryRoot(r1); e != nil || changed {
		t.Fatal("duplicate", changed, e)
	}
	child := filepath.Join(r1, "nested")
	if e := os.Mkdir(child, 0700); e != nil {
		t.Fatal(e)
	}
	for _, root := range []string{base, child, song} {
		if changed, e := a.configureLibraryRoot(root); e == nil || changed {
			t.Fatalf("invalid root admitted %s %v %v", root, changed, e)
		}
	}
	alias := filepath.Join(base, "alias")
	if e := os.Symlink(r2, alias); e == nil {
		if changed, e := a.configureLibraryRoot(alias); e == nil || changed {
			t.Fatal("resolved alias admitted", changed, e)
		}
	}
	if got := a.activeLibraryRoots(); !slices.Equal(got, []string{r1, r2}) {
		t.Fatal(got)
	}
	if a.libraryRootForPath(song) != r1 || a.libraryRootForPath(base) != "" {
		t.Fatal("membership")
	}
	a.explicitTracks = map[string]track{song: {Title: "Regular"}, loose: {Title: "Loose"}}
	a.LooseFiles = []string{loose}
	if !a.removeConfiguredLibraryRoot(r1) || a.Root != r2 || len(a.AdditionalRoots) != 0 || a.removeConfiguredLibraryRoot(r2) {
		t.Fatalf("primary promotion / last guard failed: %s %v", a.Root, a.AdditionalRoots)
	}
	if _, ok := a.explicitTracks[song]; ok {
		t.Fatal("removed root track retained explicitly")
	}
	if _, ok := a.explicitTracks[loose]; !ok {
		t.Fatal("explicit loose track lost")
	}
	if _, e := os.Stat(song); e != nil {
		t.Fatal("media changed", e)
	}
	for i := 0; i < maxLibraryRoots-1; i++ {
		p := filepath.Join(base, "folder-"+string(rune('A'+i)))
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
		if changed, e := a.configureLibraryRoot(p); e != nil || !changed {
			t.Fatal(changed, e)
		}
	}
	over := filepath.Join(base, "over")
	if e := os.Mkdir(over, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := a.configureLibraryRoot(over); e == nil || len(a.activeLibraryRoots()) != maxLibraryRoots {
		t.Fatal("root cap ignored", e)
	}
	cp := cloneSettings(a.settings)
	a.AdditionalRoots[0] = "mutated"
	if cp.AdditionalRoots[0] == "mutated" {
		t.Fatal("async settings snapshot aliases roots")
	}
}

func TestMultipleLibraryRootsPolling33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	ra, rb := filepath.Join(base, "a"), filepath.Join(base, "b")
	pa, pb := watchedFixture(t, ra, "a.wav"), watchedFixture(t, rb, "b.wav")
	results := make(chan libraryWatchResult, 16)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, rb}, cacheDir: cache, cold: true, generation: 1, watch: true})
	initial := nextWatchResult(t, results)
	if initial.err != nil || len(initial.paths) != 2 || reads.Load() != 2 || !rootStatusFor(t, initial, ra).Available || !rootStatusFor(t, initial, rb).Available {
		t.Fatalf("initial %+v reads=%d", initial, reads.Load())
	}
	if _, e := os.Stat(rootLibraryIndexCachePath(cache, ra)); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(rootLibraryIndexCachePath(cache, rb)); e != nil {
		t.Fatal(e)
	}
	offline := filepath.Join(base, "offline")
	if e := os.Rename(ra, offline); e != nil {
		t.Fatal(e)
	}
	failed := nextWatchResult(t, results)
	if failed.err != nil || failed.changed() || rootStatusFor(t, failed, ra).Available || !rootStatusFor(t, failed, rb).Available || len(failed.paths) != 2 {
		t.Fatalf("partial failure %+v", failed)
	}
	pc := watchedFixture(t, rb, "nested/c.wav")
	added := nextWatchResult(t, results)
	if !slices.Equal(added.added, []string{pc}) || len(added.paths) != 3 || rootStatusFor(t, added, ra).Available || reads.Load() != 3 {
		t.Fatalf("available source progress %+v reads=%d", added, reads.Load())
	}
	if e := os.Rename(offline, ra); e != nil {
		t.Fatal(e)
	}
	recovered := nextWatchResult(t, results)
	if recovered.err != nil || !rootStatusFor(t, recovered, ra).Available || len(recovered.paths) != 3 {
		t.Fatalf("recovery %+v", recovered)
	}
	w.submit(libraryWatchRequest{root: rb, roots: []string{rb}, cacheDir: cache, cold: true, generation: 2, watch: true})
	removed := nextWatchResult(t, results)
	if removed.err != nil || removed.generation != 2 || !slices.Equal(removed.removed, []string{pa}) || !slices.Equal(removed.paths, []string{pb, pc}) {
		t.Fatalf("explicit removal %+v", removed)
	}
	if _, e := os.Stat(pa); e != nil {
		t.Fatal("media deleted", e)
	}
	if _, e := os.Stat(rootLibraryIndexCachePath(cache, ra)); !os.IsNotExist(e) {
		t.Fatal("removed root cache not pruned", e)
	}
	assertWatchQuiet(t, results, 70*time.Millisecond)
}

func TestMultipleLibraryRootsOfflineCold33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	ra, rb := filepath.Join(base, "a"), filepath.Join(base, "b")
	pa, pb := watchedFixture(t, ra, "a.wav"), watchedFixture(t, rb, "b.wav")
	for _, root := range []string{ra, rb} {
		idx, r := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
		if r.err != nil {
			t.Fatal(r.err)
		}
		if root == ra {
			// Migration path from the original single-root cache.
			if e := saveLibraryIndexCache(cache, root, idx); e != nil {
				t.Fatal(e)
			}
		} else if e := saveRootLibraryIndexCache(cache, root, idx); e != nil {
			t.Fatal(e)
		}
	}
	offline := filepath.Join(base, "offline")
	if e := os.Rename(ra, offline); e != nil {
		t.Fatal(e)
	}
	cached, e := loadRootLibraryIndexCache(cache, ra, true)
	if e != nil || len(cached) != 1 || cached[pa].info != nil || cached[pa].track.Title != "a" {
		t.Fatalf("cold offline metadata %+v %v", cached, e)
	}
	results := make(chan libraryWatchResult, 16)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, rb}, cacheDir: cache, cold: true, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.err != nil || rootStatusFor(t, first, ra).Available || rootStatusFor(t, first, ra).Tracks != 1 || !rootStatusFor(t, first, rb).Available || len(first.paths) != 2 || reads.Load() != 0 {
		t.Fatalf("offline cold %+v reads=%d", first, reads.Load())
	}
	a := newApp("")
	a.Root = ra
	a.AdditionalRoots = []string{rb}
	a.generation = 1
	missing := filepath.Join(ra, "not-cached.wav")
	a.Queue = []string{pa, missing, pb, filepath.Join(base, "outside.wav")}
	a.Last = missing
	a.Position = time.Second
	a.applyWatchResult(first)
	if !slices.Equal(a.Queue, []string{pa, missing, pb}) || a.Last != missing || a.Position != time.Second || a.queueTrackAvailable(pa) || !a.queueTrackAvailable(pb) {
		t.Fatalf("cold refs lost queue=%v last=%q pos=%v", a.Queue, a.Last, a.Position)
	}
	if a.start(pa) || a.player != nil || a.pendingPlayback != nil {
		t.Fatal("offline cached metadata played")
	}
	a.toggle()
	if a.player != nil || a.Last != missing || a.Position != time.Second {
		t.Fatal("offline resume silently switched tracks")
	}
	if e := os.Rename(offline, ra); e != nil {
		t.Fatal(e)
	}
	recovered := nextWatchResult(t, results)
	if !rootStatusFor(t, recovered, ra).Available || reads.Load() != 1 {
		t.Fatalf("recovered %+v reads=%d", recovered, reads.Load())
	}
	a.applyWatchResult(recovered)
	if !slices.Equal(a.Queue, []string{pa, pb}) || a.Last != "" || !a.queueTrackAvailable(pa) {
		t.Fatalf("confirmed missing not pruned queue=%v last=%q", a.Queue, a.Last)
	}
	// Delayed result from the prior configuration is ignored.
	a.AdditionalRoots = nil
	a.generation = 2
	a.applyWatchResult(first)
	if len(a.paths) != 2 || a.generation != 2 {
		t.Fatal("stale result applied")
	}
}

func TestMultipleLibraryRootsAliasRetarget33(t *testing.T) {
	base := t.TempDir()
	ra, target, link := filepath.Join(base, "a"), filepath.Join(base, "target"), filepath.Join(base, "link")
	pa := watchedFixture(t, ra, "a.wav")
	watchedFixture(t, target, "b.wav")
	if e := os.Symlink(target, link); e != nil {
		t.Skip(e)
	}
	pb := filepath.Join(link, "b.wav")
	results := make(chan libraryWatchResult, 8)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, link}, generation: 1, watch: true})
	initial := nextWatchResult(t, results)
	if initial.err != nil || reads.Load() != 2 || len(initial.paths) != 2 {
		t.Fatalf("initial %+v", initial)
	}
	if e := os.Remove(link); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(ra, link); e != nil {
		t.Fatal(e)
	}
	collided := waitRootResult33(t, results, link, func(s libraryRootStatus) bool { return strings.Contains(s.Error, "overlaps") })
	if collided.err != nil || rootStatusFor(t, collided, link).Available || !rootStatusFor(t, collided, ra).Available || reads.Load() != 2 || len(collided.paths) != 2 {
		t.Fatalf("alias collision %+v reads=%d", collided, reads.Load())
	}
	a := newApp("")
	a.Root = ra
	a.AdditionalRoots = []string{link}
	a.generation = 1
	a.applyWatchResult(collided)
	if a.queueTrackAvailable(pb) || !a.queueTrackAvailable(pa) || a.start(pb) {
		t.Fatal("offline alias playable")
	}
}

func TestMultipleLibraryRootsCancellation33(t *testing.T) {
	base := t.TempDir()
	ra, rb, rc := filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "c")
	pa := watchedFixture(t, ra, "a.wav")
	watchedFixture(t, rb, "b.wav")
	pc := watchedFixture(t, rc, "c.wav")
	started := make(chan string, 4)
	release := make(chan struct{})
	results := make(chan libraryWatchResult, 8)
	w := makeLibraryWatcher(time.Hour, func(p string) track {
		started <- p
		if p == pa {
			<-release
		}
		return readTrack(p)
	}, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, rb}, generation: 1})
	select {
	case got := <-started:
		if got != pa {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scan did not start")
	}
	w.submit(libraryWatchRequest{root: rc, roots: []string{rc}, generation: 2})
	close(release)
	got := nextWatchResult(t, results)
	if got.err != nil || got.generation != 2 || !slices.Equal(got.paths, []string{pc}) || len(got.rootStatuses) != 1 {
		t.Fatalf("stale result %+v", got)
	}
	if next := <-started; next != pc {
		t.Fatal("canceled second root still opened", next)
	}
	assertWatchQuiet(t, results, 50*time.Millisecond)
}

func waitRootResult33(t *testing.T, ch <-chan libraryWatchResult, root string, want func(libraryRootStatus) bool) libraryWatchResult {
	t.Helper()
	timeout := time.After(4 * time.Second)
	for {
		select {
		case r := <-ch:
			for _, s := range r.rootStatuses {
				if s.Root == root && want(s) {
					return r
				}
			}
		case <-timeout:
			t.Fatal("expected root status did not arrive")
		}
	}
}

func TestMultipleLibraryRootsMountIdentity33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	ra, rb := filepath.Join(base, "disk"), filepath.Join(base, "other")
	pa, pb := watchedFixture(t, ra, "a.wav"), watchedFixture(t, rb, "b.wav")
	results := make(chan libraryWatchResult, 16)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, rb}, cacheDir: cache, cold: true, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.err != nil || len(first.paths) != 2 {
		t.Fatal(first)
	}
	trusted, e := loadRootLibraryIndexDisk(cache, ra)
	if e != nil {
		t.Fatal(e)
	}
	gone := filepath.Join(base, "detached")
	if e = os.Rename(ra, gone); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(ra, 0700); e != nil {
		t.Fatal(e)
	}
	changed := waitRootResult33(t, results, ra, func(s libraryRootStatus) bool { return s.IdentityChanged })
	if changed.err != nil || changed.changed() || rootStatusFor(t, changed, ra).Tracks != 1 || !rootStatusFor(t, changed, rb).Available || !slices.Equal(changed.paths, []string{pa, pb}) || reads.Load() != 2 {
		t.Fatalf("empty mountpoint treated as deletion %+v reads=%d", changed, reads.Load())
	}
	still, e := loadRootLibraryIndexDisk(cache, ra)
	if e != nil || still.RootIdentity != trusted.RootIdentity || len(still.Entries) != 1 {
		t.Fatalf("trusted cache overwritten: %+v %v", still, e)
	}
	w.submit(libraryWatchRequest{root: ra, roots: []string{ra, rb}, cacheDir: cache, generation: 2, watch: true})
	refreshed := nextWatchResult(t, results)
	if refreshed.generation != 2 || !rootStatusFor(t, refreshed, ra).IdentityChanged || !slices.Contains(refreshed.paths, pa) {
		t.Fatalf("ordinary refresh accepted replacement %+v", refreshed)
	}
	if e = os.Rename(ra, filepath.Join(base, "empty-mountpoint")); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(gone, ra); e != nil {
		t.Fatal(e)
	}
	restored := waitRootResult33(t, results, ra, func(s libraryRootStatus) bool { return s.Available })
	if restored.err != nil || !slices.Equal(restored.paths, []string{pa, pb}) {
		t.Fatalf("original volume did not recover %+v", restored)
	}
}

func TestMultipleLibraryRootsColdMountIdentity33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	root := filepath.Join(base, "disk")
	path := watchedFixture(t, root, "a.wav")
	idx, r := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if e := saveRootLibraryIndexCache(cache, root, idx); e != nil {
		t.Fatal(e)
	}
	saved, e := loadRootLibraryIndexDisk(cache, root)
	if e != nil || saved.RootIdentity == "" {
		t.Skipf("filesystem physical signature unavailable %v", e)
	}
	offline := filepath.Join(base, "detached")
	if e = os.Rename(root, offline); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	results := make(chan libraryWatchResult, 16)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, cold: true, generation: 1, watch: true})
	first := nextWatchResult(t, results)
	if first.err == nil || !rootStatusFor(t, first, root).IdentityChanged || !slices.Equal(first.paths, []string{path}) || reads.Load() != 0 {
		t.Fatalf("cold empty mountpoint %+v reads=%d", first, reads.Load())
	}
	a := newApp("")
	a.Root = root
	a.generation = 1
	a.Last = path
	a.Position = time.Second
	a.Queue = []string{path}
	a.applyWatchResult(first)
	if a.Last != path || a.Position != time.Second || !slices.Equal(a.Queue, []string{path}) || a.queueTrackAvailable(path) {
		t.Fatal("cold refs not preserved", a.Last, a.Queue)
	}
	if e = os.Rename(root, filepath.Join(base, "empty")); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(offline, root); e != nil {
		t.Fatal(e)
	}
	restored := waitRootResult33(t, results, root, func(s libraryRootStatus) bool { return s.Available })
	if restored.err != nil || reads.Load() != 1 || !slices.Equal(restored.paths, []string{path}) {
		t.Fatalf("restore %+v reads=%d", restored, reads.Load())
	}
}

func TestMultipleLibraryRootsExactRebind33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	root := filepath.Join(base, "disk")
	oldPath := watchedFixture(t, root, "a.wav")
	results := make(chan libraryWatchResult, 16)
	var reads atomic.Int32
	w := makeLibraryWatcher(25*time.Millisecond, func(p string) track { reads.Add(1); return readTrack(p) }, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, cold: true, generation: 1, watch: true})
	_ = nextWatchResult(t, results)
	detached := filepath.Join(base, "original")
	if e := os.Rename(root, detached); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	_ = waitRootResult33(t, results, root, func(s libraryRootStatus) bool { return s.IdentityChanged })
	approved, e := currentLibraryRootIdentity(root)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(root, filepath.Join(base, "first-replacement")); e != nil {
		t.Fatal(e)
	}
	newPath := watchedFixture(t, root, "new.wav")
	// The captured confirmation is stale; a third physical location must
	// never be accepted just because it has the same logical path.
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, cold: true, generation: 2, watch: true, rebind: map[string]libraryRootIdentity{root: approved}})
	stale := waitGenerationResult33(t, results, 2)
	if stale.generation != 2 || !rootStatusFor(t, stale, root).IdentityChanged || !slices.Equal(stale.paths, []string{oldPath}) || reads.Load() != 1 {
		t.Fatalf("stale confirmation accepted %+v reads=%d", stale, reads.Load())
	}
	newIdentity, e := currentLibraryRootIdentity(root)
	if e != nil {
		t.Fatal(e)
	}
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, cold: true, generation: 3, watch: true, rebind: map[string]libraryRootIdentity{root: newIdentity}})
	accepted := waitGenerationResult33(t, results, 3)
	if accepted.err != nil || !rootStatusFor(t, accepted, root).Available || !slices.Equal(accepted.paths, []string{newPath}) || !slices.Equal(accepted.removed, []string{oldPath}) || reads.Load() != 2 {
		t.Fatalf("explicit replacement failed %+v reads=%d", accepted, reads.Load())
	}
	if _, e = os.Stat(filepath.Join(detached, "a.wav")); e != nil {
		t.Fatal("original media deleted", e)
	}
	disk, e := loadRootLibraryIndexDisk(cache, root)
	if e != nil || !disk.identity().sameLocation(newIdentity) || len(disk.Entries) != 1 {
		t.Fatalf("new cache not rebound %+v %v", disk, e)
	}
}

func TestMultipleLibraryRootsLegacyEmptyProtection33(t *testing.T) {
	base, cache := t.TempDir(), t.TempDir()
	root := filepath.Join(base, "disk")
	path := watchedFixture(t, root, "a.wav")
	idx, r := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if e := saveLibraryIndexCache(cache, root, idx); e != nil {
		t.Fatal(e)
	}
	legacy, e := loadRootLibraryIndexDisk(cache, root)
	if e != nil {
		t.Fatal(e)
	}
	legacy.RootIdentity = ""
	data, e := json.Marshal(legacy)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(cache, metadataIndexFilename), data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(root, filepath.Join(base, "detached")); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	results := make(chan libraryWatchResult, 8)
	w := newLibraryWatcher(time.Hour, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, cold: true, generation: 1})
	initial := nextWatchResult(t, results)
	if !rootStatusFor(t, initial, root).IdentityChanged || !slices.Equal(initial.paths, []string{path}) {
		t.Fatalf("legacy empty cache discarded %+v", initial)
	}
	w.submit(libraryWatchRequest{root: root, cacheDir: cache, generation: 2})
	if r := nextWatchResult(t, results); !rootStatusFor(t, r, root).IdentityChanged || !slices.Equal(r.paths, []string{path}) {
		t.Fatalf("legacy retry discarded %+v", r)
	}
	// Even a missing cache cannot justify pruning cold saved queue refs.
	uncached := filepath.Join(base, "missing-cache")
	if e = os.Mkdir(uncached, 0700); e != nil {
		t.Fatal(e)
	}
	w.submit(libraryWatchRequest{root: uncached, protect: []string{uncached}, cold: true, generation: 3})
	if r := nextWatchResult(t, results); !rootStatusFor(t, r, uncached).IdentityChanged || len(r.paths) != 0 {
		t.Fatalf("empty no-cache root wrongly accepted %+v", r)
	}
}

func TestMultipleLibraryRootsCandidateCap33(t *testing.T) {
	root := t.TempDir()
	a := watchedFixture(t, root, "a.wav")
	prior, r := updateLibraryIndexLimited(context.Background(), root, nil, false, readTrack, 2)
	if r.err != nil || len(prior) != 1 {
		t.Fatal(r)
	}
	watchedFixture(t, root, "b.wav")
	watchedFixture(t, root, "c.wav")
	next, r := updateLibraryIndexLimited(context.Background(), root, prior, false, readTrack, 2)
	if r.err == nil || r.changed() || len(next) != 1 || next[a].track != prior[a].track {
		t.Fatalf("cap truncated index %+v %v", r, next)
	}
}

func TestMultipleLibraryRootsPrimaryAliasDoesNotDisableHealthy33(t *testing.T) {
	base := t.TempDir()
	target, secondary, primary := filepath.Join(base, "old"), filepath.Join(base, "healthy"), filepath.Join(base, "link")
	watchedFixture(t, target, "a.wav")
	b := watchedFixture(t, secondary, "b.wav")
	if e := os.Symlink(target, primary); e != nil {
		t.Skip(e)
	}
	results := make(chan libraryWatchResult, 8)
	w := newLibraryWatcher(25*time.Millisecond, func(r libraryWatchResult) { results <- r })
	defer w.close()
	w.submit(libraryWatchRequest{root: primary, roots: []string{primary, secondary}, generation: 1, watch: true})
	if r := nextWatchResult(t, results); r.err != nil || len(r.paths) != 2 {
		t.Fatal(r)
	}
	if e := os.Remove(primary); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(secondary, primary); e != nil {
		t.Fatal(e)
	}
	blocked := waitRootResult33(t, results, primary, func(s libraryRootStatus) bool { return strings.Contains(s.Error, "overlaps") })
	if rootStatusFor(t, blocked, primary).Available || !rootStatusFor(t, blocked, secondary).Available || !slices.Contains(blocked.paths, b) {
		t.Fatalf("retarget disabled healthy root %+v", blocked)
	}
}

func waitGenerationResult33(t *testing.T, ch <-chan libraryWatchResult, want int) libraryWatchResult {
	t.Helper()
	timeout := time.After(4 * time.Second)
	for {
		select {
		case r := <-ch:
			if r.generation == want {
				return r
			}
		case <-timeout:
			t.Fatal("expected generation did not arrive")
		}
	}
}

// Benchmark only aggregate materialization and the actual unchanged-poll
// publish gate. No filesystem scans, media reads or synthetic UI metrics.
func BenchmarkMultipleLibraryRootsAggregate33(b *testing.B) {
	const n = 50000
	roots := []string{"/fixture/a", "/fixture/b", "/fixture/c", "/fixture/d"}
	indexes := map[string]libraryIndex{}
	statuses := make([]libraryRootStatus, 0, len(roots))
	changed := map[string]bool{}
	for _, root := range roots {
		index := make(libraryIndex, n/len(roots))
		for i := 0; i < n/len(roots); i++ {
			key := filepath.Join(root, fmt.Sprintf("track-%06d.wav", i))
			index[key] = indexedTrack{track: track{Title: fmt.Sprintf("Fictional recording %06d", i), Length: time.Second}}
		}
		indexes[root] = index
		statuses = append(statuses, libraryRootStatus{Root: root, Available: true, Tracks: len(index)})
		changed[root] = false
	}
	request := libraryWatchRequest{root: roots[0], roots: roots, generation: 1}
	b.Run("materialize-unchanged", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			r := aggregateLibraryWatchResult(request, roots, indexes, indexes, statuses, true)
			if r.changed() || len(r.paths) != n {
				b.Fatal("unexpected aggregate")
			}
		}
	})
	b.Run("actual-idle-publish-gate", func(b *testing.B) {
		last := slices.Clone(statuses)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if libraryWatchNeedsPublish(false, statuses, last, changed) {
				b.Fatal("unexpected publish")
			}
		}
	})
}
