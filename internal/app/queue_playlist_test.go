package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestQueuePlaylistCapturesActualRemainingOrder(t *testing.T) {
	a := queueFixture22(t, "intro", "current", "a", "b")
	a.Queue = []string{"intro", "current", "a", "missing", "b"}
	a.Shuffle = true
	a.ShuffleOrder = []string{"intro", "current", "b", "missing", "a"}
	a.Last = "current"
	a.RepeatMode = repeatAll
	a.Lists = []playlist{{Name: "Live rule", SmartQuery: "genre:ambient"}}
	base, shuffled := slices.Clone(a.Queue), slices.Clone(a.ShuffleOrder)
	a.beginQueueSave()
	want := []string{"current", "b", "a"}
	if !a.queueSaveOpen || !slices.Equal(a.queueSaveKeys, want) {
		t.Fatal("wrong capture", a.queueSaveKeys)
	}
	if !slices.Equal(a.Queue, base) || !slices.Equal(a.ShuffleOrder, shuffled) || a.Last != "current" {
		t.Fatal("opening mutated queue")
	}
	// Changing the current playback cursor while typing doesn't change
	// the captured playlist or restart playback.
	a.Last = "b"
	a.Queue = []string{"intro", "current", "b", "a", "missing"}
	a.ShuffleOrder = []string{"intro", "current", "b", "a", "missing"}
	base, shuffled = slices.Clone(a.Queue), slices.Clone(a.ShuffleOrder)
	if !a.createQueuePlaylist(" Evenings ") {
		t.Fatal(a.queueSaveMessage)
	}
	p := a.Lists[1]
	if p.Name != "Evenings" || p.SmartQuery != "" || !slices.Equal(p.Songs, want) {
		t.Fatal("not static capture", p)
	}
	if a.Lists[0].SmartQuery != "genre:ambient" || len(a.Lists[0].Songs) != 0 {
		t.Fatal("existing smart playlist mutated")
	}
	if !slices.Equal(a.Queue, base) || !slices.Equal(a.ShuffleOrder, shuffled) || a.Last != "b" || a.RepeatMode != repeatAll || !a.Shuffle {
		t.Fatal("save interrupted queue")
	}
	a.ShuffleOrder[1] = "a"
	if !slices.Equal(p.Songs, want) {
		t.Fatal("playlist aliases queue")
	}
	loaded := newApp(a.dir)
	if len(loaded.Lists) != 2 || !slices.Equal(loaded.Lists[1].Songs, want) {
		t.Fatal("playlist did not persist", loaded.Lists)
	}
}

func TestQueuePlaylistValidationAndEmpty(t *testing.T) {
	a := queueFixture22(t, "a", "b")
	a.Last = "a"
	a.Queue = []string{"a", "b"}
	a.queueEmpty = true
	a.beginQueueSave()
	if a.queueSaveOpen || a.createQueuePlaylist("Empty") {
		t.Fatal("cleared queue accepted")
	}
	a.queueEmpty = false
	a.Lists = []playlist{{Name: "QUEUE"}, {Name: "Queue 2", SmartQuery: "liked:yes"}}
	a.beginQueueSave()
	if a.queueSaveName != "Queue 3" {
		t.Fatal("name suggestion", a.queueSaveName)
	}
	for _, name := range []string{"", "  ", "queue", "QUEUE 2", "invalid\nname", strings.Repeat("界", 121), string([]byte{0xff})} {
		if a.createQueuePlaylist(name) || len(a.Lists) != 2 || !a.queueSaveOpen {
			t.Fatal("invalid playlist accepted", name)
		}
	}
	a.cancelQueueSave()
	if a.createQueuePlaylist("Canceled") || a.queueSaveOpen {
		t.Fatal("canceled draft accepted")
	}
	a.Queue = []string{"a", "b"}
	a.Last = "b"
	a.RepeatMode = repeatAll
	a.beginQueueSave()
	if !slices.Equal(a.queueSaveKeys, []string{"b"}) {
		t.Fatal("repeat wrap included", a.queueSaveKeys)
	}
	if !a.createQueuePlaylist("Single current") {
		t.Fatal(a.queueSaveMessage)
	}
	a.Queue = []string{"a", "a", "b"} // malformed legacy/manual representation
	a.Last = "a"
	a.beginQueueSave()
	if !slices.Equal(a.queueSaveKeys, []string{"a", "a", "b"}) {
		t.Fatal("capture silently removed occurrences")
	}
}

func TestQueuePlaylistBlockedSaveDoesNotCreate(t *testing.T) {
	a := queueFixture22(t, "a")
	a.Queue = []string{"a"}
	a.Last = "a"
	a.stateStore.blocked = true
	a.beginQueueSave()
	if a.createQueuePlaylist("Cannot save") || len(a.Lists) != 0 || !a.queueSaveOpen || a.queueSaveMessage == "" {
		t.Fatal("failed synchronous write falsely created playlist")
	}
}

func TestQueuePlaylistNative(t *testing.T) {
	assets.RegisterFonts()
	a := queueFixture22(t, "intro", "current", "a", "b")
	a.Queue = []string{"intro", "current", "a", "b"}
	a.Last = "current"
	a.songs["current"] = track{Title: "Quiet Horizon", Artist: "Local Library", Length: 180 * time.Second}
	a.songs["a"] = track{Title: "Evening Light", Artist: "Local Library", Length: 190 * time.Second}
	a.songs["b"] = track{Title: "Blue Sky", Artist: "Local Library", Length: 200 * time.Second}
	a.nav("Library")
	a.show("Queue")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "Save queue")
	if !a.queueSaveOpen || len(a.queueSaveKeys) != 3 || !tt.HasText("3 tracks (current + upcoming)") {
		t.Fatal("save form", tt.Texts())
	}
	if dir := os.Getenv("NADA_QUEUE_SAVE_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Queue-Save-Light.png"))
		a.Dark = true
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "Queue-Save-Dark.png"))
		a.Dark = false
		tt.Frame()
	}
	click19(t, tt, "Queue playlist name")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Evening queue")
	click19(t, tt, "Create playlist")
	if len(a.Lists) != 1 || a.Lists[0].Name != "Evening queue" || !slices.Equal(a.Lists[0].Songs, []string{"current", "a", "b"}) || a.queueSaveOpen || a.Last != "current" || a.panel != "Queue" || a.page != "Library" {
		t.Fatal("native queue save failed", a.Lists, a.queueSaveMessage, tt.Texts())
	}
	click19(t, tt, "Save queue")
	click19(t, tt, "Cancel")
	if a.queueSaveOpen || len(a.Lists) != 1 {
		t.Fatal("cancel failed")
	}
	click19(t, tt, "Save queue")
	click19(t, tt, "Clear")
	if a.queueSaveOpen || !a.queueEmpty {
		t.Fatal("clear did not dismiss save")
	}
	if _, ok := tt.Find("Save queue"); ok {
		t.Fatal("empty queue still offers save")
	}
}

func TestQueuePlaylistDoesNotRestartActualPlayer(t *testing.T) {
	a := queueFixture22(t, "a", "b")
	a.Queue = []string{"a", "b"}
	a.Last = "a"
	p := abLoopSilent(t)
	defer p.Close()
	a.player = p
	p.Seek(time.Second)
	p.Play()
	a.beginQueueSave()
	if !a.createQueuePlaylist("Playback snapshot") {
		t.Fatal(a.queueSaveMessage)
	}
	if a.player != p || !p.Playing() || p.Position() < time.Second || a.Last != "a" || !slices.Equal(a.Queue, []string{"a", "b"}) {
		t.Fatal("saving queue restarted or changed playing track")
	}
}
