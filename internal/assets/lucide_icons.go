package assets

import (
	"bytes"
	"embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Lucide's original SVG files, pinned in third_party/lucide/COMMIT.
// The full upstream license (including MIT notices for Feather-derived
// icons) is embedded in the executable as well as distributed in licenses/.
//
//go:embed third_party/lucide/icons/*.svg licenses/lucide.txt
var LucideFiles embed.FS

// Logical names remain the same as the existing UI accessibility labels.
var LucideNames = map[string]string{
	"Nada": "audio-lines", "Sidebar": "menu", "Library": "library",
	"Liked Songs": "heart", "Theme": "moon", "Refresh": "refresh-cw",
	"Play": "play", "Pause": "pause", "Previous": "skip-back", "Next": "skip-forward",
	"Home": "house", "Search": "search", "Folder": "folder", "Queue": "list-music",
	"Chevron": "chevron-down", "Add": "plus", "Close": "x",
	"Repeat one": "repeat-1", "Repeat": "repeat", "Shuffle": "shuffle",
	"Import": "download", "History": "clock-arrow-left", "Volume": "volume-2",
	"Command": "terminal", "Sleep": "clock", "Pencil": "pencil",
	"Sort up": "chevron-up", "Sort down": "chevron-down", "Playlist": "list", "Grip": "grip-vertical",
	"Expand": "maximize", "Remove": "minus", "Settings": "sliders-horizontal",
	"Lyrics": "text-align-start", "More": "ellipsis", "Check": "check",
	"Artists": "user-round", "Albums": "disc-3", "Collections back": "chevron-left",
	"Onboarding back": "arrow-left", "Show secret": "eye", "Hide secret": "eye-off", "Bookmark": "bookmark", "Link": "link", "Lock": "lock",
	"Forward": "chevron-right", "Mini player": "picture-in-picture-2",
	"Restore player": "maximize-2", "Mini pin": "pin",
}

func ReadLucide(name string) []byte {
	data, err := LucideFiles.ReadFile("third_party/lucide/icons/" + name + ".svg")
	if err != nil {
		panic(fmt.Errorf("embedded Lucide icon %s: %w", name, err))
	}
	return data
}

func FilledLucideHeart() []byte {
	// Change only the fill of the exact shipped outline geometry.
	// The original heart.svg remains byte-for-byte upstream.
	return bytes.Replace(ReadLucide("heart"), []byte(`fill="none"`), []byte(`fill="currentColor"`), 1)
}

func loadLucideSymbols() map[string]*ui.SVG {
	result := make(map[string]*ui.SVG, len(LucideNames)+1)
	for key, name := range LucideNames {
		result[key] = ui.MustParseSVG(ReadLucide(name))
	}
	result["Filled"] = ui.MustParseSVG(FilledLucideHeart())
	return result
}

// The wordmark and monogram remain Nada's original separate identity assets.
var Symbols = loadLucideSymbols()
