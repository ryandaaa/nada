package app

import (
	"encoding/binary"
	"math"
	"nada/internal/assets"
	"nada/internal/media"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func fadeSilentPlayer(t *testing.T, name string, secs int) (string, *audio.Player) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name+".wav")
	// Silent mono PCM at a low sample rate: no music or external fixtures.
	const rate = 8000
	n := secs * rate * 2
	data := make([]byte, 44+n)
	copy(data[:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(36+n))
	copy(data[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], rate)
	binary.LittleEndian.PutUint32(data[28:32], rate*2)
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(n))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return path, p
}

// Set up two genuine streaming players. The asynchronous open itself is
// exercised through its same acceptFadeOpen callback, but delivered
// synchronously in a test that has no platform main event loop.
func fadeFixture(t *testing.T) (*app, *audio.Player, *audio.Player, string, string) {
	t.Helper()
	first, old := fadeSilentPlayer(t, "First", 10)
	second, next := fadeSilentPlayer(t, "Second", 10)
	a := newApp("")
	a.paths = []string{first, second}
	a.songs[first] = readTrack(first)
	a.songs[second] = readTrack(second)
	a.Queue = slices.Clone(a.paths)
	a.Last = first
	a.CrossfadeSeconds = 2
	a.player = old
	a.Volume = .72
	old.SetVolume(.72)
	old.Play()
	t.Cleanup(a.close)
	a.fadeOutgoing = old
	a.fadeKey, a.fadePath = second, second
	a.fadeQueue = slices.Clone(a.Queue)
	a.fadeDuration = 2 * time.Second
	a.fadeGeneration++
	a.fadeOpening = true
	a.fadeWorkerBusy = true
	a.acceptFadeOpen(a.fadeGeneration, old, next, time.Now().Add(-time.Second))
	if a.fadeIncoming != next || next.Volume() != 0 || next.Playing() {
		t.Fatal("preload rejected or played prematurely", a.fadeIncoming, next.Volume(), next.Playing())
	}
	return a, old, next, first, second
}

func TestCrossfadeEnvelope(t *testing.T) {
	for i := 0; i <= 100; i++ {
		p := float64(i) / 100
		from, to := crossfadeGains(p, 1, 1)
		if math.Abs(from+to-1) > 1e-8 || math.Abs(to-p) > 1e-8 {
			t.Fatal("non-complementary envelope", p, from, to)
		}
	}
	a, old, next, _, second := fadeFixture(t)
	a.songs[second] = track{Title: "Second", Length: 10 * time.Second, Gain: media.ReplayGain{TrackDB: -6, HasTrack: true, TrackPeak: .5}}
	a.ReplayGainMode = "Track"
	a.beginFadePlayback(8*time.Second, time.Now())
	a.setFadeGains(.25)
	wantFrom, wantTo := .72*.75, .72*math.Pow(10, -6.0/20)*.25
	if !next.Playing() || math.Abs(old.Volume()-wantFrom) > 1e-8 || math.Abs(next.Volume()-wantTo) > 1e-8 {
		t.Fatal("real player gain targets not applied", old.Volume(), next.Volume())
	}
	a.cancelCrossfade()
	if a.fadeIncoming != nil || next.Playing() || old.Volume() != .72 || a.crossfadeAllowed() {
		t.Fatal("cancellation did not close incoming, restore outgoing and suppress repeated overlap", old.Volume())
	}
	next.Play()
	if next.Playing() {
		t.Fatal("secondary stream was not closed")
	}
}

func TestCrossfadeEligibilityAndCancellation(t *testing.T) {
	a, old, next, _, second := fadeFixture(t)
	if key, path, ok := a.crossfadeKey(); !ok || key != second || path != second || !a.fadeMatches() {
		t.Fatal("eligible next queue entry not selected", key, path, ok)
	}
	a.Shuffle = true
	if a.crossfadeAllowed() {
		t.Fatal("shuffle should use ordinary transitions")
	}
	a.Shuffle = false
	a.RepeatMode = repeatAll
	if a.crossfadeAllowed() {
		t.Fatal("repeat should use ordinary transitions")
	}
	a.RepeatMode = repeatOff
	a.sleepUntil = time.Now().Add(time.Minute)
	if a.crossfadeAllowed() {
		t.Fatal("sleep timer should use ordinary transitions")
	}
	a.sleepUntil = time.Time{}
	a.PlaybackRate = 1.25
	if a.crossfadeAllowed() {
		t.Fatal("non-1x should use ordinary transitions")
	}
	a.PlaybackRate = 1
	a.CrossfadeSeconds = 0
	if a.crossfadeAllowed() {
		t.Fatal("disabled crossfade should be inert")
	}
	a.CrossfadeSeconds = 2
	a.beginFadePlayback(8*time.Second, time.Now())
	a.Queue = []string{a.Last}
	if a.fadeMatches() {
		t.Fatal("changed queue must invalidate candidate")
	}
	old.Seek(0)
	a.tickCrossfade(old, time.Now())
	if a.fadeIncoming != nil || next.Playing() {
		t.Fatal("queue mutation did not stop secondary stream")
	}
}

func TestCrossfadeStaleOpen(t *testing.T) {
	a, old, _, _, _ := fadeFixture(t)
	_, stale := fadeSilentPlayer(t, "stale", 10)
	gen := a.fadeGeneration
	a.cancelCrossfade()
	a.acceptFadeOpen(gen, old, stale, time.Now())
	stale.Play()
	if stale.Playing() || a.fadeIncoming != nil {
		t.Fatal("stale open survived cancellation")
	}
}

