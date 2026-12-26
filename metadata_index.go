package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	metadataIndexFilename   = "library-index-v1.json"
	metadataIndexVersion    = 1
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
		filepath.ToSlash(filepath.Clean(filepath.FromSlash(path))) == path && musicFile(path)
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
	logical, resolved, err := metadataIndexRoot(root)
	if err != nil {
		return nil, err
	}
	filename := filepath.Join(dir, metadataIndexFilename)
	before, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > metadataIndexMaxBytes || (runtime.GOOS != "windows" && before.Mode().Perm()&0077 != 0) {
		return nil, errors.New("unsafe library metadata cache")
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !sameTrackFile(before, after) {
		return nil, errors.New("library metadata cache changed while opening")
	}
	dec := json.NewDecoder(io.LimitReader(f, metadataIndexMaxBytes+1))
	dec.DisallowUnknownFields()
	var disk metadataIndexDisk
	if err = dec.Decode(&disk); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || dec.InputOffset() > metadataIndexMaxBytes {
		return nil, errors.New("invalid trailing library cache data")
	}
	if disk.Version != metadataIndexVersion || disk.Root != logical || disk.ResolvedRoot != resolved || len(disk.Entries) > metadataIndexMaxEntries {
		return nil, errors.New("library cache schema or root mismatch")
	}
	handle, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	result := make(libraryIndex, len(disk.Entries))
	seen := make(map[string]bool, len(disk.Entries))
	dirs := map[string]bool{}
	for _, record := range disk.Entries {
		if !metadataIndexLocal(record.Path) || record.Size < 0 || !record.Mode.IsRegular() || !metadataIndexTrackValid(record.Track) || seen[record.Path] {
			return nil, errors.New("invalid library metadata cache record")
		}
		seen[record.Path] = true
		info, ok := metadataIndexStat(handle, record.Path, dirs)
		if !ok || info.Size() != record.Size || !info.ModTime().Equal(record.Modified) || info.Mode() != record.Mode {
			continue
		}
		result[filepath.Join(root, filepath.FromSlash(record.Path))] = indexedTrack{info: info, track: record.Track}
	}
	return result, nil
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
	logical, resolved, err := metadataIndexRoot(root)
	if err != nil {
		return err
	}
	if len(index) > metadataIndexMaxEntries {
		return errors.New("library cache track limit exceeded")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	filename := filepath.Join(dir, metadataIndexFilename)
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
	}{metadataIndexVersion, logical, resolved})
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
