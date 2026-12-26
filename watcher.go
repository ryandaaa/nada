package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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
	generation int
	watch      bool
}

type libraryWatchResult struct {
	unsupported             int
	root                    string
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
	switch strings.ToLower(filepath.Ext(path)) {
	case ".aif", ".aiff", ".aifc", ".m4a":
		return t.Length > 0
	default:
		return true
	}
}
func updateLibraryIndex(ctx context.Context, root string, prior libraryIndex, force bool, read func(string) track) (libraryIndex, libraryWatchResult) {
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
	err = filepath.WalkDir(actualRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if !d.Type().IsRegular() || !musicFile(path) {
			return nil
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
		t := read(path)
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

func (w *libraryWatcher) run() {
	defer close(w.done)
	timer := time.NewTimer(w.interval)
	defer timer.Stop()
	var seq uint64
	var root, lastError string
	var prior libraryIndex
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
		if request.root != root {
			root, prior, lastError = request.root, nil, ""
			if request.cold && request.cacheDir != "" {
				if saved, e := loadLibraryIndexCache(request.cacheDir, root); e == nil {
					prior = saved
				}
			}
		}
		next, result := updateLibraryIndex(scanCtx, root, prior, manual && !request.cold, w.read)
		result.root = request.root
		result.generation = request.generation
		result.automatic = !manual
		w.mu.Lock()
		current := scanCtx.Err() == nil && w.sequence == requested
		w.cancelScan = nil
		cancel()
		w.mu.Unlock()
		if !current {
			continue
		}
		seq = requested
		errText := ""
		if result.err != nil {
			errText = result.err.Error()
		}
		if result.err == nil {
			prior = next
			if request.cacheDir != "" && (manual || result.changed()) {
				_ = saveLibraryIndexCache(request.cacheDir, root, next)
			}
		}
		// Manual refreshes always report a result; automatic polls only
		// report a change, a new error, or recovery from an error.
		if manual || result.changed() || errText != lastError {
			w.publish(result)
		}
		lastError = errText
		// Wait a full interval between scans, even if large directories
		// take longer to index. Reset is safe in Go >= 1.23.
		timer.Reset(w.interval)
	}
}
