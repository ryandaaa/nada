package app

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// Keep the cache filename stable; the JSON version handles migrations.
	metadataIndexFilename   = "library-index-v1.json"
	metadataIndexVersion    = 2
	metadataIndexMaxBytes   = 64 << 20
	metadataIndexMaxEntries = 100000
	metadataIndexMaxText    = 16 << 10
)

type metadataIndexRecord struct {
	Path     string      `json:"path"`
	Size     int64       `json:"size"`
	Modified time.Time   `json:"modified"`
	Mode     fs.FileMode `json:"mode"`
	Track    track       `json:"track"`
}
type metadataIndexDisk struct {
	Version      int                   `json:"version"`
	Root         string                `json:"root"`
	ResolvedRoot string                `json:"resolved_root"`
	RootIdentity string                `json:"root_identity,omitempty"`
	Entries      []metadataIndexRecord `json:"entries"`
}

func metadataIndexRoot(root string) (logical, resolved string, err error) {
	if root == "" {
		return "", "", errors.New("no library root")
	}
	logical, err = filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	resolved, err = filepath.EvalSymlinks(logical)
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", errors.New("library root is not a directory")
	}
	return logical, resolved, nil
}

func metadataIndexLocal(path string) bool {
	return len(path) > 0 && len(path) <= metadataIndexMaxText && utf8.ValidString(path) &&
		!strings.ContainsRune(path, 0) && filepath.IsLocal(filepath.FromSlash(path)) &&
		filepath.ToSlash(filepath.Clean(filepath.FromSlash(path))) == path && libraryAudioCandidate(path)
}
func metadataIndexTrackValid(t track) bool {
	if t.Length < 0 {
		return false
	}
	for _, s := range []string{t.Title, t.Artist, t.Album, t.AlbumArtist, t.Genre, t.Quality[0], t.Quality[1], t.Quality[2]} {
		if len(s) > metadataIndexMaxText || !utf8.ValidString(s) {
			return false
		}
	}
	return true
}

// Stat through a rooted handle, refusing nested symlinks, including those in
// parent directories. Memoize directory checks to keep startup linear in
// files + directories; the watcher immediately re-walks the actual tree.
func metadataIndexStat(root *os.Root, rel string, dirs map[string]bool) (fs.FileInfo, bool) {
	local := filepath.FromSlash(rel)
	parent := filepath.Dir(local)
	if parent != "." {
		var checkDir func(string) bool
		checkDir = func(path string) bool {
			if path == "." {
				return true
			}
			if valid, ok := dirs[path]; ok {
				return valid
			}
			valid := false
			if checkDir(filepath.Dir(path)) {
				info, err := root.Lstat(path)
				valid = err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
			}
			dirs[path] = valid
			return valid
		}
		if !checkDir(parent) {
			return nil, false
		}
	}
	info, err := root.Lstat(local)
	return info, err == nil && info.Mode().IsRegular()
}

// The cache is only a hint. Only paths whose current file signature still
// matches become prior entries; no media bytes are opened, and a subsequent
// ordinary watcher scan is required before publishing the library.
func loadLibraryIndexCache(dir, root string) (libraryIndex, error) {
	return loadLibraryIndexCacheAt(filepath.Join(dir, metadataIndexFilename), root, false)
}

func rootLibraryIndexCachePath(dir, root string) string {
	path := cleanLibraryRoot(root)
	hash := sha256.Sum256([]byte(path))
	return filepath.Join(dir, fmt.Sprintf("library-index-v1-%x.json", hash))
}

// Legacy one-root caches remain readable until the first successful scan
// writes the new root-specific cache. Offline metadata cannot skip stat or
// tag decoding: its FileInfo is deliberately nil, and the UI marks the root
// unavailable until the watcher has successfully scanned it.
func rootLibraryIndexCacheReadPath(dir, root string) string {
	path := rootLibraryIndexCachePath(dir, root)
	if _, e := os.Lstat(path); errors.Is(e, fs.ErrNotExist) {
		path = filepath.Join(dir, metadataIndexFilename)
	}
	return path
}
func loadRootLibraryIndexCache(dir, root string, offline bool) (libraryIndex, error) {
	return loadLibraryIndexCacheAt(rootLibraryIndexCacheReadPath(dir, root), root, offline)
}
func loadRootLibraryIndexDisk(dir, root string) (metadataIndexDisk, error) {
	return readLibraryIndexDisk(rootLibraryIndexCacheReadPath(dir, root), root)
}

