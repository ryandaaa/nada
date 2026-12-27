package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	healthDefaultMaxFiles           = 50000
	healthDefaultMaxHashBytes int64 = 4 << 30
	healthDefaultMaxFileBytes int64 = 512 << 20
)

type healthScanLimits struct {
	MaxFiles                   int
	MaxHashBytes, MaxFileBytes int64
}
type healthDuplicateGroup struct {
	Paths         []string
	Size          int64 // exact groups only; each file's size
	DistinctFiles int   // exact groups only; hard links aren't extra copies
}
type libraryHealthReport struct {
	Exact, Possible                                 []healthDuplicateGroup
	Scanned, Missing, Unreadable, Unstable, Skipped int
	UnavailableRoots                                int
	HashedBytes                                     int64
	Partial                                         bool
}
type healthCandidate struct {
	path, rel string
	info      fs.FileInfo
	handle    *os.Root
}

func healthNormalized(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}
func healthMetadataKey(t track) string {
	title, artist := healthNormalized(t.Title), healthNormalized(t.Artist)
	if title == "" || artist == "" || artist == "unknown artist" || artist == "unknown" {
		return ""
	}
	// Length is deliberately not a hard match: different encodes of the same
	// track may have slightly different lengths. This is only a review hint.
	return artist + "\x00" + title
}

func healthCandidateInfo(root *os.Root, c healthCandidate) (fs.FileInfo, error) {
	if c.rel != "" && root != nil {
		// Reject nested symlinks rather than resolving music outside the library.
		parent := filepath.Dir(c.rel)
		for parent != "." {
			info, err := root.Lstat(parent)
			if err != nil {
				return nil, err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil, errors.New("unsafe library link")
			}
			parent = filepath.Dir(parent)
		}
		return root.Lstat(c.rel)
	}
	return os.Lstat(c.path)
}

