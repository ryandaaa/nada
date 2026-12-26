package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const maxLibraryRoots = 8

type libraryRootStatus struct {
	Root                              string
	TrustedResolved, TrustedSignature string // immutable physical snapshot from the last validated scan
	Available                         bool
	IdentityChanged                   bool
	Tracks, Unsupported               int
	Error                             string
}

func cleanLibraryRoot(path string) string {
	if path == "" || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return filepath.Clean(p)
}

func rootsOverlap(a, b string) bool {
	return a != "" && b != "" && (withinRoot(a, b) || withinRoot(b, a))
}
func sameLogicalRoot(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}

// Retain offline paths; normalizing configuration must never depend on a
// currently mounted disk. Lexical overlaps are rejected; resolved aliases
// are checked again by the watcher whenever a volume comes online.
func normalizedLibraryRoots(root string, additional []string) []string {
	out := make([]string, 0, min(maxLibraryRoots, len(additional)+1))
	for _, raw := range append([]string{root}, additional...) {
		path := cleanLibraryRoot(raw)
		if path == "" {
			continue
		}
		if slices.ContainsFunc(out, func(old string) bool { return rootsOverlap(old, path) }) {
			continue
		}
		out = append(out, path)
		if len(out) == maxLibraryRoots {
			break
		}
	}
	return out
}
func (a *app) activeLibraryRoots() []string { return normalizedLibraryRoots(a.Root, a.AdditionalRoots) }

func (a *app) libraryRootForPath(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	var best string
	for _, root := range a.activeLibraryRoots() {
		if len(root) > len(best) && withinRoot(root, path) {
			best = root
		}
	}
	return best
}
func (a *app) libraryRootUnavailable(path string) bool {
	// Called on queue redraw/advance for every candidate. Avoid allocating a
	// normalized root list per track; statuses are already normalized.
	for _, s := range a.libraryRootStatuses {
		if !s.Available && withinRoot(s.Root, path) {
			return true
		}
	}
	return false
}
func (a *app) normalizeLibraryRootSettings() {
	roots := a.activeLibraryRoots()
	a.Root = ""
	a.AdditionalRoots = nil
	if len(roots) > 0 {
		a.Root = roots[0]
		a.AdditionalRoots = slices.Clone(roots[1:])
	}
}

func resolvedLibraryRoot(path string) (string, os.FileInfo, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, errors.New("Choose a folder, not a file.")
	}
	return resolved, info, nil
}

// The selected path is logical, but a mounted filesystem can disappear
// leaving an ordinary empty directory at exactly the same path. Device/file
// identity is therefore compared between successful scans, not merely during
// a single walk. A persisted signature survives restart.
type libraryRootIdentity struct {
	resolved, signature string
	info                os.FileInfo
}

func currentLibraryRootIdentity(path string) (libraryRootIdentity, error) {
	resolved, info, err := resolvedLibraryRoot(path)
	if err != nil {
		return libraryRootIdentity{}, err
	}
	return libraryRootIdentity{resolved: resolved, signature: rootPhysicalSignature(resolved, info), info: info}, nil
}
func (trusted libraryRootIdentity) sameLocation(current libraryRootIdentity) bool {
	if trusted.resolved == "" {
		return true
	}
	if current.resolved == "" || !sameLogicalRoot(trusted.resolved, current.resolved) {
		return false
	}
	if trusted.signature != "" && trusted.signature != current.signature {
		return false
	}
	return trusted.info == nil || current.info == nil || os.SameFile(trusted.info, current.info)
}

// configureLibraryRoot changes only preferences, so startup CLI handling can
// use it before creating the UI worker. The user-selected logical path is
// retained even when the root itself is a symlink.
func (a *app) configureLibraryRoot(raw string) (bool, error) {
	path := cleanLibraryRoot(raw)
	if path == "" {
		return false, errors.New("Choose a valid music folder.")
	}
	roots := a.activeLibraryRoots()
	for _, old := range roots {
		if sameLogicalRoot(old, path) {
			return false, nil
		}
	}
	if len(roots) >= maxLibraryRoots {
		return false, fmt.Errorf("Up to %d music folders are supported.", maxLibraryRoots)
	}
	actual, info, err := resolvedLibraryRoot(path)
	if err != nil {
		return false, fmt.Errorf("Music folder unavailable: %w", err)
	}
	for _, old := range roots {
		if rootsOverlap(old, path) {
			return false, errors.New("Music folders cannot overlap.")
		}
		if target, other, err := resolvedLibraryRoot(old); err == nil && (rootsOverlap(target, actual) || os.SameFile(info, other)) {
			return false, errors.New("That location overlaps an existing music folder.")
		}
	}
	roots = append(roots, path)
	a.Root = roots[0]
	a.AdditionalRoots = slices.Clone(roots[1:])
	return true, nil
}

func (a *app) addLibraryRoot(path string) error {
	changed, err := a.configureLibraryRoot(path)
	if err != nil {
		return err
	}
	if changed {
		a.save()
		a.reloadWithCache(true)
	}
	return nil
}

func (a *app) removeConfiguredLibraryRoot(path string) bool {
	roots := a.activeLibraryRoots()
	path = cleanLibraryRoot(path)
	if len(roots) <= 1 || path == "" {
		return false
	}
	index := slices.IndexFunc(roots, func(root string) bool { return sameLogicalRoot(root, path) })
	if index < 0 {
		return false
	}
	removed := roots[index]
	roots = slices.Delete(roots, index, index+1)
	// Files imported as explicit loose tracks before the root was added
	// stay user-selected. Ordinary tracks opened from the removed root do
	// not accidentally reappear as loose files after the next scan.
	loose := make(map[string]bool, len(a.LooseFiles))
	for _, k := range a.LooseFiles {
		loose[k] = true
	}
	for k := range a.explicitTracks {
		if withinRoot(removed, k) && !loose[k] {
			a.forgetExplicitTrack(k)
		}
	}
	a.Root = roots[0]
	a.AdditionalRoots = slices.Clone(roots[1:])
	return true
}
func (a *app) removeLibraryRoot(path string) bool {
	if !a.removeConfiguredLibraryRoot(path) {
		return false
	}
	a.save()
	a.reloadWithCache(true)
	return true
}

// Explicit confirmation of a physically changed folder. A normal refresh
// must not silently interpret an empty mountpoint as media deletion.
func (a *app) acceptLibraryRootReplacement(root string) bool {
	root = cleanLibraryRoot(root)
	if root == "" || !slices.Contains(a.activeLibraryRoots(), root) {
		return false
	}
	for _, status := range a.libraryRootStatuses {
		if status.Root == root && status.IdentityChanged {
			identity, err := currentLibraryRootIdentity(root)
			if err != nil {
				a.msg = "Reconnect the music folder before replacing it."
				return false
			}
			a.reloadLibraryRoots(true, map[string]libraryRootIdentity{root: identity})
			return true
		}
	}
	return false
}
