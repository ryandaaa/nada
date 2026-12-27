package app

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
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
