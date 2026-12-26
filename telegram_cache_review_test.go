package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cacheReviewFixture(t *testing.T, dir, name string, bytesCount int) (string, telegramRecord) {
	t.Helper()
	path := filepath.Join(dir, "telegram", "cache", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{0}, bytesCount), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, telegramRecord{CacheRel: name, CacheSize: st.Size(), CacheModified: st.ModTime().UnixNano(), Size: st.Size()}
}
func addCacheReviewRecord(c *telegramCatalog, id int64, r telegramRecord, title string) string {
	r.ChatID, r.MessageID = -101, id
	r.Track = track{Title: title, Artist: "Fixture artist"}
	key := telegramTrackKey(r.ChatID, r.MessageID)
	c.Records[key] = r
	return key
}
func reviewCatalog() telegramCatalog {
	c := newTGCatalog(42)
	c.Sources = []telegramSource{{ID: -101, Name: "Synthetic source"}}
	return c
}

func TestTelegramCacheReviewDeduplicatesAndPreserves(t *testing.T) {
	dir := t.TempDir()
	catalog := reviewCatalog()
	path, first := cacheReviewFixture(t, dir, filepath.Join("music", "one.wav"), 400)
	otherPath, other := cacheReviewFixture(t, dir, filepath.Join("music", "two.wav"), 900)
	k1 := addCacheReviewRecord(&catalog, 1, first, "Old title")
	k2 := addCacheReviewRecord(&catalog, 2, first, "Shared copy")
	k3 := addCacheReviewRecord(&catalog, 3, other, "Larger")
	addCacheReviewRecord(&catalog, 4, telegramRecord{}, "Not cached")
	display := map[string]track{k1: {Title: "Local override", Artist: "New performer"}}
	input, err := makeTelegramCacheReviewInput(dir, 42, 99, catalog, display)
	if err != nil {
		t.Fatal(err)
	}
	// Snapshot remains independent of subsequent account map/display edits.
	delete(catalog.Records, k1)
	display[k1] = track{Title: "Changed after snapshot"}
	got, err := scanTelegramCacheReview(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if got.Account != 42 || got.Epoch != 99 || got.TotalBytes != 1300 || got.CachedTracks != 3 || got.Rejected != 0 || len(got.Rows) != 2 {
		t.Fatal("review totals", got)
	}
	if got.Rows[0].Path != otherPath || got.Rows[0].Size != 900 || got.Rows[0].Tracks[0].Key != k3 {
		t.Fatal("larger group order", got.Rows[0])
	}
	r := got.Rows[1]
	if r.Path != path || r.Size != 400 || r.Modified != first.CacheModified || len(r.Tracks) != 2 || r.Tracks[0].Key != k1 || r.Tracks[0].Title != "Local override" || r.Tracks[0].Artist != "New performer" || r.Tracks[1].Key != k2 {
		t.Fatal("group not deduplicated", r)
	}
	for p, size := range map[string]int{path: 400, otherPath: 900} {
		b, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(b, make([]byte, size)) {
			t.Fatal("review changed cache bytes", e)
		}
	}
}
func TestTelegramCacheReviewRejectsInvalidAndStale(t *testing.T) {
	dir := t.TempDir()
	catalog := reviewCatalog()
	valid, record := cacheReviewFixture(t, dir, "valid.wav", 400)
	addCacheReviewRecord(&catalog, 1, record, "Valid")
	stalePath, stale := cacheReviewFixture(t, dir, "stale.wav", 200)
	addCacheReviewRecord(&catalog, 2, stale, "Modified")
	adjust := time.Unix(0, stale.CacheModified).Add(5 * time.Second)
	if err := os.Chtimes(stalePath, adjust, adjust); err != nil {
		t.Fatal(err)
	}
	missingPath, missing := cacheReviewFixture(t, dir, "missing.wav", 600)
	addCacheReviewRecord(&catalog, 3, missing, "Missing")
	if err := os.Remove(missingPath); err != nil {
		t.Fatal(err)
	}
	wrong := record
	wrong.CacheSize++
	addCacheReviewRecord(&catalog, 4, wrong, "Size mismatch")
	traversal := record
	traversal.CacheRel = filepath.Join("..", "outside.wav")
	addCacheReviewRecord(&catalog, 5, traversal, "Traversal")
	outside := filepath.Join(dir, "outside.wav")
	if err := os.WriteFile(outside, make([]byte, 400), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "telegram", "cache", "link.wav")
	linkCount := 0
	if err := os.Symlink(valid, link); err == nil {
		symlink := record
		symlink.CacheRel = "link.wav"
		addCacheReviewRecord(&catalog, 6, symlink, "Symlink")
		linkCount = 1
	}
	input, err := makeTelegramCacheReviewInput(dir, 42, 1, catalog, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := scanTelegramCacheReview(context.Background(), input)
	if err != nil || r.TotalBytes != 400 || r.CachedTracks != 1 || r.Rejected != 4+linkCount || len(r.Rows) != 1 {
		t.Fatal("invalid file accepted", r, err)
	}
	if b, e := os.ReadFile(outside); e != nil || len(b) != 400 {
		t.Fatal("outside file changed", e)
	}
}

func TestTelegramCacheReviewAccountLimitAndCancel(t *testing.T) {
	dir := t.TempDir()
	catalog := reviewCatalog()
	_, r := cacheReviewFixture(t, dir, "cached.wav", 100)
	addCacheReviewRecord(&catalog, 1, r, "Fixture")
	if _, err := makeTelegramCacheReviewInput(dir, 55, 1, catalog, nil); err == nil {
		t.Fatal("foreign account accepted")
	}
	if _, err := makeTelegramCacheReviewInput(dir, 0, 1, catalog, nil); err == nil {
		t.Fatal("unbound account accepted")
	}
	input, e := makeTelegramCacheReviewInput(dir, 42, 3, catalog, nil)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := scanTelegramCacheReview(ctx, input); !errors.Is(err, context.Canceled) || len(got.Rows) != 0 {
		t.Fatal("cancelled scan returned partial result", got, err)
	}
	input.candidates = make([]telegramCacheReviewCandidate, tgMaxRecords+1)
	if _, err := scanTelegramCacheReview(context.Background(), input); err == nil {
		t.Fatal("oversized snapshot accepted")
	}
	catalog.Records["foreign-key"] = r
	if _, err := makeTelegramCacheReviewInput(dir, 42, 4, catalog, nil); err == nil {
		t.Fatal("unvalidated catalog accepted")
	}
}

// Deterministically cancel between rows without relying on goroutine timing.
type cancelReviewAfter struct {
	context.Context
	checks int
}

func (c *cancelReviewAfter) Err() error {
	c.checks++
	if c.checks >= 3 {
		return context.Canceled
	}
	return nil
}

func TestTelegramCacheReviewCancellationDiscardsPartial(t *testing.T) {
	dir := t.TempDir()
	catalog := reviewCatalog()
	_, r := cacheReviewFixture(t, dir, "first.wav", 100)
	addCacheReviewRecord(&catalog, 1, r, "First")
	_, r = cacheReviewFixture(t, dir, "second.wav", 200)
	addCacheReviewRecord(&catalog, 2, r, "Second")
	input, err := makeTelegramCacheReviewInput(dir, 42, 1, catalog, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := scanTelegramCacheReview(&cancelReviewAfter{Context: context.Background()}, input)
	if !errors.Is(err, context.Canceled) || out.TotalBytes != 0 || len(out.Rows) != 0 {
		t.Fatal("partial result on cancellation", out, err)
	}
}
