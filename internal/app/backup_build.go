package app

import (
	"bytes"
	"errors"
	"image"
	"io"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type backupAssetBuilder struct {
	assets map[string][]byte
	total  int
	pixels int64
}

func (v *backupAssetBuilder) add(data []byte, ext string) (string, error) {
	name := backupAssetName(data, ext)
	if _, ok := v.assets[name]; ok {
		return name, nil
	}
	if len(v.assets) >= maxBackupAssets || v.total+len(data) > maxBackupAssetsBytes {
		return "", errors.New("Backup exceeds embedded asset size limit (20 MB).")
	}
	if ext == ".img" {
		area, e := backupImagePixels(data)
		if e != nil {
			return "", e
		}
		if v.pixels+area > maxBackupImagePixels {
			return "", errors.New("Backup artwork exceeds the total pixel limit.")
		}
		v.pixels += area
	}
	v.total += len(data)
	v.assets[name] = data
	return name, nil
}
func readBackupAsset(path string, limit int) ([]byte, error) {
	if info, e := os.Lstat(path); e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > int64(limit) {
		return nil, errors.New("Unavailable or oversized backup asset.")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > int64(limit) {
		return nil, errors.New("Unavailable or oversized backup asset.")
	}
	data, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil {
		return nil, e
	}
	if len(data) > limit {
		return nil, errors.New("Backup asset too large.")
	}
	return data, nil
}

func (a *app) buildNadaBackup() (nadaBackup, backupReport, error) {
	b := nadaBackup{Format: nadaBackupFormat, Version: nadaBackupVersion, Assets: map[string][]byte{}}
	assets := backupAssetBuilder{assets: b.Assets}
	var report backupReport
	idx := a.backupIndex()
	if len(a.Lists) > maxBackupPlaylists {
		return b, report, errors.New("Too many playlists for this backup format.")
	}
	addImage := func(path, expected string) (string, error) {
		if localfile.IsUNC(path) || !filepath.IsAbs(path) && m3uHasScheme(path) {
			report.skippedAssets++
			return "", nil
		}
		data, e := readBackupAsset(path, maxMetadataArtwork)
		if e != nil || expected != "" && backupAssetName(data, ".img") != expected {
			report.skippedAssets++
			return "", nil
		}
		name := backupAssetName(data, ".img")
		if _, has := assets.assets[name]; has {
			return name, nil
		}
		if area, e := backupImagePixels(data); e != nil {
			report.skippedAssets++
			return "", nil
		} else if assets.pixels+area > maxBackupImagePixels {
			return "", errors.New("Backup artwork exceeds the total pixel limit.")
		}
		if _, _, e = image.Decode(bytes.NewReader(data)); e != nil {
			report.skippedAssets++
			return "", nil
		}
		return assets.add(data, ".img")
	}
	refCount := 0
	for _, p := range a.Lists {
		pl := backupPlaylist{Name: p.Name, SmartQuery: p.SmartQuery, Description: a.Descriptions[p.Name], Offset: p.Offset}
		if pl.SmartQuery != "" {
			if validateSmartQuery(pl.SmartQuery) != nil || len(p.Songs) > 0 {
				return b, report, errors.New("Cannot export a smart playlist with an invalid rule or static tracks.")
			}
			report.smartPlaylists++
		}
		if p.Cover != "" {
			var e error
			pl.Cover, e = addImage(p.Cover, "")
			if e != nil {
				return b, report, e
			}
		}
		seen := map[string]bool{}
		for _, k := range p.Songs {
			ref, ok := idx.ref(k)
			if !ok {
				report.skippedRefs++
				if idx.ambiguousKeys[k] {
					report.ambiguousRefs++
				}
				continue
			}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			pl.Songs = append(pl.Songs, ref)
			refCount++
			if refCount > maxBackupRefs {
				return b, report, errors.New("Too many track references for backup.")
			}
		}
		b.Playlists = append(b.Playlists, pl)
		report.playlists++
	}
	for k, on := range a.Likes {
		if !on {
			continue
		}
		if ref, ok := idx.ref(k); ok {
			b.Likes = append(b.Likes, ref)
			report.likes++
		} else {
			report.skippedRefs++
			if idx.ambiguousKeys[k] {
				report.ambiguousRefs++
			}
		}
	}
	slices.Sort(b.Likes)
	b.Likes = slices.Compact(b.Likes)
	keys := map[string]bool{}
	for k := range a.MetadataOverrides {
		keys[k] = true
	}
	for k := range a.LyricImports {
		keys[k] = true
	}
	for k := range a.LyricOffsets {
		keys[k] = true
	}
	if len(keys) > maxBackupTracks {
		return b, report, errors.New("Too many track edits for this backup format.")
	}
	for k := range keys {
		ref, ok := idx.ref(k)
		if !ok {
			report.skippedRefs++
			if idx.ambiguousKeys[k] {
				report.ambiguousRefs++
			}
			continue
		}
		entry := backupTrack{Path: ref}
		if m, ok := a.MetadataOverrides[k]; ok {
			if m.Art != "" {
				if validBackupArt(m.Art) && a.dir != "" {
					var e error
					m.Art, e = addImage(filepath.Join(a.dir, "metadata-art", m.Art), m.Art)
					if e != nil {
						return b, report, e
					}
				} else {
					m.Art = ""
					report.skippedAssets++
				}
			}
			if !metadataEmpty(m) {
				entry.Metadata = &m
				report.edits++
			}
		}
		if name := a.LyricImports[k]; name != "" {
			if validLyricName(name) && a.dir != "" {
				data, e := readBackupAsset(filepath.Join(a.dir, "lyrics", name), maxLyricBytes)
				if e == nil && backupAssetName(data, filepath.Ext(name)) == name && len(parseLyrics(data, filepath.Ext(name) == ".lrc").Lines) > 0 {
					entry.Lyrics, e = assets.add(data, filepath.Ext(name))
					if e != nil {
						return b, report, e
					}
					report.lyrics++
				} else {
					report.skippedAssets++
				}
			} else {
				report.skippedAssets++
			}
		}
		if off, ok := a.LyricOffsets[k]; ok {
			entry.LyricOffset = &off
			report.offsets++
		}
		if entry.Metadata != nil || entry.Lyrics != "" || entry.LyricOffset != nil {
			b.Tracks = append(b.Tracks, entry)
		}
	}
	slices.SortFunc(b.Tracks, func(a, b backupTrack) int { return strings.Compare(a.Path, b.Path) })
	report.assets = len(b.Assets)
	if e := validateNadaBackup(b); e != nil {
		return b, report, e
	}
	return b, report, nil
}
