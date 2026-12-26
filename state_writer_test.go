package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStateWriterImmutableSnapshot(t *testing.T) {
	dir := t.TempDir()
	title := "Original"
	number := 1
	v := settings{
		Last: "track", Volume: .4,
		Descriptions:      map[string]string{"track": "description"},
		MetadataOverrides: map[string]metadataOverride{"track": {Title: &title, Number: &number}},
		Stats:             map[string]listenStat{"track": {Plays: 1}},
		History:           []listenEvent{{Title: "original"}},
		LyricImports:      map[string]string{"track": "original"},
		LyricOffsets:      map[string]int{"track": 1},
		LooseFiles:        []string{"original"},
		ShuffleOrder:      []string{"original"},
		Likes:             map[string]bool{"track": true},
		Lists:             []playlist{{Name: "original", Songs: []string{"track"}}},
		Recent:            []string{"track"},
		Queue:             []string{"track"},
	}
	w := newStateWriter(dir, stateStore{})
	seq := w.submitFull(v)
	v.Descriptions["track"] = "mutated"
	title = "mutated"
	number = 2
	v.MetadataOverrides["track"] = metadataOverride{}
	v.Stats["track"] = listenStat{Plays: 2}
	v.History[0].Title = "mutated"
	v.LyricImports["track"] = "mutated"
	v.LyricOffsets["track"] = 2
	v.LooseFiles[0] = "mutated"
	v.ShuffleOrder[0] = "mutated"
	v.Likes["track"] = false
	v.Lists[0].Songs[0] = "mutated"
	v.Recent[0] = "mutated"
	v.Queue[0] = "mutated"
	r := w.close()
	if r.err != nil || r.seq != seq {
		t.Fatal(r)
	}
	got, _ := loadStateStore(dir, settings{})
	m := got.MetadataOverrides["track"]
	if got.Descriptions["track"] != "description" || m.Title == nil || *m.Title != "Original" || m.Number == nil || *m.Number != 1 ||
		got.Stats["track"].Plays != 1 || got.History[0].Title != "original" ||
		got.LyricImports["track"] != "original" || got.LyricOffsets["track"] != 1 || got.LooseFiles[0] != "original" ||
		got.ShuffleOrder[0] != "original" || !got.Likes["track"] || got.Lists[0].Songs[0] != "track" ||
		got.Recent[0] != "track" || got.Queue[0] != "track" {
		t.Fatal("mutated state leaked into worker snapshot", got)
	}
}
func TestStateWriterCoalescesAndPreservesLatestTransport(t *testing.T) {
	dir := t.TempDir()
	w := newStateWriter(dir, stateStore{})
	for i := 0; i < 50; i++ {
		w.submitFull(settings{Last: fmt.Sprint(i), Volume: .5, Queue: []string{fmt.Sprint(i)}})
		w.submitTransport(fmt.Sprint(i), time.Duration(i)*time.Second, .6)
	}
	seq := w.submitTransport("49", time.Minute, .9)
	r := w.close()
	if r.err != nil || r.seq != seq {
		t.Fatal(r)
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Last != "49" || got.Position != time.Minute || got.Volume != .9 || got.Queue[0] != "49" {
		t.Fatal("latest state lost", got)
	}
	if w.busy() {
		t.Fatal("closed worker busy")
	}
	if p, ok := w.poll(); !ok || p.seq != seq {
		t.Fatal(p, ok)
	}
	if _, ok := w.poll(); ok {
		t.Fatal("duplicate poll")
	}
}
func TestStateWriterBarrierFailureGatesTransport(t *testing.T) {
	dir := t.TempDir()
	w := newStateWriter(dir, stateStore{})
	v := settings{Last: "track", Volume: .4}
	if r := w.saveSync(v); r.err != nil {
		t.Fatal(r)
	}
	// Force full save failure before it could replace the valid state.
	if err := os.Mkdir(filepath.Join(dir, "state.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	v.Volume = .8
	r := w.saveSync(v)
	if r.err == nil {
		t.Fatal("barrier ignored failure")
	}
	if err := os.Remove(filepath.Join(dir, "state.tmp")); err != nil {
		t.Fatal(err)
	}
	seq := w.submitTransport("track", time.Minute, .9)
	waitWriterIdle(t, w)
	if r, ok := w.poll(); !ok || r.seq != seq || !errors.Is(r.err, errStateWriterPrior) {
		t.Fatal("failed full leaked transport", r, ok)
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Position != 0 || got.Volume != .4 {
		t.Fatal("failed barrier mutated persisted settings")
	}
	if r := w.saveSync(v); r.err != nil {
		t.Fatal("recovery barrier", r)
	}
	seq = w.submitTransport("track", time.Second, .6)
	r = w.close()
	if r.seq != seq || r.err != nil {
		t.Fatal(r)
	}
	got, _ = loadStateStore(dir, settings{})
	if got.Position != time.Second || got.Volume != .6 {
		t.Fatal("recovery transport lost")
	}
}
func waitWriterIdle(t *testing.T, w *stateWriter) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for w.busy() && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if w.busy() {
		t.Fatal("state writer stalled")
	}
}
func TestStateWriterTrackMismatchCannotOverwriteGeneration(t *testing.T) {
	dir := t.TempDir()
	w := newStateWriter(dir, stateStore{})
	w.submitFull(settings{Last: "new", Volume: .7})
	seq := w.submitTransport("old", time.Second, .1)
	r := w.close()
	if r.seq != seq || r.err == nil {
		t.Fatal("wrong Last accepted", r)
	}
	got, _ := loadStateStore(dir, settings{})
	if got.Last != "new" || got.Volume != .7 || got.Position != 0 {
		t.Fatal("wrong Last changed state", got)
	}
}
func TestStateWriterConcurrentShutdown(t *testing.T) {
	dir := t.TempDir()
	w := newStateWriter(dir, stateStore{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				w.submitFull(settings{Last: "track", Volume: .5})
				w.submitTransport("track", time.Second, .6)
				if j%5 == 0 {
					r := w.saveSync(settings{Last: "track", Volume: .8})
					if r.err != nil && !errors.Is(r.err, errStateWriterClosed) {
						t.Errorf("sync submit: %v", r.err)
					}
				}
				w.poll()
			}
		}(i)
	}
	time.Sleep(time.Millisecond)
	r := w.close()
	wg.Wait()
	if r.err != nil {
		t.Fatal(r)
	}
	if w.submitFull(settings{}) != 0 || w.submitTransport("", 0, 0) != 0 || !errors.Is(w.saveSync(settings{}).err, errStateWriterClosed) {
		t.Fatal("accepted after close")
	}
	if got := w.close(); got.seq != r.seq {
		t.Fatal("close not idempotent")
	}
}
func BenchmarkStateWriterSnapshot(b *testing.B) {
	for _, n := range []int{10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			v := settings{Queue: make([]string, n), Likes: make(map[string]bool, n), Stats: make(map[string]listenStat, n), MetadataOverrides: make(map[string]metadataOverride, n)}
			for i := range n {
				k := fmt.Sprintf("/synthetic/track-%d.wav", i)
				v.Queue[i] = k
				v.Likes[k] = true
				v.Stats[k] = listenStat{Plays: 1}
				title := fmt.Sprint(i)
				v.MetadataOverrides[k] = metadataOverride{Title: &title}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if len(cloneSettings(v).Queue) != n {
					b.Fatal("bad snapshot")
				}
			}
		})
	}
}
