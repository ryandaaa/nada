package main

import (
	"github.com/godbus/dbus/v5"
	"os"
	"testing"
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
