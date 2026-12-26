package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	nadaBackupVersion    = 1
	nadaBackupFormat     = "Nada-library"
	maxBackupBytes       = 32 << 20
	maxBackupAssetsBytes = 20 << 20
	maxBackupAssets      = 128
	maxBackupImagePixels = 48_000_000
	maxBackupPlaylists   = 1000
	maxBackupRefs        = 100_000
	maxBackupTracks      = 50_000
)

type nadaBackup struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	Playlists []backupPlaylist  `json:"playlists,omitempty"`
	Likes     []string          `json:"likes,omitempty"`
	Tracks    []backupTrack     `json:"tracks,omitempty"`
	Assets    map[string][]byte `json:"assets,omitempty"`
}
type backupPlaylist struct {
	Name        string   `json:"name"`
	SmartQuery  string   `json:"smartQuery,omitempty"`
	Description string   `json:"description,omitempty"`
	Songs       []string `json:"songs,omitempty"`
	Cover       string   `json:"cover,omitempty"`
	Offset      float64  `json:"offset,omitempty"`
}
type backupTrack struct {
	Path        string            `json:"path"`
	Metadata    *metadataOverride `json:"metadata,omitempty"`
	Lyrics      string            `json:"lyrics,omitempty"`
	LyricOffset *int              `json:"lyricOffset,omitempty"`
}
type backupReport struct {
	playlists, likes, edits, lyrics, offsets, assets      int
	skippedRefs, skippedAssets, conflicts, duplicateLists int
	smartPlaylists, renamedLists, ambiguousRefs           int
}

func (r backupReport) overview(verb string) string {
	playlists := fmt.Sprintf("%d playlists", r.playlists)
	if r.smartPlaylists > 0 {
		playlists += fmt.Sprintf(" (%d smart)", r.smartPlaylists)
	}
	return fmt.Sprintf("%s %s, %d liked tracks, %d metadata edits, %d lyric imports, %d lyric offsets, and %d included artwork/text files.", verb, playlists, r.likes, r.edits, r.lyrics, r.offsets, r.assets)
}
func (r backupReport) detail() string {
	detail := fmt.Sprintf("%d unavailable, nonlocal or ambiguous references and %d unavailable assets skipped. %d existing edits kept; %d identical playlists skipped.", r.skippedRefs, r.skippedAssets, r.conflicts, r.duplicateLists)
	if r.ambiguousRefs > 0 {
		detail += fmt.Sprintf(" %d references matched multiple library roots and were not guessed.", r.ambiguousRefs)
	}
	if r.renamedLists > 0 {
		detail += fmt.Sprintf(" %d name conflicts imported as separate playlists.", r.renamedLists)
	}
	if r.smartPlaylists > 0 {
		detail += " Smart playlists contain their saved rules, not a snapshot of tracks."
	}
	return detail
}