func readLibraryIndexDisk(filename, root string) (metadataIndexDisk, error) {
	var disk metadataIndexDisk
	logical := cleanLibraryRoot(root)
	if logical == "" {
		return disk, errors.New("no library root")
	}
	before, err := os.Lstat(filename)
	if err != nil {
		return disk, err
	}
	if !before.Mode().IsRegular() || before.Size() > metadataIndexMaxBytes || (runtime.GOOS != "windows" && before.Mode().Perm()&0077 != 0) {
		return disk, errors.New("unsafe library metadata cache")
	}
	f, err := os.Open(filename)
	if err != nil {
		return disk, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !localfile.SameTrackFile(before, after) {
		return disk, errors.New("library metadata cache changed while opening")
	}
	dec := json.NewDecoder(io.LimitReader(f, metadataIndexMaxBytes+1))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&disk); err != nil {
		return metadataIndexDisk{}, err
	}
	if dec.Decode(new(any)) != io.EOF || dec.InputOffset() > metadataIndexMaxBytes {
		return metadataIndexDisk{}, errors.New("invalid trailing library cache data")
	}
	if (disk.Version != 1 && disk.Version != metadataIndexVersion) || disk.Root != logical || len(disk.Entries) > metadataIndexMaxEntries ||
		!filepath.IsAbs(disk.ResolvedRoot) || cleanLibraryRoot(disk.ResolvedRoot) != disk.ResolvedRoot ||
		len(disk.RootIdentity) > 256 || strings.ContainsRune(disk.RootIdentity, 0) {
		return metadataIndexDisk{}, errors.New("library cache schema or root mismatch")
	}
	seen := make(map[string]bool, len(disk.Entries))
	for _, record := range disk.Entries {
		if !metadataIndexLocal(record.Path) || record.Size < 0 || !record.Mode.IsRegular() || !metadataIndexTrackValid(record.Track) || seen[record.Path] {
			return metadataIndexDisk{}, errors.New("invalid library metadata cache record")
		}
		seen[record.Path] = true
	}
	return disk, nil
}

func (disk metadataIndexDisk) identity() libraryRootIdentity {
	return libraryRootIdentity{resolved: disk.ResolvedRoot, signature: disk.RootIdentity}
}
func (disk metadataIndexDisk) index(root string, offline bool) (libraryIndex, error) {
	var handle *os.Root
	if !offline {
		current, err := currentLibraryRootIdentity(root)
		if err != nil {
			return nil, err
		}
		if !disk.identity().sameLocation(current) {
			return nil, errors.New("library cache physical location changed")
		}
		handle, err = os.OpenRoot(current.resolved)
		if err != nil {
			return nil, err
		}
		defer handle.Close()
	}
	out := make(libraryIndex, len(disk.Entries))
	dirs := map[string]bool{}
	for _, record := range disk.Entries {
		key := filepath.Join(root, filepath.FromSlash(record.Path))
		if offline {
			out[key] = indexedTrack{track: record.Track}
			continue
		}
		info, ok := metadataIndexStat(handle, record.Path, dirs)
		if !ok || info.Size() != record.Size || !info.ModTime().Equal(record.Modified) || info.Mode() != record.Mode {
			continue
		}
		// Old schema admitted zero-duration MP3/WAV/OGG/FLAC entries
		// regardless of decoder success. Revalidate those once, without
		// dropping the cache's root identity or rereading valid audio.
		if disk.Version < metadataIndexVersion && musicFile(key) && record.Track.Length <= 0 {
			out[key] = indexedTrack{track: record.Track}
			continue
		}
		out[key] = indexedTrack{info: info, track: record.Track}
	}
	return out, nil
}
func loadLibraryIndexCacheAt(filename, root string, offline bool) (libraryIndex, error) {
	disk, err := readLibraryIndexDisk(filename, root)
	if err != nil {
		return nil, err
	}
	return disk.index(root, offline)
}

