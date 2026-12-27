package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMultiRootSettingsNative(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.Root = filepath.Join(string(filepath.Separator), "home", "demo", "Music")
	a.AdditionalRoots = []string{filepath.Join(string(filepath.Separator), "media", "demo", "Records"), filepath.Join(string(filepath.Separator), "media", "demo", "Archive")}
	// Use local fixture paths only in the headless render, never scan them.
	roots := a.activeLibraryRoots()
	if len(roots) != 3 {
		t.Fatal(roots)
	}
	a.libraryRootStatuses = []libraryRootStatus{{Root: roots[0], Available: true, Tracks: 342}, {Root: roots[1], Available: true, Tracks: 87}, {Root: roots[2], Available: false, Tracks: 104}}
	a.openSettings("Library")
	tt := ui.NewTester(a.view, 1520, 960)
	for _, label := range []string{"Add folder", "Open files", "Remove folder " + roots[2]} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal(label, tt.Texts())
		}
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "104 indexed tracks retained") {
		t.Fatal(tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE33"); d != "" {
		snapshot(t, tt, filepath.Join(d, "33-Library-Folders-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "33-Library-Folders-Dark.png"))
	}
	click19(t, tt, "Remove folder "+roots[2])
	if a.libraryRemoveRoot != roots[2] || !tt.HasText("Remove this folder from your library?") {
		t.Fatal(tt.Texts())
	}
	click19(t, tt, "Cancel")
	if a.libraryRemoveRoot != "" || len(a.activeLibraryRoots()) != 3 {
		t.Fatal("cancel changed folder list")
	}
	// Last folder can't be removed from this UI.
	a.libraryRootStatuses[2].IdentityChanged = true
	tt.Frame()
	click19(t, tt, "Use new location")
	if a.libraryReplaceRoot != roots[2] || !tt.HasText("Use the new location for this folder?") {
		t.Fatal(tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE33"); d != "" {
		snapshot(t, tt, filepath.Join(d, "33-Root-Replace-Dark.png"))
	}
	click19(t, tt, "Cancel")
	if a.libraryReplaceRoot != "" {
		t.Fatal("replacement confirmation remained")
	}
	a.AdditionalRoots = nil
	tt.Frame()
	if _, ok := tt.Find("Remove folder " + roots[0]); ok {
		t.Fatal("last folder removable")
	}
}

// An unavailable root may still have an accessible path (a stale mount
// directory or retargeted symlink). Only the logical catalog remains usable.
func TestOfflineRootReadGuards(t *testing.T) {
	assets.RegisterFonts()
	root := t.TempDir()
	path := filepath.Join(root, "offline.wav")
	if err := os.WriteFile(path, silence(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "offline.lrc"), []byte("[00:00.00]test line"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp("")
	a.Root = root
	a.paths = []string{path}
	a.songs[path] = track{Title: "Offline song", Artist: "Fixture", Length: 60 * time.Second}
	a.Queue = []string{path}
	a.Last = path
	a.libraryRootStatuses = []libraryRootStatus{{Root: root, Available: false, Tracks: 1}}
	if a.queueTrackAvailable(path) {
		t.Fatal("offline track accepted in queue")
	}
	if _, ok := a.trackFile(path); ok {
		t.Fatal("offline path revealed")
	}
	if a.waveformFile(path).path != "" {
		t.Fatal("offline waveform path accepted")
	}
	a.loadLyrics(path, path)
	if len(a.lyrics) > 0 || a.lyricSourcePath(path) != "" {
		t.Fatal("stale mount sidecar read")
	}
	if idx := buildM3ULocalIndex(a); len(idx) != 0 {
		t.Fatal("offline path exported", idx)
	}
	a.nav("Library")
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("Offline") {
		t.Fatal(tt.Texts())
	}
	if _, ok := tt.Find("Play Offline song"); ok {
		t.Fatal("offline play control actionable")
	}
	click19(t, tt, "Details Offline song")
	tt.Advance(time.Second)
	if _, ok := tt.Find("Play selected track"); ok {
		t.Fatal("offline detail play actionable")
	}
	if !tt.HasText("Music folder unavailable") {
		t.Fatal(tt.Texts())
	}
}
