package main

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"
)

var errStateWriterClosed = errors.New("Settings writer is closed.")
var errStateWriterPrior = errors.New("Transport checkpoint skipped after a failed full settings save.")

// Snapshot every reference reachable through settings. The UI owns the
// live state and may mutate it freely after this call returns; workers
// never receive an app pointer or live map/slice aliases.
func cloneStatePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	x := *p
	return &x
}
func cloneSettings(v settings) settings {
	v.CueMarkers = cloneCueMarkers(v.CueMarkers)
	v.ShuffleOrder = slices.Clone(v.ShuffleOrder)
	v.Descriptions = maps.Clone(v.Descriptions)
	v.MetadataOverrides = maps.Clone(v.MetadataOverrides)
	for k, m := range v.MetadataOverrides {
		m.AlbumArtist = cloneStatePointer(m.AlbumArtist)
		m.Disc = cloneStatePointer(m.Disc)
		m.Number = cloneStatePointer(m.Number)
		m.Title = cloneStatePointer(m.Title)
		m.Artist = cloneStatePointer(m.Artist)
		m.Album = cloneStatePointer(m.Album)
		m.Genre = cloneStatePointer(m.Genre)
		m.Year = cloneStatePointer(m.Year)
		v.MetadataOverrides[k] = m
	}
	v.Stats = maps.Clone(v.Stats)
	v.History = slices.Clone(v.History)
	v.LyricImports = maps.Clone(v.LyricImports)
	v.LyricOffsets = maps.Clone(v.LyricOffsets)
	v.LooseFiles = slices.Clone(v.LooseFiles)
	v.AdditionalRoots = slices.Clone(v.AdditionalRoots)
	v.Likes = maps.Clone(v.Likes)
	v.Lists = slices.Clone(v.Lists)
	for i := range v.Lists {
		v.Lists[i].Songs = slices.Clone(v.Lists[i].Songs)
	}
	v.Recent = slices.Clone(v.Recent)
	v.Queue = slices.Clone(v.Queue)
	return v
}

type stateWriterResult struct {
	seq   uint64
	store stateStore
	err   error
}

type stateWriteRequest struct {
	seq    uint64
	full   *settings
	last   string
	pos    time.Duration
	volume float64
	reply  chan stateWriterResult // nonnil only for synchronous barriers
}

// A single writer owns the stateStore. There is at most one running disk
// write, one pending newest full snapshot, one later transport checkpoint,
// and one prioritized synchronous barrier. GUI callers never execute disk
// I/O except when explicitly requesting a transaction barrier or closing.
type stateWriter struct {
	dir       string
	mu        sync.Mutex
	cond      *sync.Cond
	syncMu    sync.Mutex
	seq       uint64
	closing   bool
	running   bool
	full      *stateWriteRequest
	transport *stateWriteRequest
	barrier   *stateWriteRequest
	result    stateWriterResult
	reported  uint64
	done      chan struct{}
}

func newStateWriter(dir string, initial stateStore) *stateWriter {
	w := &stateWriter{dir: dir, result: stateWriterResult{store: initial}, done: make(chan struct{})}
	w.cond = sync.NewCond(&w.mu)
	go w.run(initial)
	return w
}
func (w *stateWriter) submitFull(v settings) uint64 {
	// Cloning is intentionally on the caller thread; UI state has not been
	// made concurrently mutable. No lock is held while copying large maps.
	v = cloneSettings(v)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closing {
		return 0
	}
	w.seq++
	r := &stateWriteRequest{seq: w.seq, full: &v}
	w.full, w.transport = r, nil
	w.cond.Signal()
	return r.seq
}
func (w *stateWriter) submitTransport(last string, pos time.Duration, volume float64) uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closing {
		return 0
	}
	w.seq++
	if w.full != nil && w.full.full.Last == last && pos >= 0 && volume >= 0 && volume <= 1 && !math.IsNaN(volume) && !math.IsInf(volume, 0) {
		w.full.full.Position, w.full.full.Volume = pos, volume
		w.full.seq = w.seq
		w.transport = nil
	} else {
		w.transport = &stateWriteRequest{seq: w.seq, last: last, pos: pos, volume: volume}
	}
	w.cond.Signal()
	return w.seq
}

// saveSync supersedes queued older writes and then waits for its actual disk
// result. Another barrier is serialized, while later async submissions may
// wait behind this barrier. The barrier itself cannot be coalesced away.
func (w *stateWriter) saveSync(v settings) stateWriterResult {
	w.syncMu.Lock()
	defer w.syncMu.Unlock()
	v = cloneSettings(v)
	reply := make(chan stateWriterResult, 1)
	w.mu.Lock()
	if w.closing {
		result := w.result
		result.err = errStateWriterClosed
		w.mu.Unlock()
		return result
	}
	w.seq++
	w.full, w.transport = nil, nil
	w.barrier = &stateWriteRequest{seq: w.seq, full: &v, reply: reply}
	w.cond.Signal()
	w.mu.Unlock()
	return <-reply
}

func (w *stateWriter) poll() (stateWriterResult, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.result.seq == w.reported {
		return stateWriterResult{}, false
	}
	w.reported = w.result.seq
	return w.result, true
}
func (w *stateWriter) busy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running || w.full != nil || w.transport != nil || w.barrier != nil
}

// Close rejects all later submissions, drains accepted work, and joins the
// goroutine. It is safe to call concurrently or repeatedly.
func (w *stateWriter) close() stateWriterResult {
	w.mu.Lock()
	w.closing = true
	w.cond.Broadcast()
	w.mu.Unlock()
	<-w.done
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.result
}

func (w *stateWriter) run(store stateStore) {
	defer close(w.done)
	var fullFailure error
	for {
		w.mu.Lock()
		for w.barrier == nil && w.full == nil && w.transport == nil && !w.closing {
			w.cond.Wait()
		}
		var r *stateWriteRequest
		switch {
		case w.barrier != nil:
			r, w.barrier = w.barrier, nil
		case w.full != nil:
			r, w.full = w.full, nil
		case w.transport != nil:
			r, w.transport = w.transport, nil
		default:
			w.mu.Unlock()
			return
		}
		w.running = true
		w.mu.Unlock()
		var err error
		if r.full != nil {
			err = store.save(w.dir, *r.full)
			fullFailure = err
		} else if fullFailure != nil {
			err = fmt.Errorf("%w %v", errStateWriterPrior, fullFailure)
		} else {
			err = store.saveTransport(w.dir, r.last, r.pos, r.volume)
		}
		result := stateWriterResult{seq: r.seq, store: store, err: err}
		w.mu.Lock()
		w.result = result
		w.running = false
		w.mu.Unlock()
		if r.reply != nil {
			r.reply <- result
		}
	}
}
