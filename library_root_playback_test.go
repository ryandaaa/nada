package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Complete a real watcher scan, then keep its published status stale while
// substituting a disposable synthetic root before the next scheduled poll.
func watchedPlaybackApp40(t *testing.T, roots ...string) *app {
	t.Helper()
	a := newApp("")
	a.Root = roots[0]
	a.AdditionalRoots = slices.Clone(roots[1:])
	a.generation = 1
	results := make(chan libraryWatchResult, 4)
	w := newLibraryWatcher(time.Hour, func(r libraryWatchResult) { results <- r })
	t.Cleanup(w.close)
	w.submit(libraryWatchRequest{root: roots[0], roots: roots, generation: 1})
	r := nextWatchResult(t, results)
	if r.err != nil || len(r.rootStatuses) != len(roots) {
		t.Fatal(r.err, r.rootStatuses)
	}
	for _, s := range r.rootStatuses {
		if !s.Available || s.TrustedResolved == "" {
			t.Fatal("watcher did not publish immutable trust", s)
		}
	}
	a.applyWatchResult(r)
	t.Cleanup(a.close)
	return a
}

func replacePlaybackRoot40(t *testing.T, root string, names ...string) string {
	t.Helper()
	old := root + "-detached"
	if e := os.Rename(root, old); e != nil {
		t.Fatal(e)
	}
	for _, name := range names {
		watchedFixture(t, root, name)
	}
	return old
}

func TestPlaybackRootTicketBeforePoll40(t *testing.T) {
	root := filepath.Join(t.TempDir(), "disk")
	key := watchedFixture(t, root, "same-name.wav")
	a := watchedPlaybackApp40(t, root)
	ticket, e := a.libraryPlaybackTicket(key)
	if e != nil || ticket.root != root || ticket.resolved == "" {
		t.Fatal(ticket, e)
	}
	if ticket.signature == "" {
		t.Skip("physical fingerprint unavailable on this filesystem")
	}
	a.Queue = []string{key}
	a.Last = key
	a.Position = 500 * time.Millisecond
	a.pendingPlayback = &playbackIntent{key: key, resume: a.Position}
	detached := replacePlaybackRoot40(t, root, "same-name.wav")
	// The new physical directory contains a valid silent file at the exact
	// old key, not just a missing file which would fail anyway.
	if a.start(key) || a.player != nil || a.Last != key || a.Position != 500*time.Millisecond ||
		!slices.Equal(a.Queue, []string{key}) || !strings.Contains(a.msg, "Music folder changed") || a.pendingPlayback != nil {
		t.Fatalf("stale root started or lost resume: %v %s %s %v", a.player, a.Last, a.msg, a.Queue)
	}
	var source os.FileInfo
	if p, tap, e := openRootCheckedPlayer(ticket, key, nil, nil, &source); p != nil || tap != nil || source != nil || !errors.Is(e, errPlaybackRootChanged) {
		t.Fatal("worker opener admitted stale root", p, tap, source, e)
	}
	// No manual rebind or new scan is necessary if the exact original
	// physical location returns before the poll.
	if e := os.Rename(root, root+"-replacement"); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(detached, root); e != nil {
		t.Fatal(e)
	}
	if !a.resumeSaved(key, 500*time.Millisecond) || a.player == nil || a.Last != key {
		t.Fatal("original physical root did not resume", a.msg)
	}
}

func TestPlaybackRootTicketAliasFallback40(t *testing.T) {
	base := t.TempDir()
	original := filepath.Join(base, "original")
	replacement := filepath.Join(base, "replacement")
	watchedFixture(t, original, "same.wav")
	watchedFixture(t, replacement, "same.wav")
	alias := filepath.Join(base, "link")
	if e := os.Symlink(original, alias); e != nil {
		t.Skip(e)
	}
	key := filepath.Join(alias, "same.wav")
	a := watchedPlaybackApp40(t, alias)
	// Even without a physical fingerprint, the resolved-location snapshot
	// rejects a retargeted logical symlink. Same-path directory replacement
	// without that fingerprint is not claimed to be distinguishable.
	a.libraryRootStatuses[0].TrustedSignature = ""
	ticket, e := a.libraryPlaybackTicket(key)
	if e != nil || ticket.signature != "" || ticket.verify() != nil {
		t.Fatal(ticket, e)
	}
	if e := os.Remove(alias); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(replacement, alias); e != nil {
		t.Fatal(e)
	}
	if a.start(key) || a.player != nil || !errors.Is(ticket.verify(), errPlaybackRootChanged) {
		t.Fatal("logical alias retarget accepted", a.msg)
	}
}