// An archive carries only portable root-relative paths, not the old user's
// home folder or account identifiers. A path is validated before looking it
// up in an already-indexed local library. No archive string is passed to
// os.Open or used as a new filesystem target.
func validBackupRef(v string) bool {
	if v == "" || len(v) > 4096 || !utf8.ValidString(v) || strings.HasPrefix(v, "/") || strings.ContainsAny(v, "\\:\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(v, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}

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
		if _, ok := a.songs[k]; !ok || strings.HasPrefix(k, "tg:") || uncPath(k) || !musicFile(k) || !filepath.IsAbs(k) {
			continue
		}
		owner := extraFolderRoot(roots, k)
		if a.libraryRootUnavailable(k) {
			out.unavailableKeys[k] = true
		}
		for _, root := range roots {
			if uncPath(root) {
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

func validBackupArt(name string) bool {
	return len(name) == 68 && strings.HasSuffix(name, ".img") && strings.Trim(name[:64], "0123456789abcdef") == ""
}
func backupAssetName(data []byte, ext string) string {
	return fmt.Sprintf("%x%s", sha256.Sum256(data), ext)
}
func backupImagePixels(data []byte) (int64, error) {
	if len(data) == 0 || len(data) > maxMetadataArtwork {
		return 0, errors.New("Artwork exceeds Nada's image limit.")
	}
	cfg, kind, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || (kind != "jpeg" && kind != "png") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
		return 0, errors.New("Backup contains invalid artwork.")
	}
	return int64(cfg.Width) * int64(cfg.Height), nil
}

func backupText(v string, max int, oneLine bool) bool {
	if !utf8.ValidString(v) || len(v) > max || strings.ContainsRune(v, 0) {
		return false
	}
	if oneLine {
		for _, r := range v {
			if unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}
func validBackupMetadata(m metadataOverride) bool {
	for _, v := range []*string{m.Title, m.Artist, m.Album, m.AlbumArtist, m.Genre} {
		if v != nil && !backupText(*v, 1024, true) {
			return false
		}
	}
	return (m.Title == nil || strings.TrimSpace(*m.Title) != "") && (m.Year == nil || *m.Year >= 0 && *m.Year <= 9999) && (m.Disc == nil || *m.Disc >= 0 && *m.Disc <= 9999) && (m.Number == nil || *m.Number >= 0 && *m.Number <= 9999) && (m.Art == "" || validBackupArt(m.Art))
}

// Smart playlists are rule-only; a mixed static list and query is
// ambiguous and rejected rather than silently losing stored track references.
func validateSmartQuery(rule string) error {
	if !backupText(rule, maxLibrarySearchBytes, true) {
		return errors.New("Smart playlist rules must be one line, up to 4096 bytes.")
	}
	q := compileLibrarySearch(rule)
	if q.invalid != "" {
		return errors.New(q.invalid)
	}
	if q.empty() {
		return errors.New("Enter a search rule for the smart playlist.")
	}
	return nil
}

// Validate the complete schema and all asset hashes before a merge plan is
// built or any settings or files are changed. Total pixel decoding is also
// bounded, so a tiny compressed image collection cannot expand without limit.
func validateNadaBackup(b nadaBackup) error {
	if b.Format != nadaBackupFormat || b.Version != nadaBackupVersion {
		return errors.New("Unknown Nada backup format or version.")
	}
	if len(b.Playlists) > maxBackupPlaylists || len(b.Tracks) > maxBackupTracks || len(b.Likes) > maxBackupTracks || len(b.Assets) > maxBackupAssets {
		return errors.New("Backup exceeds library entry limits.")
	}
	used := map[string]bool{}
	refCount := len(b.Likes) + len(b.Tracks)
	names := map[string]bool{}
	validAsset := func(id string, art bool) bool {
		if id == "" {
			return true
		}
		if art && !validBackupArt(id) || !art && !validLyricName(id) {
			return false
		}
		if _, ok := b.Assets[id]; !ok {
			return false
		}
		used[id] = true
		return true
	}
	for _, p := range b.Playlists {
		name := strings.ToLower(strings.TrimSpace(p.Name))
		if name == "" || names[name] || !backupText(p.Name, 1024, true) || !backupText(p.Description, 16<<10, false) || math.IsNaN(p.Offset) || math.IsInf(p.Offset, 0) || p.Offset < 0 || p.Offset > 1 || !validAsset(p.Cover, true) {
			return errors.New("Invalid or duplicate playlist in backup.")
		}
		if p.SmartQuery != "" && (validateSmartQuery(p.SmartQuery) != nil || len(p.Songs) > 0) {
			return errors.New("Invalid smart playlist rule or mixed static tracks in backup.")
		}
		names[name] = true
		refCount += len(p.Songs)
		if refCount > maxBackupRefs {
			return errors.New("Backup has too many track references.")
		}
		seen := map[string]bool{}
		for _, ref := range p.Songs {
			if !validBackupRef(ref) || seen[ref] {
				return errors.New("Invalid or repeated playlist track reference.")
			}
			seen[ref] = true
		}
	}
	seenLikes := map[string]bool{}
	for _, ref := range b.Likes {
		if !validBackupRef(ref) || seenLikes[ref] {
			return errors.New("Invalid or repeated liked track reference.")
		}
		seenLikes[ref] = true
	}
	seenTracks := map[string]bool{}
	for _, t := range b.Tracks {
		if !validBackupRef(t.Path) || seenTracks[t.Path] || t.Metadata == nil && t.Lyrics == "" && t.LyricOffset == nil {
			return errors.New("Invalid or repeated track edit in backup.")
		}
		seenTracks[t.Path] = true
		if t.Metadata != nil && (!validBackupMetadata(*t.Metadata) || !validAsset(t.Metadata.Art, true)) {
			return errors.New("Invalid metadata override in backup.")
		}
		if !validAsset(t.Lyrics, false) || t.LyricOffset != nil && (*t.LyricOffset < -30000 || *t.LyricOffset > 30000) {
			return errors.New("Invalid lyrics or lyric delay in backup.")
		}
	}
	total := 0
	var pixels int64
	for name, data := range b.Assets {
		total += len(data)
		if len(data) == 0 || total > maxBackupAssetsBytes || !used[name] || backupAssetName(data, filepath.Ext(name)) != name {
			return errors.New("Backup contains invalid, excessive, unused, or damaged asset data.")
		}
		if validBackupArt(name) {
			area, e := backupImagePixels(data)
			if e != nil {
				return e
			}
			pixels += area
			if pixels > maxBackupImagePixels {
				return errors.New("Backup artwork exceeds the total pixel limit.")
			}
		} else if !validLyricName(name) || len(data) > maxLyricBytes || len(parseLyrics(data, filepath.Ext(name) == ".lrc").Lines) == 0 {
			return errors.New("Backup contains invalid lyric data.")
		}
	}
	// Config validation above is intentionally done first for every image.
	for name, data := range b.Assets {
		if validBackupArt(name) {
			if _, _, e := image.Decode(bytes.NewReader(data)); e != nil {
				return errors.New("Backup contains damaged artwork.")
			}
		}
	}
	return nil
}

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
		if uncPath(path) || !filepath.IsAbs(path) && m3uHasScheme(path) {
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
func encodeNadaBackup(b nadaBackup) ([]byte, error) {
	data, e := json.Marshal(b)
	if e != nil {
		return nil, e
	}
	if len(data) > maxBackupBytes {
		return nil, errors.New("Backup exceeds 32 MB.")
	}
	return data, nil
}
func readNadaBackup(path string) (nadaBackup, error) {
	var b nadaBackup
	raw, e := readBackupAsset(path, maxBackupBytes)
	if e != nil {
		return b, e
	}
	if !utf8.Valid(raw) {
		return b, errors.New("Backup must contain valid UTF-8 JSON.")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e = d.Decode(&b); e != nil {
		return b, errors.New("Invalid Nada backup JSON.")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return b, errors.New("Backup contains unexpected trailing data.")
	}
	if e = validateNadaBackup(b); e != nil {
		return b, e
	}
	return b, nil
}

func writeNadaBackup(path string, b nadaBackup) error {
	if err := validateNadaBackup(b); err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".nadabackup") {
		return errors.New("Choose a filename ending in .nadabackup.")
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("Backup destination must be a regular file.")
	}
	data, e := encodeNadaBackup(b)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".nada-backup-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if _, e = tmp.Write(data); e == nil {
		e = tmp.Sync()
	}
	if closeErr := tmp.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), path)
}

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

func (s screen) backupPreferences() {
	c := s.c
	s.head("Library backup")
	ui.Text(c, "Copy playlists, likes, local metadata, artwork and imported lyrics between Nada libraries. Audio, Telegram and listening history are excluded.").Font("Onest").FontSize(12).TextColor(s.mut)
	ui.Row(c).Gap(10).Wrap().Children(func() {
		s.action("Export backup", s.exportNadaBackup)
		s.action("Import backup", s.importNadaBackup)
	})
}
func (a *app) backupMessage(title, message, detail string, buttons []string) (bool, error) {
	cancel := -1
	if len(buttons) > 1 {
		cancel = len(buttons) - 1
	}
	r, e := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageInfo, Title: title, Message: message, Detail: detail, Buttons: buttons, DefaultButton: 0, CancelButton: cancel})
	return e == nil && r.Button == 0, e
}
func (a *app) backupError(e error) {
	if e != nil {
		a.msg = e.Error()
		mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageError, Title: "Library backup", Message: e.Error(), Buttons: []string{"OK"}})
	}
}
func (a *app) exportNadaBackup() {
	b, report, e := a.buildNadaBackup()
	if e != nil {
		a.backupError(e)
		return
	}
	yes, e := a.backupMessage("Export library backup", report.overview("Export"), report.detail()+"\nAudio files and private Telegram/account data are not included.", []string{"Continue", "Cancel"})
	if e != nil {
		a.backupError(e)
		return
	}
	if !yes {
		return
	}
	path, e := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "Export library backup", DefaultPath: "Nada-library.nadabackup", Filters: []mygo.FileFilter{{Name: "Nada backup", Extensions: []string{"nadabackup"}}}})
	if e != nil {
		a.backupError(e)
		return
	}
	if path == "" {
		return
	}
	if e = writeNadaBackup(path, b); e != nil {
		a.backupError(e)
		return
	}
	a.backupMessage("Backup exported", "Library backup saved.", "Keep the backup private if it contains personal track names or artwork.", []string{"OK"})
}
func (a *app) importNadaBackup() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Import library backup", Filters: []mygo.FileFilter{{Name: "Nada backup", Extensions: []string{"nadabackup"}}}})
	if e != nil {
		a.backupError(e)
		return
	}
	if len(paths) == 0 {
		return
	}
	b, e := readNadaBackup(paths[0])
	if e != nil {
		a.backupError(e)
		return
	}
	for {
		p, e := a.planBackupMerge(b)
		if e != nil {
			a.backupError(e)
			return
		}
		yes, e := a.backupMessage("Merge library backup", p.report.overview("Add"), p.report.detail()+"\nExisting playlists and edits are preserved. Static tracks must match uniquely in your configured music folders; smart rules use the current library.", []string{"Merge", "Cancel"})
		if e != nil {
			a.backupError(e)
			return
		}
		if !yes {
			return
		}
		// A native dialog can yield to watcher/UI callbacks. Re-plan against
		// the current index and re-confirm if the preview counts changed.
		fresh, e := a.planBackupMerge(b)
		if e != nil {
			a.backupError(e)
			return
		}
		if fresh.report != p.report {
			continue
		}
		if e = a.commitBackupMerge(fresh); e != nil {
			a.backupError(e)
			return
		}
		a.backupMessage("Backup merged", fresh.report.overview("Added"), fresh.report.detail(), []string{"OK"})
		return
	}
}