func TestCrossfadePauseGrace(t *testing.T) {
	a, old, next, _, _ := fadeFixture(t)
	now := time.Now()
	a.beginFadePlayback(8*time.Second, now)
	old.Pause()
	a.tickCrossfade(old, now.Add(time.Millisecond))
	a.tickCrossfade(old, now.Add(time.Second))
	if next.Playing() || a.fadeIncoming != nil {
		t.Fatal("incoming stream continued after outgoing was paused")
	}
}

func TestCrossfadePromotion(t *testing.T) {
	a, old, next, _, second := fadeFixture(t)
	a.beginFadePlayback(8*time.Second, time.Now())
	next.Seek(700 * time.Millisecond)
	old.Pause() // simulate natural OnEnd callback, no physical output needed.
	if !a.crossfadeEnded(old) {
		t.Fatal("ready secondary stream not promoted")
	}
	if a.player != next || a.Last != second || a.fadeIncoming != nil || !next.Playing() || next.Position() < 600*time.Millisecond {
		t.Fatal("incoming restarted, closed or lost during adoption", a.Last, next.Position())
	}
	if a.Stats[second].Plays != 1 {
		t.Fatalf("promotion must record exactly one start: %+v", a.Stats[second])
	}
	if a.crossfadeEnded(old) {
		t.Fatal("stale outgoing OnEnd promoted twice")
	}
}

func TestCrossfadeSettingsNative(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	tt := ui.NewTester(func(c *ui.Context) {
		s := screen{app: a, c: c, ink: ui.Hex("#19202b"), paper: ui.Hex("#fafbfe"), bg: ui.Hex("#e1eaf5"), soft: ui.Hex("#edf0f6"), mut: ui.Hex("#657185")}
		ui.Column(c).Fill().Padding(32).Gap(18).Background(s.paper).Children(s.crossfadePreferences)
	}, 1100, 500)
	if a.crossfadeSettings.duration() != 0 {
		t.Fatal("crossfade should default off")
	}
	click19(t, tt, "4 sec")
	if a.CrossfadeSeconds != 4 || newApp(a.dir).CrossfadeSeconds != 4 {
		t.Fatal("crossfade option not persisted")
	}
	click19(t, tt, "Off")
	if a.CrossfadeSeconds != 0 {
		t.Fatal("off option ignored")
	}
}

func TestCrossfadeScreens(t *testing.T) {
	dir := os.Getenv("NADA_CROSSFADE_SCREENS")
	if dir == "" {
		t.Skip("NADA_CROSSFADE_SCREENS is not set")
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := fixture(1)
		a.Dark = dark
		a.CrossfadeSeconds = 4
		a.nav("Settings")
		tt := ui.NewTester(a.view, 1520, 960)
		click19(t, tt, "Settings Playback")
		tt.Advance(time.Second)
		if _, ok := tt.Find("4 sec"); !ok {
			t.Fatal("crossfade settings not visible", tt.Texts())
		}
		name := "Crossfade-Light.png"
		if dark {
			name = "Crossfade-Dark.png"
		}
		snapshot(t, tt, filepath.Join(dir, name))
	}
}

// Unlike the direct promotion unit test, this exercises the real MyGo
// mixer's natural end callback and actual overlapping player clocks. The
// fixture contains only silence. A host with no audio device uses MyGo's
// timed null output; this verifies scheduling, not audible quality.
func TestCrossfadeNaturalBoundary(t *testing.T) {
	a, old, next, first, second := fadeFixture(t)
	old.Seek(7 * time.Second)
	ended := make(chan struct{}, 1)
	off := old.OnEnd(func() {
		select {
		case ended <- struct{}{}:
		default:
		}
	})
	defer off()
	ticks := time.NewTicker(30 * time.Millisecond)
	defer ticks.Stop()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	sawOverlap := false
	for {
		select {
		case <-ticks.C:
			a.tickCrossfade(old, time.Now())
			if a.fadeActive && old.Playing() && next.Playing() && old.Volume() > 0 && old.Volume() < .71 && next.Volume() > .01 {
				sawOverlap = true
				if a.Last != first || math.Abs(old.Volume()+next.Volume()-.72) > 1e-4 {
					t.Fatal("invalid overlap state/gain sum", a.Last, old.Volume(), next.Volume())
				}
			}
		case <-ended:
			if !sawOverlap || !a.crossfadeEnded(old) {
				t.Fatal("natural end did not produce a valid crossfade", sawOverlap, a.fadeActive)
			}
			if a.player != next || a.Last != second || !next.Playing() || next.Position() < 800*time.Millisecond {
				t.Fatal("incoming did not continue across natural end", a.Last, next.Position())
			}
			return
		case <-deadline.C:
			t.Fatalf("no natural end callback; old=%v next=%v active=%v", old.Position(), next.Position(), a.fadeActive)
		}
	}
}

func TestCrossfadeInvalidSource(t *testing.T) {
	dir := t.TempDir()
	invalid := filepath.Join(dir, "broken.wav")
	if err := os.WriteFile(invalid, []byte("not an audio header"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, invalid, filepath.Join(dir, "missing.wav")} {
		if p := openCrossfadeStream(path); p != nil {
			p.Close()
			t.Fatal("invalid prefetch accepted", path)
		}
	}
}