func TestPlaybackRootTicketGaplessPrefix40(t *testing.T) {
	base := t.TempDir()
	r1, r2 := filepath.Join(base, "healthy"), filepath.Join(base, "disk")
	one := watchedFixture(t, r1, "one.wav")
	two := watchedFixture(t, r1, "two.wav")
	three := watchedFixture(t, r2, "three.wav")
	a := watchedPlaybackApp40(t, r1, r2)
	ticket, e := a.libraryPlaybackTicket(three)
	if e != nil {
		t.Fatal(e)
	}
	if ticket.signature == "" {
		t.Skip("physical fingerprint unavailable")
	}
	a.GaplessEnabled = true
	replacePlaybackRoot40(t, r2, "three.wav")
	if !a.playCollection([]string{one, two, three}, one) {
		t.Fatal("healthy playback failed", a.msg)
	}
	run := a.gaplessActive()
	if run == nil || !slices.Equal(run.keys, []string{one, two}) || !slices.Equal(a.Queue, []string{one, two, three}) {
		t.Fatal("retargeted prefetch admitted or queue pruned", run, a.Queue)
	}
}

func TestPlaybackRootTicketGaplessDetach40(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "original")
	watchedFixture(t, root, "one.wav")
	watchedFixture(t, root, "two.wav")
	other := filepath.Join(base, "replacement")
	watchedFixture(t, other, "one.wav")
	watchedFixture(t, other, "two.wav")
	alias := filepath.Join(base, "link")
	if e := os.Symlink(root, alias); e != nil {
		t.Skip(e)
	}
	one, two := filepath.Join(alias, "one.wav"), filepath.Join(alias, "two.wav")
	a := watchedPlaybackApp40(t, alias)
	a.GaplessEnabled = true
	if !a.playCollection([]string{one, two}, one) || a.gaplessActive() == nil {
		t.Fatal("gapless fixture failed", a.msg)
	}
	a.player.Pause()
	a.player.Seek(250 * time.Millisecond)
	originalPos := a.trackPosition()
	if e := os.Remove(alias); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(other, alias); e != nil {
		t.Fatal(e)
	}
	a.detachGapless()
	if a.player != nil || a.gaplessActive() != nil || a.Last != one ||
		a.Position != originalPos || !strings.Contains(a.msg, "Music folder changed") {
		t.Fatal("gapless reopen admitted stale root or lost resume", a.player, a.Last, a.Position, originalPos, a.msg)
	}
}

func TestPlaybackRootTicketCrossfade40(t *testing.T) {
	for _, when := range []string{"accept", "first-play"} {
		t.Run(when, func(t *testing.T) {
			a, old, next, first, second := fadeFixture(t)
			dir := t.TempDir()
			alias := filepath.Join(dir, "link")
			if e := os.Symlink(filepath.Dir(second), alias); e != nil {
				t.Skip(e)
			}
			replacement := filepath.Join(dir, "replacement")
			watchedFixture(t, replacement, filepath.Base(second))
			key := filepath.Join(alias, filepath.Base(second))
			a.Root = alias
			a.paths = []string{first, key}
			a.Queue = slices.Clone(a.paths)
			a.fadeQueue = slices.Clone(a.Queue)
			a.songs[key] = a.songs[second]
			delete(a.songs, second)
			a.fadeKey, a.fadePath = key, key
			identity, e := currentLibraryRootIdentity(alias)
			if e != nil {
				t.Fatal(e)
			}
			a.libraryRootStatuses = []libraryRootStatus{{
				Root: alias, Available: true, TrustedResolved: identity.resolved, TrustedSignature: identity.signature,
			}}
			ticket, e := a.libraryPlaybackTicket(key)
			if e != nil || ticket.verify() != nil {
				t.Fatal(ticket, e)
			}
			a.fadeRootTicket = ticket
			if e := os.Remove(alias); e != nil {
				t.Fatal(e)
			}
			if e := os.Symlink(replacement, alias); e != nil {
				t.Fatal(e)
			}
			switch when {
			case "accept":
				// Simulate delivery of the already-open old rooted decoder
				// after the worker's pre/post checks but before main acceptance.
				a.fadeIncoming = nil
				a.fadeOpening = true
				a.fadeWorkerBusy = true
				a.acceptFadeOpenSource(a.fadeGeneration, old, next, time.Now(), nil)
				if !a.fadeFailed || a.fadeWorkerBusy || a.fadeOpening {
					t.Fatal("stale open not retired")
				}
			case "first-play":
				a.beginFadePlayback(8*time.Second, time.Now())
				if a.fadeSuppressed != old || a.fadeActive {
					t.Fatal("stale candidate not suppressed")
				}
			}
			next.Play()
			if a.fadeIncoming != nil || next.Playing() || a.player != old || a.Last != first || !old.Playing() {
				t.Fatal("stale prefetched stream became audible or old stream lost")
			}
		})
	}
}
