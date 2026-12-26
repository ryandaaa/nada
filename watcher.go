package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Polling is portable, avoids one OS watch per directory, and discovers
// nested files. We only open/decode audio files when their signature changes.
const libraryWatchInterval = 5 * time.Second

type libraryWatchRequest struct {
	cacheDir   string
	cold       bool
	root       string
	roots      []string
	protect    []string
	rebind     map[string]libraryRootIdentity
	generation int
	watch      bool
}

type libraryWatchResult struct {
	unsupported             int
	diagnostics             libraryScanDiagnostics
	lookupLocal             func(string) (indexedTrack, bool)
	root                    string
	roots                   []string
	rootStatuses            []libraryRootStatus
	generation              int
	paths                   []string
	songs                   map[string]track
	added, updated, removed []string
	automatic               bool
	err                     error
}

type indexedTrack struct {
	info  fs.FileInfo
	track track
}

type libraryIndex map[string]indexedTrack

func sameTrackFile(a, b fs.FileInfo) bool {
	return a != nil && b != nil && a.Size() == b.Size() &&
		a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode() &&
		os.SameFile(a, b)
}

func musicFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".wav", ".ogg", ".flac", ".aif", ".aiff", ".aifc", ".m4a":
		return true
	}
	return false
}

// updateLibraryIndex builds a fresh snapshot without mutating the published
// index. If a directory cannot be read, abort rather than treating every
// inaccessible track as deleted. Files that are being actively copied or
// replaced during parsing keep their previous index entry until a later poll.

func publishableTrack(path string, t track) bool {
	// A guessed title/extension is not a playable audio file. readTrack
	// sets Length only after the actual decoder reports valid frames.
	return musicFile(path) && t.Length > 0
}
func updateLibraryIndex(ctx context.Context, root string, prior libraryIndex, force bool, read func(string) track) (libraryIndex, libraryWatchResult) {
	return updateLibraryIndexLimited(ctx, root, prior, force, read, metadataIndexMaxEntries)
}
func updateLibraryIndexLimited(ctx context.Context, root string, prior libraryIndex, force bool, read func(string) track, maxCandidates int, expected ...libraryRootIdentity) (libraryIndex, libraryWatchResult) {
	result := libraryWatchResult{songs: map[string]track{}}
	next := libraryIndex{}
	if err := ctx.Err(); err != nil {
		result.err = err
		return prior, result
	}
	if root == "" {
		result.err = errors.New("no music folder selected")
		return prior, result
	}
	actualRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		result.err = err
		return prior, result
	}
	info, err := os.Stat(actualRoot)
	if err != nil {
		result.err = err
		return prior, result
	}
	if !info.IsDir() {
		result.err = fmt.Errorf("%s is not a directory", root)
		return prior, result
	}
	if len(expected) > 0 && !expected[0].sameLocation(libraryRootIdentity{resolved: actualRoot, signature: rootPhysicalSignature(actualRoot, info), info: info}) {
		result.err = errors.New("Music folder changed before scan")
		return prior, result
	}
	candidates := 0
	err = filepath.WalkDir(actualRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if !d.Type().IsRegular() || !libraryAudioCandidate(path) {
			return nil
		}
		candidates++
		if candidates > maxCandidates {
			return fmt.Errorf("Music folder exceeds the %d audio file limit", maxCandidates)
		}
		rel, err := filepath.Rel(actualRoot, path)
		if err != nil {
			return err
		}
		// Keep the logical path selected by the user, including when the
		// selected root itself is a symlink. Nested symlinks are not followed.
		key := filepath.Join(root, rel)
		before, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			if old, ok := prior[key]; ok {
				next[key] = old
			}
			return nil
		}
		if err != nil {
			return err
		}
		if !before.Mode().IsRegular() {
			return nil
		}
		old, known := prior[key]
		if known && !force && sameTrackFile(old.info, before) {
			next[key] = old
			return nil
		}
		var t track
		// Recognized-but-unsupported extensions are counted by name/stat;
		// never read their bytes and never guess their actual codec.
		if musicFile(path) {
			t = read(path)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		after, err := os.Lstat(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err != nil || !after.Mode().IsRegular() || !sameTrackFile(before, after) {
			if known {
				next[key] = old
			}
			return nil
		}
		next[key] = indexedTrack{after, t}
		if !known {
			result.added = append(result.added, key)
		} else if !sameTrackFile(old.info, after) || old.track != t {
			result.updated = append(result.updated, key)
		}
		return nil
	})
	if err != nil {
		return prior, libraryWatchResult{err: err}
	}
	// A removed/replaced root must not be mistaken for mass deletions.
	afterRoot, err := os.Stat(root)
	if err != nil {
		return prior, libraryWatchResult{err: err}
	}
	if !os.SameFile(info, afterRoot) {
		return prior, libraryWatchResult{err: errors.New("music folder changed during scan")}
	}
	for path, entry := range next {
		if !publishableTrack(path, entry.track) {
			result.unsupported++
			continue
		}
		result.paths = append(result.paths, path)
		result.songs[path] = entry.track
	}
	for path := range prior {
		if _, ok := next[path]; !ok {
			result.removed = append(result.removed, path)
		}
	}
	slices.Sort(result.paths)
	slices.Sort(result.added)
	slices.Sort(result.updated)
	slices.Sort(result.removed)
	return next, result
}

