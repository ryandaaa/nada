package app

import (
	"nada/internal/localfile"
	"path/filepath"
	"strings"
)

type backupIndex struct {
	byRef, byKey                 map[string]string
	ambiguousRefs, ambiguousKeys map[string]bool
	unavailableKeys              map[string]bool
}

func (a *app) backupIndex() backupIndex {
	out := backupIndex{byRef: map[string]string{}, byKey: map[string]string{}, ambiguousRefs: map[string]bool{}, ambiguousKeys: map[string]bool{}, unavailableKeys: map[string]bool{}}
	roots := a.activeLibraryRoots()
	// Collect all possible indexed root-relative refs before exporting or
	// resolving any. A duplicate relative path in a different root must
	// never silently resolve to whichever folder happens to be first.
	preferred := map[string]string{}
	for _, k := range a.paths {
		if _, ok := a.songs[k]; !ok || strings.HasPrefix(k, "tg:") || localfile.IsUNC(k) || !musicFile(k) || !filepath.IsAbs(k) {
			continue
		}
		owner := extraFolderRoot(roots, k)
		if a.libraryRootUnavailable(k) {
			out.unavailableKeys[k] = true
		}
		for _, root := range roots {
			if localfile.IsUNC(root) {
				continue
			}
			ref, e := filepath.Rel(root, k)
			if e != nil || !filepath.IsLocal(ref) {
				continue
			}
			ref = filepath.ToSlash(ref)
			if !validBackupRef(ref) {
				continue
			}
			if root == owner {
				preferred[k] = ref
			}
			if out.ambiguousRefs[ref] {
				continue
			}
			if prior, ok := out.byRef[ref]; ok && prior != k {
				delete(out.byRef, ref)
				out.ambiguousRefs[ref] = true
				continue
			}
			out.byRef[ref] = k
		}
	}
	for k, ref := range preferred {
		if out.ambiguousRefs[ref] {
			out.ambiguousKeys[k] = true
			continue
		}
		if out.byRef[ref] == k {
			out.byKey[k] = ref
		}
	}
	return out
}
func (idx backupIndex) ref(k string) (string, bool) {
	v, ok := idx.byKey[k]
	return v, ok && !idx.unavailableKeys[k] && m3uTrackAvailable(k)
}
func (idx backupIndex) resolve(ref string) (string, bool) {
	if !validBackupRef(ref) {
		return "", false
	}
	k, ok := idx.byRef[ref]
	return k, ok && !idx.unavailableKeys[k] && m3uTrackAvailable(k)
}
