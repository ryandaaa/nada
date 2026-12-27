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

func gaplessNear(a, b time.Duration) bool {
	return a-b <= 35*time.Millisecond && b-a <= 35*time.Millisecond
}

func gaplessAppFixture(t *testing.T, frames ...int) (*app, []string) {
	t.Helper()
	root := t.TempDir()
	a := newApp(t.TempDir())
	a.GaplessEnabled = true
	keys := make([]string, len(frames))
	for i, n := range frames {
		path, _ := gaplessTestWAV(t, root, string(rune('A'+i)), 8000, 1, n, i+1)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		clear(b[44:])
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		keys[i] = path
		a.songs[path] = readTrack(path)
	}
	a.paths = slices.Clone(keys)
	t.Cleanup(a.close)
	return a, keys
}

func TestGaplessPlaybackNatural25(t *testing.T) {
	a, keys := gaplessAppFixture(t, 2000, 2800, 3600)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil {
		t.Fatal("no continuous run", a.msg)
	}
	p := a.player
	seen := map[string]bool{}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.syncGapless()
		seen[a.Last] = true
		if a.player != p || a.trackDuration() != a.songs[a.Last].Length ||
			a.trackPosition() < 0 || a.trackPosition() > a.trackDuration() {
			t.Fatal("incorrect track-relative clock or player restarted", a.Last, a.trackPosition(), a.trackDuration())
		}
		if !p.Playing() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if p.Playing() {
		t.Fatal("timed playback failed to finish")
	}
	a.handlePlayerEnd(p)
	if len(seen) != 3 || a.Last != keys[2] || len(a.History) != 3 || !a.gapless.finished {
		t.Fatal("heard identities/history", seen, a.Last, a.History)
	}
	for i, k := range keys {
		if a.History[i].Key != k || a.Stats[k].Plays != 1 {
			t.Fatal("wrong start history", a.History)
		}
	}
	// A finished run must replay the last track, not rewind to the first
	// decoder segment while keeping the last track's metadata.
	a.toggle()
	if a.Last != keys[2] || a.player == p || a.gaplessActive() != nil || !a.player.Playing() {
		t.Fatal("replay did not start final track independently", a.Last)
	}
}

func TestGaplessPlaybackRelativeAndQueue25(t *testing.T) {
	a, keys := gaplessAppFixture(t, 80000, 80000, 80000, 80000)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil {
		t.Fatal(a.msg)
	}
	p := a.player
	a.toggle() // pause
	p.Seek(a.gapless.decoder.SegmentStart(1) + 3*time.Second)
	a.syncGapless()
	if a.Last != keys[1] || !gaplessNear(a.trackPosition(), 3*time.Second) || a.trackDuration() != 10*time.Second {
		t.Fatal("mapping incorrect", a.Last, a.trackPosition(), a.trackDuration())
	}
	a.seekTo(5 * time.Second)
	if a.player != p || !gaplessNear(a.trackPosition(), 5*time.Second) || a.gapless.index != 1 {
		t.Fatal("seek lost run or moved identity", a.trackPosition())
	}
	a.seekTo(10 * time.Second)
	if a.syncGapless() || a.Last != keys[1] || a.trackPosition() >= 10*time.Second {
		t.Fatal("paused seek entered next track")
	}
	a.seekTo(4 * time.Second)
	a.save()
	saved := newApp(a.dir)
	if saved.Last != keys[1] || !gaplessNear(saved.Position, 4*time.Second) {
		t.Fatal("saved combined time", saved.Last, saved.Position)
	}
	if _, ok := a.removeQueueReference(keys[2]); !ok {
		t.Fatal("remove failed")
	}
	if a.gaplessActive() != nil || a.player == p || a.player.Playing() || a.Last != keys[1] || !gaplessNear(a.trackPosition(), 4*time.Second) {
		t.Fatal("queue edit failed to release preloaded source safely", a.Last, a.trackPosition())
	}
	if len(a.History) != 2 || a.Stats[keys[1]].Plays != 1 {
		t.Fatal("detach recorded duplicate start", a.History)
	}
	if next, ok := a.nextQueueKey(1, true); !ok || next != keys[3] {
		t.Fatal("removed source remains next", next)
	}
	a.toggle()
	if !a.player.Playing() {
		t.Fatal("resume failed")
	}
	a.step(1)
	if a.Last != keys[3] {
		t.Fatal("skip failed", a.Last)
	}
}

