package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitAppWrites(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.pollStateWrites()
		if !a.stateWritesPending() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("state writer did not drain")
}

func TestAppBackgroundPersistence28(t *testing.T) {
	a := newApp(t.TempDir())
	a.writer = newStateWriter(a.dir, a.stateStore)
	t.Cleanup(func() {
		if a.writer != nil {
			a.writer.close()
		}
	})
	a.Last = "one"
	a.Queue = []string{"one", "two"}
	a.Likes["one"] = true
	a.save()
	// Subsequent mutations and checkpoints cannot race live UI data or
	// resurrect the old track identity from a stale generation.
	a.Last = "two"
	a.Queue = []string{"two", "three"}
	a.Position = 2 * time.Second
	a.Likes["three"] = true
	a.save()
	a.Position = 6 * time.Second
	a.Volume = .43
	a.saveTransport()
	waitAppWrites(t, a)
	if a.stateWriteError != "" {
		t.Fatal(a.stateWriteError)
	}
	r := newApp(a.dir)
	if r.Last != "two" || r.Position != 6*time.Second || r.Volume != .43 || !r.Likes["three"] || len(r.Queue) != 2 || r.Queue[0] != "two" {
		t.Fatal("wrong persisted latest state", r.Last, r.Position, r.Volume, r.Queue, r.Likes)
	}
	b, err := os.ReadFile(filepath.Join(a.dir, statePrimary))
	if err != nil {
		t.Fatal(err)
	}
	a.Position = 9 * time.Second
	a.saveTransport()
	waitAppWrites(t, a)
	c, err := os.ReadFile(filepath.Join(a.dir, statePrimary))
	if err != nil || !bytes.Equal(b, c) {
		t.Fatal("worker transport rewrote full state", err)
	}
	r = newApp(a.dir)
	if r.Position != 9*time.Second {
		t.Fatal(r.Position)
	}
	a.Likes["final"] = true
	a.finishStateWrites()
	if a.writer != nil {
		t.Fatal("shutdown didn't join worker")
	}
	r = newApp(a.dir)
	if !r.Likes["final"] || r.Position != 9*time.Second {
		t.Fatal("final barrier lost state")
	}
}

func TestAppWriterTransactionalRollback28(t *testing.T) {
	a := newApp(t.TempDir())
	a.writer = newStateWriter(a.dir, a.stateStore)
	t.Cleanup(func() {
		if a.writer != nil {
			a.writer.close()
		}
	})
	a.songs["one"] = track{Title: "Original"}
	a.saveSync()
	if a.msg != "" {
		t.Fatal(a.msg)
	}
	if e := os.Mkdir(filepath.Join(a.dir, "state.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	title := "Changed"
	next := map[string]metadataOverride{"one": {Title: &title}}
	if err := a.persistMetadata(next, []string{"one"}); err == nil {
		t.Fatal("barrier failure falsely accepted metadata")
	}
	if len(a.MetadataOverrides) != 0 || a.songs["one"].Title != "Original" || a.stateWriteError == "" {
		t.Fatal("metadata rollback or visible warning failed", a.MetadataOverrides, a.stateWriteError)
	}
	if e := os.Remove(filepath.Join(a.dir, "state.tmp")); e != nil {
		t.Fatal(e)
	}
	if err := a.persistMetadata(next, []string{"one"}); err != nil {
		t.Fatal(err)
	}
	if a.stateWriteError != "" || a.songs["one"].Title != "Changed" {
		t.Fatal("recovery failed", a.stateWriteError)
	}
	r := newApp(a.dir)
	if r.MetadataOverrides["one"].Title == nil || *r.MetadataOverrides["one"].Title != "Changed" {
		t.Fatal("barrier success not persisted")
	}
}