func (r libraryWatchResult) changed() bool {
	return len(r.added)+len(r.updated)+len(r.removed) > 0
}

// libraryWatcher has exactly one indexing worker. Requests replace pending
// requests and cancel scans already underway. A decode that cannot be
// interrupted is allowed to finish before the worker starts the next request.
type libraryWatcher struct {
	mu         sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	cancelScan context.CancelFunc
	wake, done chan struct{}
	request    libraryWatchRequest
	sequence   uint64
	interval   time.Duration
	read       func(string) track
	publish    func(libraryWatchResult)
}

func newLibraryWatcher(interval time.Duration, publish func(libraryWatchResult)) *libraryWatcher {
	return makeLibraryWatcher(interval, readTrack, publish)
}

func makeLibraryWatcher(interval time.Duration, read func(string) track, publish func(libraryWatchResult)) *libraryWatcher {
	if interval <= 0 {
		interval = libraryWatchInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &libraryWatcher{
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: make(chan struct{}),
		interval: interval, read: read, publish: publish,
	}
	go w.run()
	return w
}

func (w *libraryWatcher) submit(request libraryWatchRequest) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() != nil {
		return
	}
	request.roots = slices.Clone(request.roots)
	request.protect = slices.Clone(request.protect)
	request.rebind = maps.Clone(request.rebind)
	w.request = request
	w.sequence++
	if w.cancelScan != nil {
		w.cancelScan()
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// close cancels work without waiting for filesystem/decode calls. done
// closes when the background worker finishes; it never mutates app state.
func (w *libraryWatcher) close() {
	if w != nil {
		w.cancel()
	}
}

// Requests from older call sites may still specify only root. Normalize
// configured sources without checking availability; a missing volume is
// not a reason to silently drop the user's saved folder.
func (r libraryWatchRequest) configuredRoots() []string {
	if len(r.roots) == 0 {
		return normalizedLibraryRoots(r.root, nil)
	}
	return normalizedLibraryRoots(r.root, r.roots)
}

func aggregateLibraryIndexes(roots []string, indexes map[string]libraryIndex) libraryIndex {
	out := libraryIndex{}
	for _, root := range roots {
		for key, row := range indexes[root] {
			if _, exists := out[key]; !exists {
				out[key] = row
			}
		}
	}
	return out
}

func aggregateLibraryWatchResult(request libraryWatchRequest, roots []string, prior, next map[string]libraryIndex, statuses []libraryRootStatus, automatic bool) libraryWatchResult {
	result := libraryWatchResult{root: request.root, roots: slices.Clone(roots), rootStatuses: slices.Clone(statuses), generation: request.generation, automatic: automatic, songs: map[string]track{}}
	oldRoots := make([]string, 0, len(prior))
	for root := range prior {
		oldRoots = append(oldRoots, root)
	}
	slices.Sort(oldRoots)
	old := aggregateLibraryIndexes(oldRoots, prior)
	current := aggregateLibraryIndexes(roots, next)
	// Inspect the exact immutable per-root scan entry for an explicitly
	// opened path, even beyond the bounded diagnostics list. The worker
	// already retains these indexes; no extra rejected-path map is made.
	result.lookupLocal = func(key string) (indexedTrack, bool) {
		for _, root := range roots {
			if row, ok := next[root][key]; ok {
				return row, true
			}
		}
		return indexedTrack{}, false
	}
	for key, row := range current {
		if publishableTrack(key, row.track) {
			result.paths = append(result.paths, key)
			result.songs[key] = row.track
		}
		if previous, ok := old[key]; !ok {
			result.added = append(result.added, key)
		} else if previous.track != row.track || ((previous.info != nil || row.info != nil) && !sameTrackFile(previous.info, row.info)) {
			result.updated = append(result.updated, key)
		}
	}
	for key := range old {
		if _, ok := current[key]; !ok {
			result.removed = append(result.removed, key)
		}
	}
	result.diagnostics = collectLibraryScanDiagnostics(roots, next, statuses, libraryDiagnosticLimit)
	result.unsupported = result.diagnostics.Total
	slices.Sort(result.paths)
	slices.Sort(result.added)
	slices.Sort(result.updated)
	slices.Sort(result.removed)
	available := slices.ContainsFunc(statuses, func(s libraryRootStatus) bool { return s.Available })
	if !available {
		if len(statuses) == 0 {
			result.err = errors.New("no music folder selected")
		} else {
			result.err = errors.New(statuses[0].Error)
		}
	}
	return result
}

// Scan roots serially inside the existing single worker. A broken mount or
// alias affects only that source. Last valid snapshots are immutable and
// retained until a valid scan or an explicit physical-location confirmation.
func (w *libraryWatcher) scanRoots(ctx context.Context, request libraryWatchRequest, roots []string, prior map[string]libraryIndex, priorIdentity map[string]libraryRootIdentity, force bool) (map[string]libraryIndex, map[string]libraryRootIdentity, []libraryRootStatus, map[string]bool) {
	next := make(map[string]libraryIndex, len(roots))
	identities := make(map[string]libraryRootIdentity, len(roots))
	statuses := make([]libraryRootStatus, 0, len(roots))
	changed := map[string]bool{}
	resolvedRoots := make([]libraryRootIdentity, 0, len(roots))
	// Resolve all current candidates once. A proposed replacement must not
	// take over a healthy source that appears later in the configured order.
	currentRoots := make(map[string]libraryRootIdentity, len(roots))
	currentErrors := make(map[string]error, len(roots))
	for _, root := range roots {
		if ctx.Err() != nil {
			break
		}
		currentRoots[root], currentErrors[root] = currentLibraryRootIdentity(root)
	}
	for _, root := range roots {
		if ctx.Err() != nil {
			break
		}
		previous, known := prior[root]
		trusted := priorIdentity[root]
		var disk metadataIndexDisk
		var haveDisk bool
		if !known && request.cacheDir != "" {
			if saved, e := loadRootLibraryIndexDisk(request.cacheDir, root); e == nil {
				disk, haveDisk = saved, true
				trusted = disk.identity()
			}
		}
		identities[root] = trusted
		current, rootErr := currentRoots[root], currentErrors[root]
		identityChanged := false
		approved, requested := request.rebind[root]
		accept := requested && approved.resolved != "" && approved.sameLocation(current) && current.resolved != ""
		if rootErr == nil {
			// A rejected retarget must not reserve another source's location.
			// Conflicting replacement confirmations are also forbidden.
			mismatch := !trusted.sameLocation(current)
			if mismatch {
				for _, otherRoot := range roots {
					if otherRoot == root || currentErrors[otherRoot] != nil {
						continue
					}
					other := currentRoots[otherRoot]
					if rootsOverlap(current.resolved, other.resolved) || os.SameFile(current.info, other.info) {
						rootErr = errors.New("Music folder overlaps another configured location")
						break
					}
				}
				if rootErr == nil && !accept {
					identityChanged = true
					rootErr = errors.New("Music folder now points to a different location. Reconnect the original or confirm the new location.")
				}
			}
		}
		if rootErr == nil {
			for _, other := range resolvedRoots {
				if rootsOverlap(current.resolved, other.resolved) || os.SameFile(current.info, other.info) {
					rootErr = errors.New("Music folder overlaps another configured location")
					break
				}
			}
			if rootErr == nil {
				resolvedRoots = append(resolvedRoots, current)
			}
		}
		if rootErr == nil {
			if haveDisk && !accept {
				previous, _ = disk.index(root, false)
			}
			scanned, r := updateLibraryIndexLimited(ctx, root, previous, force || accept, w.read, metadataIndexMaxEntries, current)
			if r.err == nil {
				fresh, e := currentLibraryRootIdentity(root)
				if e != nil || !current.sameLocation(fresh) {
					rootErr = errors.New("Music folder changed during scan")
				} else if !accept && trusted.info == nil && trusted.signature == "" && len(scanned) == 0 &&
					((haveDisk && len(disk.Entries) > 0) || len(previous) > 0 || slices.Contains(request.protect, root)) {
					// Legacy caches lack a physical fingerprint. A formerly
					// populated folder now empty may be an unmounted disk.
					// Without proof, keep references until explicit acceptance.
					identityChanged = true
					rootErr = errors.New("Music folder is unexpectedly empty. Reconnect the original or confirm the empty location.")
				} else {
					next[root] = scanned
					identities[root] = current
					statuses = append(statuses, libraryRootStatus{Root: root, Available: true, Tracks: len(r.paths), Unsupported: r.unsupported, TrustedResolved: fresh.resolved, TrustedSignature: fresh.signature})
					changed[root] = r.changed() || !known || accept
					continue
				}
			} else {
				rootErr = r.err
			}
		}
		// A first cold scan of an unmounted disk can show the last saved
		// metadata; nil FileInfo means later reads must revalidate.
		if haveDisk {
			if offline, e := disk.index(root, true); e == nil {
				previous = offline
			}
		}
		if previous == nil {
			previous = libraryIndex{}
		}
		next[root] = previous
		status := libraryRootStatus{Root: root, IdentityChanged: identityChanged, Error: rootErr.Error(), TrustedResolved: trusted.resolved, TrustedSignature: trusted.signature}
		for key, row := range previous {
			if publishableTrack(key, row.track) {
				status.Tracks++
			}
			// Unavailable roots retain playable metadata but do not claim
			// a current skipped-file count.
		}
		statuses = append(statuses, status)
	}
	return next, identities, statuses, changed
}

func libraryWatchNeedsPublish(manual bool, statuses, last []libraryRootStatus, changed map[string]bool) bool {
	if manual || !slices.Equal(statuses, last) {
		return true
	}
	for _, v := range changed {
		if v {
			return true
		}
	}
	return false
}

func (w *libraryWatcher) run() {
	defer close(w.done)
	timer := time.NewTimer(w.interval)
	defer timer.Stop()
	var seq uint64
	var prior map[string]libraryIndex
	var priorIdentity map[string]libraryRootIdentity
	var lastStatuses []libraryRootStatus
	for {
		timerFired := false
		select {
		case <-w.ctx.Done():
			return
		case <-w.wake:
		case <-timer.C:
			timerFired = true
		}
		w.mu.Lock()
		request, requested := w.request, w.sequence
		manual := requested != seq
		if requested == 0 || (!manual && (!timerFired || !request.watch)) {
			w.mu.Unlock()
			if timerFired {
				timer.Reset(w.interval)
			}
			continue
		}
		scanCtx, cancel := context.WithCancel(w.ctx)
		w.cancelScan = cancel
		w.mu.Unlock()

		roots := request.configuredRoots()
		// A replacement confirmation is one-shot, tied to its exact captured
		// identity. Automatic polls never reuse a previous acceptance.
		if !manual {
			request.rebind = nil
		}
		next, identities, statuses, changed := w.scanRoots(scanCtx, request, roots, prior, priorIdentity, manual && !request.cold)

		w.mu.Lock()
		current := scanCtx.Err() == nil && w.sequence == requested
		w.cancelScan = nil
		cancel()
		w.mu.Unlock()
		if !current {
			continue
		}
		seq = requested

		if request.cacheDir != "" {
			for _, status := range statuses {
				if status.Available && (manual || changed[status.Root]) {
					_ = saveRootLibraryIndexCache(request.cacheDir, status.Root, next[status.Root], identities[status.Root])
				}
			}
			// Only remove app-owned metadata cache for explicitly removed
			// folders, never any file under a selected music root.
			for root := range prior {
				if _, stillConfigured := next[root]; !stillConfigured {
					removeRootLibraryIndexCache(request.cacheDir, root)
				}
			}
		}
		if libraryWatchNeedsPublish(manual, statuses, lastStatuses, changed) {
			// Don't construct two full aggregate indexes on every unchanged
			// background poll. Only a real update needs a published snapshot.
			w.publish(aggregateLibraryWatchResult(request, roots, prior, next, statuses, !manual))
		}
		prior = next
		priorIdentity = identities
		lastStatuses = slices.Clone(statuses)
		timer.Reset(w.interval)
	}
}
