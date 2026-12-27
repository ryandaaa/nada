package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type backupMerge struct {
	lists        []playlist
	descriptions map[string]string
	likes        map[string]bool
	metadata     map[string]metadataOverride
	lyrics       map[string]string
	offsets      map[string]int
	assets       map[string][]byte
	editedKeys   []string
	report       backupReport
}

func cloneBackupMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return maps.Clone(m)
}
func localBackupAssetPath(dir, name string) string {
	if validBackupArt(name) {
		return filepath.Join(dir, "metadata-art", name)
	}
	if validLyricName(name) {
		return filepath.Join(dir, "lyrics", name)
	}
	return ""
}
func mergedBackupMetadata(old, in metadataOverride) (metadataOverride, int) {
	out := old
	conflicts := 0
	stringField := func(dst **string, v *string) {
		if v == nil {
			return
		}
		if *dst == nil {
			*dst = v
		} else if **dst != *v {
			conflicts++
		}
	}
	stringField(&out.Title, in.Title)
	stringField(&out.Artist, in.Artist)
	stringField(&out.Album, in.Album)
	stringField(&out.AlbumArtist, in.AlbumArtist)
	stringField(&out.Genre, in.Genre)
	intField := func(dst **int, v *int) {
		if v == nil {
			return
		}
		if *dst == nil {
			*dst = v
		} else if **dst != *v {
			conflicts++
		}
	}
	intField(&out.Year, in.Year)
	intField(&out.Disc, in.Disc)
	intField(&out.Number, in.Number)
	if in.Art != "" {
		if out.Art == "" {
			out.Art = in.Art
		} else if out.Art != in.Art {
			conflicts++
		}
	}
	return out, conflicts
}
func equalBackupMetadata(a, b metadataOverride) bool {
	same := func(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	sameInt := func(a, b *int) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	return same(a.AlbumArtist, b.AlbumArtist) && sameInt(a.Disc, b.Disc) && sameInt(a.Number, b.Number) && same(a.Title, b.Title) && same(a.Artist, b.Artist) && same(a.Album, b.Album) && same(a.Genre, b.Genre) &&
		sameInt(a.Year, b.Year) && a.Art == b.Art
}
func (a *app) planBackupMerge(b nadaBackup) (backupMerge, error) {
	var p backupMerge
	if a.dir == "" {
		return p, errors.New("Nada's local settings folder is unavailable.")
	}
	if e := validateNadaBackup(b); e != nil {
		return p, e
	}
	p = backupMerge{lists: slices.Clone(a.Lists), descriptions: cloneBackupMap(a.Descriptions), likes: cloneBackupMap(a.Likes), metadata: cloneBackupMap(a.MetadataOverrides), lyrics: cloneBackupMap(a.LyricImports), offsets: cloneBackupMap(a.LyricOffsets), assets: map[string][]byte{}}
	idx := a.backupIndex()
	wantAsset := func(name string) {
		if name != "" {
			p.assets[name] = b.Assets[name]
		}
	}
	busyNames := map[string]bool{}
	for _, v := range p.lists {
		busyNames[strings.ToLower(strings.TrimSpace(v.Name))] = true
	}
	for _, v := range b.Playlists {
		name := strings.TrimSpace(v.Name)
		candidate := playlist{Name: name, SmartQuery: v.SmartQuery, Offset: v.Offset, Cover: localBackupAssetPath(a.dir, v.Cover)}
		seen := map[string]bool{}
		for _, ref := range v.Songs {
			k, ok := idx.resolve(ref)
			if !ok {
				p.report.skippedRefs++
				if idx.ambiguousRefs[ref] {
					p.report.ambiguousRefs++
				}
				continue
			}
			if seen[k] {
				continue
			}
			seen[k] = true
			candidate.Songs = append(candidate.Songs, k)
		}
		// Skip an exact duplicate, including an earlier "(Imported)" copy.
		duplicate := false
		for _, existing := range p.lists {
			if !strings.EqualFold(existing.Name, name) && !strings.HasPrefix(strings.ToLower(existing.Name), strings.ToLower(name+" (Imported")) {
				continue
			}
			if existing.SmartQuery == candidate.SmartQuery && slices.Equal(existing.Songs, candidate.Songs) && existing.Cover == candidate.Cover && existing.Offset == candidate.Offset && p.descriptions[existing.Name] == v.Description {
				duplicate = true
				break
			}
		}
		if duplicate {
			p.report.duplicateLists++
			continue
		}
		if busyNames[strings.ToLower(name)] {
			p.report.renamedLists++
			candidate.Name = name + " (Imported)"
			for i := 2; busyNames[strings.ToLower(candidate.Name)]; i++ {
				candidate.Name = fmt.Sprintf("%s (Imported %d)", name, i)
			}
		}
		busyNames[strings.ToLower(candidate.Name)] = true
		p.lists = append(p.lists, candidate)
		if v.Description != "" {
			p.descriptions[candidate.Name] = v.Description
		}
		wantAsset(v.Cover)
		p.report.playlists++
		if candidate.SmartQuery != "" {
			p.report.smartPlaylists++
		}
	}
	for _, ref := range b.Likes {
		k, ok := idx.resolve(ref)
		if !ok {
			p.report.skippedRefs++
			if idx.ambiguousRefs[ref] {
				p.report.ambiguousRefs++
			}
			continue
		}
		if !p.likes[k] {
			p.likes[k] = true
			p.report.likes++
		}
	}
	for _, v := range b.Tracks {
		k, ok := idx.resolve(v.Path)
		if !ok {
			p.report.skippedRefs++
			if idx.ambiguousRefs[v.Path] {
				p.report.ambiguousRefs++
			}
			continue
		}
		if v.Metadata != nil {
			old := p.metadata[k]
			m, conflicts := mergedBackupMetadata(old, *v.Metadata)
			p.report.conflicts += conflicts
			if !equalBackupMetadata(old, m) {
				p.metadata[k] = m
				p.editedKeys = append(p.editedKeys, k)
				p.report.edits++
			}
			if m.Art != "" && m.Art == v.Metadata.Art {
				wantAsset(m.Art)
			}
		}
		if v.Lyrics != "" {
			if current := p.lyrics[k]; current == "" {
				p.lyrics[k] = v.Lyrics
				p.report.lyrics++
				wantAsset(v.Lyrics)
			} else if current != v.Lyrics {
				p.report.conflicts++
			} else {
				wantAsset(v.Lyrics)
			}
		}
		if v.LyricOffset != nil {
			if off, exists := p.offsets[k]; !exists {
				p.offsets[k] = *v.LyricOffset
				p.report.offsets++
			} else if off != *v.LyricOffset {
				p.report.conflicts++
			}
		}
	}
	p.report.assets = len(p.assets)
	return p, nil
}

// Assets are content-addressed under the local settings directory. Existing
// bytes must match exactly; never replace an unrelated file or traverse a
// symlinked asset directory. The final name is exclusive, and only newly
// written assets are eligible for rollback.
func createBackupAsset(path string, data []byte) (bool, error) {
	if path == "" {
		return false, errors.New("Invalid asset destination.")
	}
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return false, e
	}
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("Unsafe backup asset directory.")
	}
	existing := func() (bool, error) {
		if info, e := os.Lstat(path); e == nil {
			if !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
				return false, errors.New("Conflicting local backup asset.")
			}
			old, e := readBackupAsset(path, len(data))
			if e != nil || !bytes.Equal(old, data) {
				return false, errors.New("Conflicting local backup asset.")
			}
			return true, nil
		} else if !os.IsNotExist(e) {
			return false, e
		}
		return false, nil
	}
	if found, e := existing(); found || e != nil {
		return false, e
	}
	tmp, e := os.CreateTemp(dir, ".import-")
	if e != nil {
		return false, e
	}
	defer os.Remove(tmp.Name())
	if _, e = tmp.Write(data); e == nil {
		e = tmp.Sync()
	}
	if closeErr := tmp.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return false, e
	}
	if e = os.Link(tmp.Name(), path); e == nil {
		return true, nil
	}
	if found, check := existing(); found || check != nil {
		return false, check
	}
	// Some filesystems do not implement hard links. Exclusive create
	// preserves existing files; no state references this file until commit.
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return false, e
	}
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(path)
		return false, e
	}
	return true, nil
}
func (a *app) commitBackupMerge(p backupMerge) error {
	if a.dir == "" {
		return errors.New("Nada's local settings folder is unavailable.")
	}
	var created []string
	rollbackAssets := func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}
	for name, data := range p.assets {
		path := localBackupAssetPath(a.dir, name)
		createdNow, e := createBackupAsset(path, data)
		if e != nil {
			rollbackAssets()
			return e
		}
		if createdNow {
			created = append(created, path)
		}
	}
	prev, oldMsg := a.settings, a.msg
	a.Lists, a.Descriptions, a.Likes = p.lists, p.descriptions, p.likes
	a.MetadataOverrides, a.LyricImports, a.LyricOffsets = p.metadata, p.lyrics, p.offsets
	a.msg = ""
	a.saveSync()
	if a.msg != "" {
		e := errors.New(a.msg)
		a.settings, a.msg = prev, oldMsg
		rollbackAssets()
		return e
	}
	a.msg = oldMsg
	for _, k := range p.editedKeys {
		if _, ok := a.songs[k]; ok {
			a.setOriginalTrack(k, a.originalTrack(k))
			a.refreshMetadataArt(k)
		}
	}
	a.invalidateHealth()
	a.invalidateCollections()
	if a.panel == "Track details" && slices.Contains(p.editedKeys, a.detailKey) {
		a.inspectTrack(a.detailKey)
	}
	if a.Last != "" {
		a.loadLyrics(a.Last, a.lyricSourcePath(a.Last))
	}
	a.cached = false
	a.refresh()
	return nil
}