type metadataIndexLimitedWriter struct {
	w         io.Writer
	remaining int64
}

func (w *metadataIndexLimitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, errors.New("library cache too large")
	}
	n, err := w.w.Write(p)
	w.remaining -= int64(n)
	return n, err
}

// Cache data contains parsed local tags and relative path/signature only. It
// intentionally excludes playback history, user tag overrides, Telegram,
// artwork/audio content, and settings. A failed write preserves the old file.
func saveLibraryIndexCache(dir, root string, index libraryIndex) error {
	return saveLibraryIndexCacheAt(filepath.Join(dir, metadataIndexFilename), root, index, nil)
}
func saveRootLibraryIndexCache(dir, root string, index libraryIndex, expected ...libraryRootIdentity) error {
	var identity *libraryRootIdentity
	if len(expected) > 0 {
		identity = &expected[0]
	}
	return saveLibraryIndexCacheAt(rootLibraryIndexCachePath(dir, root), root, index, identity)
}
func saveLibraryIndexCacheAt(filename, root string, index libraryIndex, expected *libraryRootIdentity) error {
	dir := filepath.Dir(filename)
	logical := cleanLibraryRoot(root)
	current, err := currentLibraryRootIdentity(root)
	if err != nil {
		return err
	}
	if expected != nil && !expected.sameLocation(current) {
		return errors.New("library folder changed before saving cache")
	}
	resolved := current.resolved
	if len(index) > metadataIndexMaxEntries {
		return errors.New("library cache track limit exceeded")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("unsafe library cache directory")
	}
	if old, err := os.Lstat(filename); err == nil && !old.Mode().IsRegular() {
		return errors.New("unsafe library cache destination")
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	keys := make([]string, 0, len(index))
	for key := range index {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	tmp, err := os.CreateTemp(dir, ".library-index-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	buf := bufio.NewWriterSize(tmp, 64<<10)
	limited := metadataIndexLimitedWriter{w: buf, remaining: metadataIndexMaxBytes}
	// Encode one record at a time to bound transient allocation even when a
	// collection has unusually large tags. Only the previous cache survives
	// a size-limit or disk-write failure.
	header, err := json.Marshal(struct {
		Version      int    `json:"version"`
		Root         string `json:"root"`
		ResolvedRoot string `json:"resolved_root"`
		RootIdentity string `json:"root_identity,omitempty"`
	}{metadataIndexVersion, logical, resolved, current.signature})
	if err != nil {
		return err
	}
	if _, err = limited.Write(header[:len(header)-1]); err != nil {
		return err
	}
	if _, err = io.WriteString(&limited, ",\"entries\":["); err != nil {
		return err
	}
	enc := json.NewEncoder(&limited)
	first := true
	for _, key := range keys {
		row := index[key]
		rel, err := filepath.Rel(root, key)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if !metadataIndexLocal(rel) || row.info == nil || !row.info.Mode().IsRegular() || !metadataIndexTrackValid(row.track) {
			continue
		}
		if !first {
			if _, err = io.WriteString(&limited, ","); err != nil {
				return err
			}
		}
		if err = enc.Encode(metadataIndexRecord{Path: rel, Size: row.info.Size(), Modified: row.info.ModTime(), Mode: row.info.Mode(), Track: row.track}); err != nil {
			return err
		}
		first = false
	}
	if _, err = io.WriteString(&limited, "]}"); err == nil {
		err = buf.Flush()
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write library cache: %w", err)
	}
	return os.Rename(tmp.Name(), filename)
}

// Remove the specific app-owned cache of a folder no longer configured.
// Do not touch its directory, its media, legacy cache, or any symlink.
func removeRootLibraryIndexCache(dir, root string) {
	if dir == "" || root == "" {
		return
	}
	filename := rootLibraryIndexCachePath(dir, root)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	if info, err := os.Lstat(filename); err == nil && info.Mode().IsRegular() {
		_ = os.Remove(filename)
	}
}
