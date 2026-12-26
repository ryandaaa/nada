package main

import (
	"container/heap"
	"path/filepath"
	"slices"
	"strings"
)

const libraryDiagnosticLimit = 500

type libraryIssueKind string

const (
	libraryIssueDecoder   libraryIssueKind = "decoder"
	libraryIssueExtension libraryIssueKind = "extension"
)

type libraryScanIssue struct {
	Path, Root string
	Kind       libraryIssueKind
}
type libraryScanDiagnostics struct {
	Total, Invalid, UnsupportedExtensions int
	ScannedRoots                          int
	UnavailableRoots                      []string
	Items                                 []libraryScanIssue
}

// These are audio-specific extensions not admitted by this build. We do
// not inspect their bytes or infer a codec from their filename.
func unsupportedAudioExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".aac", ".opus", ".wma", ".ape", ".alac", ".m4b", ".m4p", ".mp2", ".mpa", ".mpga", ".ac3", ".eac3", ".dts", ".amr", ".awb", ".wv", ".tta", ".tak", ".dsf", ".dff", ".caf", ".au", ".snd", ".ra", ".mka", ".weba", ".oga", ".spx":
		return true
	}
	return false
}
func libraryAudioCandidate(path string) bool {
	return musicFile(path) || unsupportedAudioExtension(path)
}

func compareLibraryIssue(a, b libraryScanIssue) int {
	if n := strings.Compare(a.Path, b.Path); n != 0 {
		return n
	}
	return strings.Compare(a.Root, b.Root)
}

// Keep the lexicographically first limited list without materializing a
// second slice of every rejected file. Exact counters are independent.
type libraryIssueHeap []libraryScanIssue

func (h libraryIssueHeap) Len() int           { return len(h) }
func (h libraryIssueHeap) Less(i, j int) bool { return compareLibraryIssue(h[i], h[j]) > 0 }
func (h libraryIssueHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *libraryIssueHeap) Push(v any)        { *h = append(*h, v.(libraryScanIssue)) }
func (h *libraryIssueHeap) Pop() any {
	a := *h
	last := a[len(a)-1]
	a[len(a)-1] = libraryScanIssue{}
	*h = a[:len(a)-1]
	return last
}

// Report only successful current scans. Cached offline metadata is useful
// for resume references, but cannot establish present readability/validity.
func collectLibraryScanDiagnostics(roots []string, indexes map[string]libraryIndex, statuses []libraryRootStatus, limit int) libraryScanDiagnostics {
	var out libraryScanDiagnostics
	limit = max(0, min(limit, libraryDiagnosticLimit))
	available := map[string]bool{}
	for _, s := range statuses {
		available[s.Root] = s.Available
	}
	retained := make(libraryIssueHeap, 0, limit)
	for _, root := range roots {
		if !available[root] {
			out.UnavailableRoots = append(out.UnavailableRoots, root)
			continue
		}
		out.ScannedRoots++
		for path, row := range indexes[root] {
			kind := libraryIssueKind("")
			switch {
			case unsupportedAudioExtension(path):
				kind = libraryIssueExtension
				out.UnsupportedExtensions++
			case musicFile(path) && !publishableTrack(path, row.track):
				kind = libraryIssueDecoder
				out.Invalid++
			default:
				continue
			}
			out.Total++
			if limit == 0 {
				continue
			}
			issue := libraryScanIssue{Path: path, Root: root, Kind: kind}
			if retained.Len() < limit {
				heap.Push(&retained, issue)
			} else if compareLibraryIssue(issue, retained[0]) < 0 {
				retained[0] = issue
				heap.Fix(&retained, 0)
			}
		}
	}
	slices.SortFunc(retained, compareLibraryIssue)
	out.Items = []libraryScanIssue(retained)
	return out
}

func (i libraryScanIssue) reason() string {
	if i.Kind == libraryIssueExtension {
		return "File extension not supported by this build"
	}
	return "Could not read or decode audio (invalid data or unsupported codec)"
}

// Use a root-relative display path to avoid repeating long mount prefixes
// on every row. The native tooltip always exposes the exact absolute path.
func (i libraryScanIssue) displayPath() string {
	if rel, err := filepath.Rel(i.Root, i.Path); err == nil && filepath.IsLocal(rel) {
		return filepath.Join(filepath.Base(i.Root), rel)
	}
	return i.Path
}
