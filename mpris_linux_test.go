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
