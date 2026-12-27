package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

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
