package app

import (
	"github.com/egoist/mygo/ui"
	"image"
	"image/color"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlaybackIntent24(t *testing.T) {
	a := newApp(t.TempDir())
	defer a.close()
	first := silentWAV19(t, "Current")
	bad := filepath.Join(t.TempDir(), "broken.wav")
	if err := os.WriteFile(bad, []byte("bad audio"), 0600); err != nil {
		t.Fatal(err)
	}
	a.paths = []string{first, bad}
	a.songs[first] = readTrack(first)
	a.songs[bad] = track{Title: "Broken", Length: time.Minute}
	if !a.playCollection([]string{first, bad}, first) || a.player == nil {
		t.Fatal(a.msg)
	}
	old := a.player
	oldQueue := slices.Clone(a.Queue)
	if a.playCollection([]string{bad}, bad) || a.player != old || a.Last != first || !slices.Equal(oldQueue, a.Queue) {
		t.Fatal("failed file replaced playing state", a.Last, a.Queue, a.msg)
	}
	if a.pendingPlayback != nil {
		t.Fatal("stale intent")
	}
	a.close()
	a.Last = first
	a.Position = 500 * time.Millisecond
	a.Queue = oldQueue
	if !a.resumeSaved(first, a.Position) || a.player == nil || a.player.Position() < 450*time.Millisecond || !slices.Equal(a.Queue, oldQueue) {
		t.Fatal("resume failed", a.Position, a.Queue, a.msg)
	}
}
func TestColdWatcherCache24(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	src := silentWAV19(t, "Fixture")
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "fixture.wav"), b, 0600); e != nil {
		t.Fatal(e)
	}
	var reads atomic.Int64
	work := func(path string) track { reads.Add(1); return readTrack(path) }
	ch := make(chan libraryWatchResult, 4)
	makeWorker := func() *libraryWatcher {
		return makeLibraryWatcher(time.Hour, work, func(r libraryWatchResult) { ch <- r })
	}
	receive := func() {
		t.Helper()
		select {
		case r := <-ch:
			if r.err != nil || len(r.paths) != 1 {
				t.Fatal(r.err, r.paths)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("watch timeout")
		}
	}
	w := makeWorker()
	w.submit(libraryWatchRequest{root: root, generation: 1, cacheDir: dir, cold: true})
	receive()
	w.close()
	<-w.done
	if reads.Load() != 1 {
		t.Fatal("first scan", reads.Load())
	}
	w = makeWorker()
	defer w.close()
	w.submit(libraryWatchRequest{root: root, generation: 2, cacheDir: dir, cold: true})
	receive()
	if reads.Load() != 1 {
		t.Fatal("cold cache decoded unchanged media", reads.Load())
	}
	w.submit(libraryWatchRequest{root: root, generation: 3, cacheDir: dir, cold: false})
	receive()
	if reads.Load() != 2 {
		t.Fatal("manual refresh did not force decode", reads.Load())
	}
}
func TestArtworkGeneration24(t *testing.T) {
	a := fixture(1)
	a.Last = "one"
	a.artGeneration = 3
	a.detailGeneration = 4
	a.detailKey = "two"
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.NRGBA{R: 200, A: 255})
	art := ui.NewBitmap(img)
	a.acceptArtwork(artworkJob{role: "current", key: "one", generation: 2}, art, ui.Hex("#cc0000"))
	if a.artwork != nil {
		t.Fatal("stale current art")
	}
	a.acceptArtwork(artworkJob{role: "current", key: "two", generation: 3}, art, ui.Hex("#cc0000"))
	if a.artwork != nil {
		t.Fatal("wrong track art")
	}
	a.acceptArtwork(artworkJob{role: "current", key: "one", generation: 3}, art, ui.Hex("#cc0000"))
	if a.artwork != art {
		t.Fatal("current artwork lost")
	}
	a.acceptArtwork(artworkJob{role: "detail", key: "one", generation: 4}, art, ui.Hex("#cc0000"))
	if a.detailArt != nil {
		t.Fatal("wrong inspected art")
	}
	a.acceptArtwork(artworkJob{role: "detail", key: "two", generation: 4}, art, ui.Hex("#cc0000"))
	if a.detailArt != art {
		t.Fatal("detail artwork lost")
	}
}
func TestRecoveryWarningScreen24(t *testing.T) {
	assets.RegisterFonts()
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .5
	a.save()
	a.Volume = .6
	a.save()
	if e := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{broken"), 0600); e != nil {
		t.Fatal(e)
	}
	a = newApp(dir)
	if a.Volume != .5 || a.stateStore.warning == "" {
		t.Fatal(a.Volume, a.stateStore)
	}
	a.nav("Settings")
	tt := ui.NewTester(a.view, 1520, 960)
	if _, ok := tt.Find("Settings recovery warning"); !ok {
		t.Fatal("warning not visible", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE24"); d != "" {
		snapshot(t, tt, filepath.Join(d, "24-Recovery-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "24-Recovery-Dark.png"))
	}
}
