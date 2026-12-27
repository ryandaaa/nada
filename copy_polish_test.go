package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrackCopyPolish45(t *testing.T) {
	fonts()
	a := newApp(t.TempDir())
	k := "fixture.flac"
	a.paths = []string{k}
	a.songs[k] = track{Title: "Fixture", Artist: "Fictional Ensemble", Quality: [3]string{"FLAC", "911 kbps", "44.1 kHz"}}
	a.applyMetadataOverrides()
	a.page = "Library"
	a.inspectTrack(k)
	tt := ui.NewTester(a.view, 1520, 1200)
	tt.Advance(time.Second)
	if tt.HasText("911 kbps") || tt.HasText("44.1 kHz") {
		t.Fatalf("technical subtitle remains: %v", tt.Texts())
	}
	click19(t, tt, "Edit metadata")
	tt.Advance(time.Second)
	if tt.HasText("Changes are saved in Nada only. Original audio files stay unchanged.") {
		t.Fatal("metadata subtitle remains")
	}
	if !tt.HasText("Audio format") || !tt.HasText("911 kbps") {
		t.Fatalf("audio format missing from metadata: %v", tt.Texts())
	}
}
