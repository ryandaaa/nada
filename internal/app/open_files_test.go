package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOpenFiles23(t *testing.T) {
	root := t.TempDir()
	a := newApp(t.TempDir())
	a.Root = root
	first, second := silentWAV19(t, "Outside"), silentWAV19(t, "Second")
	invalid := filepath.Join(root, "not-audio.txt")
	if err := os.WriteFile(invalid, []byte("not audio"), 0600); err != nil {
		t.Fatal(err)
	}
	args, folder := resolveAudioArgs([]string{first, first, invalid, root, second}, root)
	if !slices.Equal(args, []string{first, second}) || folder != root {
		t.Fatal(args, folder)
	}
	result := indexExplicitFiles(args)
	if len(result.keys) != 2 || result.skipped != 0 {
		t.Fatal(result)
	}
	a.applyOpenedFiles(result, false)
	if len(a.paths) != 2 || len(a.LooseFiles) != 2 {
		t.Fatal(a.paths, a.LooseFiles)
	}
	fresh := newApp(a.dir)
	if !slices.Equal(fresh.LooseFiles, a.LooseFiles) {
		t.Fatal("not persisted")
	}
	a.generation = 1
	a.applyWatchResult(libraryWatchResult{generation: 1, root: root, songs: map[string]track{}})
	if len(a.paths) != 2 {
		t.Fatal("watcher lost explicitly opened tracks", a.paths)
	}
	if _, ok := a.trackFile(first); !ok {
		t.Fatal("explicit file not indexed")
	}
	os.Remove(first)
	a.applyWatchResult(libraryWatchResult{generation: 1, root: root, songs: map[string]track{}})
	if slices.Contains(a.paths, first) {
		t.Fatal("removed file resurrected")
	}
	a.openingFiles = true
	a.openFiles([]string{second}, true)
	if !slices.Equal(a.pendingOpen, []string{second}) || !a.pendingOpenPlay {
		t.Fatal("second open while scanning lost")
	}
}
func TestSettingsSections23(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Settings")
	tt := ui.NewTester(a.view, 1520, 960)
	if _, ok := tt.Find("Canvas Lavender"); !ok {
		t.Fatal("appearance")
	}
	click19(t, tt, "Settings Playback")
	if _, ok := tt.Find("1.5x"); !ok {
		t.Fatal("playback page")
	}
	click19(t, tt, "Settings Library")
	if _, ok := tt.Find("Open files"); !ok {
		t.Fatal("library page")
	}
	click19(t, tt, "Settings Privacy")
	if _, ok := tt.Find("Local only"); !ok {
		t.Fatal("privacy page")
	}
	click19(t, tt, "Settings Shortcuts")
	if !tt.HasText("Command palette") {
		t.Fatal(tt.Texts())
	}
	if dir := os.Getenv("NADA_MILESTONE23"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "23-Shortcuts-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "23-Shortcuts-Dark.png"))
		click19(t, tt, "Settings Library")
		snapshot(t, tt, filepath.Join(dir, "23-Library-Dark.png"))
		click19(t, tt, "Settings Appearance")
		snapshot(t, tt, filepath.Join(dir, "23-Appearance-Dark.png"))
	}
}