// Read only a snapshot of local, indexed files. Paths belonging to the
// selected root are opened through os.Root; outside-root entries must be
// explicit local files already supplied by the caller, not discovered here.
func healthHash(ctx context.Context, root *os.Root, c healthCandidate, buf []byte) (digest string, n int64, err error) {
	if err = ctx.Err(); err != nil {
		return
	}
	before, err := healthCandidateInfo(root, c)
	if err != nil || !localfile.SameTrackFile(c.info, before) {
		return "", 0, errHealthUnstable
	}
	var f *os.File
	if root != nil && c.rel != "" {
		f, err = root.Open(c.rel)
	} else {
		f, err = os.Open(c.path)
	}
	if err != nil {
		return
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !localfile.SameTrackFile(before, opened) {
		return "", 0, errHealthUnstable
	}
	h := sha256.New()
	// Limit reads to the original size. A growing source cannot consume an
	// unbounded amount of time or escape the overall scan byte budget.
	for n < c.info.Size() {
		if err = ctx.Err(); err != nil {
			return "", n, err
		}
		want := min(int64(len(buf)), c.info.Size()-n)
		got, e := io.ReadFull(f, buf[:want])
		if got > 0 {
			h.Write(buf[:got])
			n += int64(got)
		}
		if e != nil {
			if errors.Is(e, io.EOF) || errors.Is(e, io.ErrUnexpectedEOF) {
				return "", n, errHealthUnstable
			}
			return "", n, e
		}
	}
	after, err := f.Stat()
	if err != nil || !localfile.SameTrackFile(before, after) {
		return "", n, errHealthUnstable
	}
	latest, err := healthCandidateInfo(root, c)
	if err != nil || !localfile.SameTrackFile(before, latest) {
		return "", n, errHealthUnstable
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

var errHealthUnstable = errors.New("file changed during duplicate scan")

// scanLibraryHealth is synchronous so the UI can own a single cancellable
// worker. It never mutates source files, starts playback, sends hashes or
// other data, or uses remote media. Candidates are grouped by size before
// hashing; most unique music files require only a stat, not a content read.
func scanLibraryHealth(ctx context.Context, root string, tracks map[string]track, limits healthScanLimits) (libraryHealthReport, error) {
	var roots []string
	if root != "" {
		roots = []string{root}
	}
	return scanLibraryHealthRoots(ctx, roots, tracks, limits)
}

type healthRootScope struct {
	logical, resolved string
	info              fs.FileInfo
	handle            *os.Root
	err               error
}

func scanLibraryHealthRoots(ctx context.Context, roots []string, tracks map[string]track, limits healthScanLimits) (libraryHealthReport, error) {
	return scanLibraryHealthRootSnapshot(ctx, roots, nil, tracks, limits)
}
func scanLibraryHealthRootSnapshot(ctx context.Context, roots []string, blocked map[string]bool, tracks map[string]track, limits healthScanLimits) (libraryHealthReport, error) {
	var report libraryHealthReport
	if limits.MaxFiles <= 0 || limits.MaxFiles > healthDefaultMaxFiles {
		limits.MaxFiles = healthDefaultMaxFiles
	}
	if limits.MaxHashBytes <= 0 || limits.MaxHashBytes > healthDefaultMaxHashBytes {
		limits.MaxHashBytes = healthDefaultMaxHashBytes
	}
	if limits.MaxFileBytes <= 0 || limits.MaxFileBytes > healthDefaultMaxFileBytes {
		limits.MaxFileBytes = healthDefaultMaxFileBytes
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	scopes := make([]healthRootScope, 0, len(roots))
	seenRoots := map[string]bool{}
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return libraryHealthReport{}, err
		}
		if root == "" || localfile.IsUNC(root) || !filepath.IsAbs(root) {
			report.UnavailableRoots++
			report.Partial = true
			continue
		}
		logical := filepath.Clean(root)
		if seenRoots[logical] {
			continue
		}
		seenRoots[logical] = true
		scope := healthRootScope{logical: logical}
		if blocked[logical] {
			scope.err = errors.New("music folder unavailable in current index")
			report.UnavailableRoots++
			report.Partial = true
			scopes = append(scopes, scope)
			continue
		}
		resolved, err := filepath.EvalSymlinks(logical)
		scope.resolved = resolved
		if err == nil {
			scope.info, err = os.Stat(resolved)
		}
		if err == nil {
			for _, previous := range scopes {
				if previous.handle != nil && (os.SameFile(previous.info, scope.info) || rootsOverlap(previous.resolved, scope.resolved)) {
					err = errors.New("music folder aliases another configured root")
					break
				}
			}
		}
		if err == nil {
			scope.handle, err = os.OpenRoot(resolved)
		}
		if err != nil {
			scope.err = err
			report.UnavailableRoots++
			report.Partial = true
		} else {
			defer scope.handle.Close()
		}
		scopes = append(scopes, scope)
	}

	paths := make([]string, 0, len(tracks))
	for path := range tracks {
		if filepath.IsAbs(path) && !localfile.IsUNC(path) && musicFile(path) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	if len(paths) > limits.MaxFiles {
		report.Skipped += len(paths) - limits.MaxFiles
		report.Partial = true
		paths = paths[:limits.MaxFiles]
	}
	sizes := map[int64][]healthCandidate{}
	metadata := map[string][]string{}
	seen := map[string]bool{}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return libraryHealthReport{}, err
		}
		if seen[filepath.Clean(path)] {
			continue
		}
		seen[filepath.Clean(path)] = true
		c := healthCandidate{path: path}
		// Legacy nested roots use the most-specific logical owner. An
		// unavailable root is still an owner: never fall back to raw paths.
		var owner *healthRootScope
		for i := range scopes {
			scope := &scopes[i]
			if rel, e := filepath.Rel(scope.logical, path); e == nil && filepath.IsLocal(rel) && rel != "." {
				if owner == nil || len(scope.logical) > len(owner.logical) {
					owner = scope
					c.rel = rel
				}
			}
		}
		if owner != nil {
			if owner.err != nil {
				if errors.Is(owner.err, fs.ErrNotExist) {
					report.Missing++
				} else {
					report.Unreadable++
				}
				continue
			}
			c.handle = owner.handle
		}
		info, err := healthCandidateInfo(c.handle, c)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				report.Missing++
			} else {
				report.Unreadable++
			}
			continue
		}
		if !info.Mode().IsRegular() {
			report.Skipped++
			continue
		}
		if info.Size() <= 0 {
			report.Unreadable++
			continue
		}
		c.info = info
		report.Scanned++
		sizes[info.Size()] = append(sizes[info.Size()], c)
		if key := healthMetadataKey(tracks[path]); key != "" {
			metadata[key] = append(metadata[key], path)
		}
	}
	// Deterministic smallest size first gets useful results within a budget,
	// even on enormous libraries with a matching set of long recordings.
	sizeKeys := make([]int64, 0, len(sizes))
	for size, group := range sizes {
		if len(group) > 1 {
			sizeKeys = append(sizeKeys, size)
		}
	}
	slices.Sort(sizeKeys)
	buf := make([]byte, 128<<10)
	exactKey := map[string]string{}
	for _, size := range sizeKeys {
		group := sizes[size]
		hashes := map[string][]healthCandidate{}
		for _, c := range group {
			if err := ctx.Err(); err != nil {
				return libraryHealthReport{}, err
			}
			if size > limits.MaxFileBytes || size > limits.MaxHashBytes-report.HashedBytes {
				report.Partial = true
				report.Skipped++
				continue
			}
			hash, n, err := healthHash(ctx, c.handle, c, buf)
			report.HashedBytes += n
			if err != nil {
				if ctx.Err() != nil {
					return libraryHealthReport{}, ctx.Err()
				}
				if errors.Is(err, errHealthUnstable) {
					report.Unstable++
				} else {
					report.Unreadable++
				}
				continue
			}
			hashes[hash] = append(hashes[hash], c)
		}
		for hash, match := range hashes {
			if len(match) < 2 {
				continue
			}
			g := healthDuplicateGroup{Size: size}
			var distinct []fs.FileInfo
			countDistinct := len(match) <= 500
			for _, c := range match {
				latest, e := healthCandidateInfo(c.handle, c)
				if e != nil || !localfile.SameTrackFile(c.info, latest) {
					report.Unstable++
					continue
				}
				g.Paths = append(g.Paths, c.path)
				if !countDistinct {
					continue
				}
				seen := false
				for _, previous := range distinct {
					if os.SameFile(previous, c.info) {
						seen = true
						break
					}
				}
				if !seen {
					distinct = append(distinct, c.info)
				}
			}
			if len(g.Paths) < 2 {
				continue
			}
			g.DistinctFiles = len(distinct)
			if !countDistinct {
				g.DistinctFiles = -1
			}
			for _, path := range g.Paths {
				exactKey[path] = hash
			}
			report.Exact = append(report.Exact, g)
		}
	}
	for _, group := range metadata {
		if len(group) < 2 {
			continue
		}
		// Don't list the same group twice if every member is already exact.
		key := exactKey[group[0]]
		allExact := key != ""
		for _, path := range group[1:] {
			allExact = allExact && exactKey[path] == key
		}
		if !allExact {
			report.Possible = append(report.Possible, healthDuplicateGroup{Paths: group})
		}
	}
	order := func(a, b healthDuplicateGroup) int { return strings.Compare(a.Paths[0], b.Paths[0]) }
	slices.SortFunc(report.Exact, order)
	slices.SortFunc(report.Possible, order)
	for _, scope := range scopes {
		if scope.handle == nil {
			continue
		}
		info, err := os.Stat(scope.logical)
		if err != nil || !os.SameFile(scope.info, info) {
			return libraryHealthReport{}, errHealthUnstable
		}
	}

	if err := ctx.Err(); err != nil {
		return libraryHealthReport{}, err
	}
	return report, nil
}