func TestGaplessPlaybackFallback25(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*app)
	}{
		{"crossfade", func(a *app) { a.CrossfadeSeconds = 2 }},
		{"replaygain", func(a *app) { a.ReplayGainMode = "Album" }},
		{"equalizer", func(a *app) { a.EqualizerEnabled = true }},
		{"repeat", func(a *app) { a.setRepeatMode(repeatAll) }},
		{"shuffle", func(a *app) { a.setShuffle(true) }},
		{"speed", func(a *app) { a.PlaybackRate = 1.5 }},
		{"sleep", func(a *app) { a.sleepAtEnd = true }},
		{"off", func(a *app) { a.GaplessEnabled = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, keys := gaplessAppFixture(t, 80000, 80000)
			tc.setup(a)
			if !a.playCollection(keys, keys[0]) || a.gaplessActive() != nil || a.trackDuration() != 10*time.Second {
				t.Fatal("incompatible policy did not fall back", tc.name, a.msg)
			}
		})
	}
	// Compatible prefix followed by a differently sampled track.
	a, keys := gaplessAppFixture(t, 2000, 2000)
	third, _ := gaplessTestWAV(t, t.TempDir(), "different", 16000, 1, 8000, 1)
	a.songs[third] = readTrack(third)
	keys = append(keys, third)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil || len(a.gapless.keys) != 2 {
		t.Fatal("compatible prefix lost", a.msg)
	}
	p := a.player
	deadline := time.Now().Add(3 * time.Second)
	for p.Playing() && time.Now().Before(deadline) {
		a.syncGapless()
		time.Sleep(10 * time.Millisecond)
	}
	if p.Playing() {
		t.Fatal("prefix did not end")
	}
	a.handlePlayerEnd(p)
	if a.Last != third || a.player == p || a.gaplessActive() != nil {
		t.Fatal("regular fallback not selected", a.Last)
	}
}

func TestGaplessPlaybackIncompatibleChange25(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*app)
	}{
		{"shuffle", func(a *app) { a.changeShuffle() }},
		{"repeat", func(a *app) { a.changeRepeat() }},
		{"speed", func(a *app) { a.setPlaybackRate(1.25) }},
		{"EQ", func(a *app) { a.setEqualizer(true, [5]float64{}) }},
		{"sleep", func(a *app) { a.armSleep(time.Now(), 0, true) }},
		{"off", func(a *app) { a.setGapless(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, keys := gaplessAppFixture(t, 80000, 80000)
			if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil {
				t.Fatal(a.msg)
			}
			a.toggle()
			a.seekTo(3 * time.Second)
			tc.change(a)
			if a.gaplessActive() != nil || a.player == nil || a.player.Playing() || !gaplessNear(a.trackPosition(), 3*time.Second) || len(a.History) != 1 {
				t.Fatal("mode change did not preserve paused relative playback", a.trackPosition(), a.msg)
			}
		})
	}
}

func TestGaplessPlaybackScreen25(t *testing.T) {
	assets.RegisterFonts()
	a, keys := gaplessAppFixture(t, 80000, 80000, 80000)
	a.Dark = true
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil {
		t.Fatal(a.msg)
	}
	a.toggle()
	a.nav("Settings")
	tt := ui.NewTester(a.view, 1520, 960)
	if e := tt.Click("Playback"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Gapless playback (experimental)") {
		t.Fatal("missing gapless control", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE25"); d != "" {
		snapshot(t, tt, filepath.Join(d, "25-Gapless-Dark.png"))
		a.Dark = false
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "25-Gapless-Light.png"))
	}
}
