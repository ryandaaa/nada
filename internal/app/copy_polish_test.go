package app

import (
	"nada/internal/assets"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrackCopyPolish45(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	k := "fixture.flac"
	a.paths = []string{k}
	a.songs[k] = track{Title: "Fixture", Artist: "Fictional Ensemble", Genre: "Fictional Genre", Quality: [3]string{"FLAC", "911 kbps", "44.1 kHz"}}
	a.applyMetadataOverrides()
	a.page = "Library"
	a.inspectTrack(k)
	tt := ui.NewTester(a.view, 1520, 1200)
	tt.Advance(time.Second)
	if tt.HasText("911 kbps") || tt.HasText("44.1 kHz") || tt.HasText("Fictional Genre") {
		t.Fatalf("technical subtitle remains: %v", tt.Texts())
	}
	play, ok := tt.Find("Play selected track")
	wave, waveOK := tt.Find("Waveform")
	if !ok || !waveOK || play.Y >= wave.Y {
		t.Fatalf("play must precede waveform: %v %v", play, wave)
	}
	click19(t, tt, "Edit metadata")
	tt.Advance(time.Second)
	if tt.HasText("Changes are saved in Nada only. Original audio files stay unchanged.") {
		t.Fatal("metadata subtitle remains")
	}
	if !tt.HasText("Audio format") || !tt.HasText("911 kbps") || a.metadataDraft.genre != "Fictional Genre" {
		t.Fatalf("audio format missing from metadata: %v", tt.Texts())
	}
	click19(t, tt, "Cancel")
	a.Last = k
	a.show("Now playing")
	tt.Frame()
	tt.Advance(time.Second)
	add, addOK := tt.Find("Add to playlist")
	wave, waveOK = tt.Find("Waveform")
	if !addOK || !waveOK || add.Y >= wave.Y {
		t.Fatalf("add to playlist must precede waveform: %v %v", add, wave)
	}
}

func TestQueueGripHoverAndKeyboard46(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Library")
	a.show("Queue")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if tt.HasText("Now playing") {
		t.Fatal("redundant current-track subtitle remains in queue")
	}
	if !tt.HasText("one") || !tt.HasText("Artist") {
		t.Fatal("current track information missing")
	}
	tt.Move(500, 20)
	tt.Advance(time.Second)
	if tt.HasText("Queue drag grip") {
		t.Fatal("idle grip is visible")
	}
	h, ok := tt.Find("Reorder two")
	if !ok {
		t.Fatalf("no drag handle: %v", tt.Texts())
	}
	tt.Move(h.X+h.W/2, h.Y+h.H/2)
	tt.Frame()
	if _, ok := tt.Find("Queue drag grip"); !ok {
		t.Fatal("hover grip is missing")
	}
	tt.ClickAt(h.X+h.W/2, h.Y+h.H/2)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.Queue[1] != "three" || a.Queue[2] != "two" {
		t.Fatalf("keyboard reorder failed: %v", a.Queue)
	}
	// Drag it back using the same stable handle.
	h, _ = tt.Find("Reorder two")
	to, _ := tt.Find("Queue three")
	tt.Move(h.X+h.W/2, h.Y+h.H/2)
	tt.Press(h.X+h.W/2, h.Y+h.H/2)
	tt.Move(to.X+to.W/2, to.Y+to.H/2)
	tt.Frame()
	tt.Release(to.X+to.W/2, to.Y+to.H/2)
	tt.Frame()
	if a.Queue[1] != "two" || a.Queue[2] != "three" {
		t.Fatalf("drag reorder failed: %v", a.Queue)
	}
}
