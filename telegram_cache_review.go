package main

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// A review snapshot carries no TDLib client, auth secret, remote/unique file
// ID, mutable catalog map, audio data, or foreign-account metadata. Construct
// it on the app thread, scan once on a cancellable worker, and compare the
// returned Account/Epoch before presenting it. The UI must revalidate current
// catalog membership and path at the moment of any subsequent removal.
type telegramCacheReviewInput struct {
	dir        string
	account    int64
	epoch      uint64
	candidates []telegramCacheReviewCandidate
}
type telegramCacheReviewCandidate struct {
	track  telegramCacheReviewTrack
	record telegramRecord // only fields needed by cachedTGRecordPath
}
type telegramCacheReviewTrack struct {
	Key, Title, Artist string
}
type telegramCacheReviewEntry struct {
	Path           string // internal selection identity; never necessary as a UI label
	Size, Modified int64
	Tracks         []telegramCacheReviewTrack
}
type telegramCacheReviewResult struct {
	Account                int64
	Epoch                  uint64
	Rows                   []telegramCacheReviewEntry
	TotalBytes             int64
	CachedTracks, Rejected int
}

func makeTelegramCacheReviewInput(dir string, account int64, epoch uint64, catalog telegramCatalog, display map[string]track) (telegramCacheReviewInput, error) {
	if dir == "" || account <= 0 || account > tgMaxTDID || catalog.Account != account {
		return telegramCacheReviewInput{}, errors.New("Telegram cache review requires the current account.")
	}
	if err := validateTGCatalog(catalog, account); err != nil {
		return telegramCacheReviewInput{}, errors.New("Telegram catalog cannot be safely reviewed.")
	}
	out := telegramCacheReviewInput{dir: dir, account: account, epoch: epoch}
	for key, r := range catalog.Records {
		if r.CacheRel == "" && r.CacheSize == 0 && r.CacheModified == 0 {
			continue
		}
		t := r.Track
		if v, ok := display[key]; ok {
			t = v
		}
		title := cleanTGText(t.Title, 1024)
		if title == "" {
			title = "Untitled track"
		}
		out.candidates = append(out.candidates, telegramCacheReviewCandidate{
			track:  telegramCacheReviewTrack{Key: key, Title: title, Artist: cleanTGText(t.Artist, 1024)},
			record: telegramRecord{CacheRel: r.CacheRel, CacheSize: r.CacheSize, CacheModified: r.CacheModified, Size: r.Size},
		})
	}
	slices.SortFunc(out.candidates, func(a, b telegramCacheReviewCandidate) int { return strings.Compare(a.track.Key, b.track.Key) })
	return out, nil
}

func telegramCacheReviewPathIdentity(path string) string {
	// TDLib's cache uses native filesystem paths. Windows' ordinary path
	// semantics are case-insensitive; the validator has already rejected
	// traversal and nested symlinks. POSIX path case remains significant.
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// This function performs bounded filesystem metadata checks only. It never
// calls TDLib, walks directories, opens audio files or updates catalog/cache
// state. Cancellation is checked between each row; no partial result is
// returned when cancelled.
func scanTelegramCacheReview(ctx context.Context, input telegramCacheReviewInput) (telegramCacheReviewResult, error) {
	if input.account <= 0 || input.account > tgMaxTDID || input.dir == "" || len(input.candidates) > tgMaxRecords {
		return telegramCacheReviewResult{}, errors.New("Invalid Telegram cache review snapshot.")
	}
	if err := ctx.Err(); err != nil {
		return telegramCacheReviewResult{}, err
	}
	out := telegramCacheReviewResult{Account: input.account, Epoch: input.epoch}
	byPath := map[string]int{}
	for _, candidate := range input.candidates {
		if err := ctx.Err(); err != nil {
			return telegramCacheReviewResult{}, err
		}
		r := candidate.record
		path := cachedTGRecordPath(input.dir, r)
		if path == "" {
			out.Rejected++
			continue
		}
		id := telegramCacheReviewPathIdentity(path)
		if i, ok := byPath[id]; ok {
			// If a cache entry changed concurrently while scanning, do not
			// include contradictory metadata in the same removal group.
			if out.Rows[i].Size != r.CacheSize || out.Rows[i].Modified != r.CacheModified {
				out.Rejected++
				continue
			}
			out.Rows[i].Tracks = append(out.Rows[i].Tracks, candidate.track)
			out.CachedTracks++
			continue
		}
		if r.CacheSize > math.MaxInt64-out.TotalBytes {
			return telegramCacheReviewResult{}, errors.New("Telegram cache size exceeds the review limit.")
		}
		byPath[id] = len(out.Rows)
		out.Rows = append(out.Rows, telegramCacheReviewEntry{Path: path, Size: r.CacheSize, Modified: r.CacheModified, Tracks: []telegramCacheReviewTrack{candidate.track}})
		out.CachedTracks++
		out.TotalBytes += r.CacheSize
	}
	slices.SortFunc(out.Rows, func(a, b telegramCacheReviewEntry) int {
		switch {
		case a.Size > b.Size:
			return -1
		case a.Size < b.Size:
			return 1
		}
		if c := strings.Compare(a.Tracks[0].Title, b.Tracks[0].Title); c != 0 {
			return c
		}
		return strings.Compare(a.Tracks[0].Key, b.Tracks[0].Key)
	})
	if err := ctx.Err(); err != nil {
		return telegramCacheReviewResult{}, err
	}
	return out, nil
}
