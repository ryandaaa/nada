package app

import (
	"context"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestABLoopApp29(t *testing.T) {
	a, keys := gaplessAppFixture(t, 80000, 80000, 80000)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil {
		t.Fatal(a.msg)
	}
	a.toggle()
	a.seekTo(2 * time.Second)
	prior := a.player
	a.setABStart()
	if a.gaplessActive() != nil || a.player == prior || !a.abLoopState.pendingFor(a.player) || a.player.Playing() || len(a.History) != 1 {
		t.Fatal("A must detach gapless without replay", a.msg)
	}
	a.seekTo(3 * time.Second)
	a.setABEnd()
	if !a.abLoopState.activeFor(a.player) || !a.player.Loop() || a.player.Playing() || !gaplessNear(a.trackPosition(), 2*time.Second) {
		t.Fatal("B activation failed", a.msg)
	}
	a.CrossfadeSeconds = 2
	if a.crossfadeAllowed() {
		t.Fatal("crossfade eligible during AB")
	}
	a.seekTo(2500 * time.Millisecond)
	if !a.abLoopState.activeFor(a.player) {
		t.Fatal("inside seek cleared loop")
	}
	a.seekTo(5 * time.Second)
	if a.abLoopState.hasMarkers(a.player) || a.player.Loop() {
		t.Fatal("outside seek didn't clear range")
	}
	a.seekTo(time.Second)
	a.setABStart()
	a.seekTo(2 * time.Second)
	a.setABEnd()
	a.changeRepeat()
	if a.abLoopState.hasMarkers(a.player) || a.repeatMode() != repeatAll {
		t.Fatal("repeat did not clear AB")
	}
	a.seekTo(time.Second)
	a.setABStart()
	a.seekTo(2 * time.Second)
	a.setABEnd()
	a.armSleep(time.Now(), 0, true)
	if a.abLoopState.hasMarkers(a.player) || !a.sleepAtEnd || a.player.Loop() {
		t.Fatal("sleep cannot end due AB")
	}
	a.setABStart()
	if a.abLoopState.hasMarkers(a.player) {
		t.Fatal("AB allowed with sleep timer")
	}
	a.cancelSleep()
	a.seekTo(time.Second)
	a.setABStart()
	a.seekTo(2 * time.Second)
	a.setABEnd()
	a.step(1)
	if a.Last != keys[1] || a.abLoopState.hasMarkers(a.player) {
		t.Fatal("skip preserved old markers")
	}
}

func TestABLoopSpeedAndNative29(t *testing.T) {
	assets.RegisterFonts()
	a, keys := gaplessAppFixture(t, 80000)
	a.GaplessEnabled = false
	if !a.playCollection(keys, keys[0]) {
		t.Fatal(a.msg)
	}
	a.toggle()
	a.seekTo(2 * time.Second)
	a.setABStart()
	a.seekTo(3 * time.Second)
	a.setABEnd()
	a.setPlaybackRate(.75)
	if !a.abLoopState.activeFor(a.player) || !a.player.Loop() {
		t.Fatal("speed changed loop")
	}
	a.toggle()
	wraps := 0
	prior := a.trackPosition()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && wraps < 2 {
		time.Sleep(10 * time.Millisecond)
		pos := a.trackPosition()
		if prior-pos > 500*time.Millisecond {
			wraps++
		}
		if pos < 2*time.Second-50*time.Millisecond || pos > 3*time.Second+50*time.Millisecond {
			t.Fatal("clock escaped AB", pos)
		}
		prior = pos
	}
	if wraps < 2 {
		t.Fatal("native slower loop didn't wrap", wraps, prior)
	}
	a.toggle()
	a.show("Now playing")
	a.waveformExpanded = true
	// Actual decoded PCM waveform from the synthetic local fixture.
	k := a.waveformFile(keys[0])
	data, err := readWaveform(context.Background(), k.path)
	if err != nil {
		t.Fatal(err)
	}
	a.waveformCache = map[waveformKey]waveformResult{k: {data: data}}
	a.Dark = true
	tt := ui.NewTester(a.view, 1520, 960)
	if _, ok := tt.Find("Clear A–B"); !ok {
		t.Fatal(tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "A 0:02.00") {
		t.Fatal("missing marker labels", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE29"); d != "" {
		snapshot(t, tt, filepath.Join(d, "29-AB-Loop-Dark.png"))
		a.Dark = false
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "29-AB-Loop-Light.png"))
	}
}
