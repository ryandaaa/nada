package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func makeMetadataCache(t *testing.T, dir, root string) libraryIndex {
	t.Helper()
	index, res := updateLibraryIndex(context.Background(), root, nil, true, readTrack)
	if res.err != nil {
		t.Fatal(res.err)
	}
	if err := saveLibraryIndexCache(dir, root, index); err != nil {
		t.Fatal(err)
	}
	return index
}
func TestMetadataIndexCacheCold24(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	a := watchedFixture(t, root, "nested/a.wav")
	b := watchedFixture(t, root, "b.wav")
	orig := makeMetadataCache(t, dir, root)
	restored, err := loadLibraryIndexCache(dir, root)
	if err != nil || len(restored) != 2 || restored[a].track != orig[a].track || restored[b].track != orig[b].track {
		t.Fatalf("restore %v %v", restored, err)
	}
	count := 0
	_, res := updateLibraryIndex(context.Background(), root, restored, false, func(path string) track { count++; return readTrack(path) })
	if res.err != nil || count != 0 || len(res.paths) != 2 {
		t.Fatalf("cold startup should decode nothing: %d %+v", count, res)
	}
	info, err := os.Stat(filepath.Join(dir, metadataIndexFilename))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("cache privacy: %v %v", info, err)
	}
	updateFixture(t, a)
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	c := watchedFixture(t, root, "c.wav")
	restored, err = loadLibraryIndexCache(dir, root)
	if err != nil || len(restored) != 0 {
		t.Fatalf("stale signatures restored %v %v", restored, err)
	}
	_, res = updateLibraryIndex(context.Background(), root, restored, false, func(path string) track { count++; return readTrack(path) })
	if res.err != nil || count != 2 || len(res.paths) != 2 || res.songs[c].Title != "c" {
		t.Fatalf("incremental cold startup: %d %+v", count, res)
	}
}
func TestMetadataIndexCacheRoot24(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	watchedFixture(t, root, "a.wav")
	makeMetadataCache(t, dir, root)
	other := t.TempDir()
	watchedFixture(t, other, "a.wav")
	if result, err := loadLibraryIndexCache(dir, other); err == nil || result != nil {
		t.Fatalf("root migration accepted %v %v", result, err)
	}
	// Root symlinks are allowed, but retargeting invalidates the cache.
	link := filepath.Join(t.TempDir(), "music")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	makeMetadataCache(t, dir, link)
	if result, err := loadLibraryIndexCache(dir, link); err != nil || len(result) != 1 {
		t.Fatalf("logical root %v %v", result, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if result, err := loadLibraryIndexCache(dir, link); err == nil || result != nil {
		t.Fatalf("retarget yielded old metadata %v %v", result, err)
	}
}
func TestMetadataIndexCacheSymlink24(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	a := watchedFixture(t, root, "nested/a.wav")
	b := watchedFixture(t, root, "b.wav")
	makeMetadataCache(t, dir, root)
	other := t.TempDir()
	if err := os.Rename(filepath.Dir(a), filepath.Join(other, "nested")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "nested"), filepath.Dir(a)); err != nil {
		t.Skip(err)
	}
	if err := os.Rename(b, filepath.Join(other, "b.wav")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "b.wav"), b); err != nil {
		t.Fatal(err)
	}
	restored, err := loadLibraryIndexCache(dir, root)
	if err != nil || len(restored) != 0 {
		t.Fatalf("nested symlink restore %v %v", restored, err)
	}
}
func TestMetadataIndexCacheCorruption24(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	watchedFixture(t, root, "a.wav")
	index := makeMetadataCache(t, dir, root)
	cache := filepath.Join(dir, metadataIndexFilename)
	original, err := os.ReadFile(cache)
	if err != nil {
		t.Fatal(err)
	}
	var disk metadataIndexDisk
	if err = json.Unmarshal(original, &disk); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../a.wav", "/etc/a.wav", "nested/../a.wav", "./a.wav", "not-music.txt"} {
		record := disk.Entries[0]
		record.Path = path
		malformed := disk
		malformed.Entries = []metadataIndexRecord{record}
		data, _ := json.Marshal(malformed)
		if err := os.WriteFile(cache, data, 0600); err != nil {
			t.Fatal(err)
		}
		if result, err := loadLibraryIndexCache(dir, root); err == nil || result != nil {
			t.Fatalf("accepted %q", path)
		}
	}
	for _, data := range [][]byte{[]byte("{"), append(append([]byte{}, original...), []byte("{}")...)} {
		if err := os.WriteFile(cache, data, 0600); err != nil {
			t.Fatal(err)
		}
		if result, err := loadLibraryIndexCache(dir, root); err == nil || result != nil {
			t.Fatalf("accepted corrupt cache %v %v", result, err)
		}
	}
	if err := saveLibraryIndexCache(dir, root, index); err != nil {
		t.Fatal(err)
	}
	if result, err := loadLibraryIndexCache(dir, root); err != nil || len(result) != 1 {
		t.Fatalf("corruption not recoverable %v %v", result, err)
	}
	// No reading or replacing a symlink destination.
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, cache); err != nil {
		t.Skip(err)
	}
	if _, err := loadLibraryIndexCache(dir, root); err == nil {
		t.Fatal("followed symlink cache")
	}
	if err := saveLibraryIndexCache(dir, root, index); err == nil {
		t.Fatal("replaced symlink cache")
	}
}
