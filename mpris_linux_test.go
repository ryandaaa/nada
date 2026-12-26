package main

import (
	"github.com/godbus/dbus/v5"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMPRIS(t *testing.T) {
	if os.Getenv("NADA_TEST_DBUS") == "" {
		t.Skip()
	}
	a := newApp("")
	a.connectMedia()
	if a.publish == nil {
		t.Fatal("session bus connection")
	}
	a.Last = "test"
	a.songs["test"] = track{Title: "Test"}
	a.publish()
	c, e := dbus.ConnectSessionBus()
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	v, e := c.Object(rootIF+".Nada", obj).GetProperty(playerIF + ".Metadata")
	if e != nil || v.Value().(map[string]dbus.Variant)["xesam:title"].Value() != "Test" {
		t.Fatal(v, e)
	}
	// Verify the actual Seeked signal across this isolated session bus, not
	// merely the app-side callback. The test player contains silent PCM.
	p := playbackTestPlayer(t)
	a.player = p
	a.songs[a.Last] = track{Title: "Test", Length: p.Duration()}
	a.publish()
	if e = c.AddMatchSignal(dbus.WithMatchObjectPath(obj), dbus.WithMatchInterface(playerIF), dbus.WithMatchMember("Seeked")); e != nil {
		t.Fatal(e)
	}
	ch := make(chan *dbus.Signal, 4)
	c.Signal(ch)
	defer c.RemoveSignal(ch)
	a.seekTo(750 * time.Millisecond)
	select {
	case signal := <-ch:
		if signal.Name != playerIF+".Seeked" || len(signal.Body) != 1 {
			t.Fatal(signal)
		}
		us, ok := signal.Body[0].(int64)
		if !ok || us < 700000 || us > 800000 {
			t.Fatal(signal.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Seeked signal not received")
	}
	if p.Playing() {
		t.Fatal("paused seek started playback")
	}
}
func TestMPRISProjection23(t *testing.T) {
	a := fixture(1)
	a.Last = "one"
	a.resetQueue(a.paths, a.Last)
	if !mprisTrackID("one").IsValid() || mprisTrackID("one") == mprisTrackID("two") {
		t.Fatal("track id")
	}
	caps := a.mediaCaps()
	if !caps.play || !caps.seek || !caps.next || caps.previous {
		t.Fatal(caps)
	}
	a.Last = "three"
	caps = a.mediaCaps()
	if caps.next || !caps.previous {
		t.Fatal(caps)
	}
	a.setRepeatMode(repeatAll)
	if !a.mediaCaps().next || loopStatus(a.repeatMode()) != "Playlist" {
		t.Fatal("repeat all")
	}
	for k, v := range map[string]string{"None": repeatOff, "Track": repeatOne, "Playlist": repeatAll} {
		if got, ok := modeFromLoop(k); !ok || got != v {
			t.Fatal(k, got)
		}
	}
	if _, ok := modeFromLoop("junk"); ok {
		t.Fatal("invalid status")
	}
}

func TestMPRISOfflineRootCapabilities(t *testing.T) {
	a := fixture(0)
	root := t.TempDir()
	key := filepath.Join(root, "offline.wav")
	a.Root = root
	a.Last = key
	a.songs[key] = track{Title: "Offline", Length: 60 * time.Second}
	a.paths = []string{key}
	a.Queue = []string{key}
	a.libraryRootStatuses = []libraryRootStatus{{Root: root, Available: false}}
	caps := a.mediaCaps()
	if caps.play || caps.seek || caps.next || caps.previous || caps.pause {
		t.Fatal(caps)
	}
}
