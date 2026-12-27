package app

import (
	"bytes"
	"context"
	"fmt"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func cueFixture(t *testing.T) (*app, string, time.Duration) {
	t.Helper()
	k := waveformSignalFixture(t)
	w, err := readWaveform(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(t.TempDir())
	a.Root = filepath.Dir(k)
	a.paths = []string{k}
	a.Last = k
	a.songs[k] = track{Title: "Quiet crossing", Artist: "Fictional ensemble", Length: w.duration}
	a.Queue = []string{k}
	a.rememberWaveform(a.waveformFile(k), waveformResult{data: w})
	return a, k, w.duration
}
func TestCueMarkersLocalLifecycle(t *testing.T) {
	a, k, d := cueFixture(t)
	original, e := os.ReadFile(k)
	if e != nil {
		t.Fatal(e)
	}
	a.Position = 5*time.Second + 123*time.Millisecond
	if e = a.addCueMarker(k, d); e != nil {
		t.Fatal(e)
	}
	a.Position = 2*time.Second + 444*time.Millisecond
	if e = a.addCueMarker(k, d); e != nil {
		t.Fatal(e)
	}
	m := a.CueMarkers[k]
	if len(m.Markers) != 2 || m.Markers[0].AtMS != 2444 || m.Markers[1].AtMS != 5123 || m.Markers[0].Label != "Marker 2" || m.Markers[1].Label != "Marker 1" {
		t.Fatal("stable sorted marker IDs", m)
	}
	if e = a.addCueMarker(k, d); e == nil || len(a.CueMarkers[k].Markers) != 2 {
		t.Fatal("duplicate position accepted")
	}
	if e = a.renameCueMarker(k, 2, "First chorus", d); e != nil {
		t.Fatal(e)
	}
	if e = a.seekCueMarker(k, 1, d); e != nil || a.Position != 5123*time.Millisecond || a.player != nil || a.Last != k {
		t.Fatal("saved seek started playback or changed current", a.Position, e)
	}
	reopened := newApp(a.dir)
	reopened.paths = []string{k}
	reopened.songs[k] = a.songs[k]
	reopened.Last = k
	if got := reopened.CueMarkers[k]; len(got.Markers) != 2 || got.Markers[0].Label != "First chorus" {
		t.Fatal("markers did not persist", got)
	}
	if e = reopened.renameCueMarker(k, 2, "", d); e != nil || reopened.CueMarkers[k].Markers[0].Label != "Marker 2" {
		t.Fatal("blank label didn't restore default", e)
	}
	if e = reopened.removeCueMarker(k, 1); e != nil || len(reopened.CueMarkers[k].Markers) != 1 {
		t.Fatal("marker removal", e)
	}
	if e = reopened.removeCueMarker(k, 2); e != nil || len(reopened.CueMarkers) != 0 {
		t.Fatal("last marker removed but empty set retained", e)
	}
	if b, e := os.ReadFile(k); e != nil || !bytes.Equal(original, b) {
		t.Fatal("source audio modified", e)
	}
}

func TestCueMarkersBoundsStaleAndOffline(t *testing.T) {
	a, k, d := cueFixture(t)
	a.Position = -time.Millisecond
	if e := a.addCueMarker(k, d); e == nil {
		t.Fatal("negative marker accepted")
	}
	a.Position = d
	if e := a.addCueMarker(k, d); e == nil {
		t.Fatal("end position accepted")
	}
	a.Position = 10 * time.Second
	if e := a.addCueMarker(k, 12*time.Second); e == nil {
		t.Fatal("marker exceeds indexed duration")
	}
	a.Position = time.Second
	if e := a.addCueMarker(k, 25*time.Hour); e == nil {
		t.Fatal("oversized duration accepted")
	}
	if e := a.addCueMarker("tg:1:2", d); e == nil {
		t.Fatal("Telegram marker accepted")
	}
	if e := a.addCueMarker(k, d); e != nil {
		t.Fatal(e)
	}
	for _, label := range []string{"a\nb", string([]byte{0xff}), string(make([]byte, 129))} {
		if e := a.renameCueMarker(k, 1, label, d); e == nil {
			t.Fatal("invalid label accepted", label)
		}
	}
	a.libraryRootStatuses = []libraryRootStatus{{Root: a.Root, Available: false}}
	if e := a.seekCueMarker(k, 1, d); e == nil {
		t.Fatal("offline seek accepted")
	}
	if e := a.addCueMarker(k, d); e == nil {
		t.Fatal("offline edit accepted")
	}
	a.libraryRootStatuses = nil
	st, e := os.Stat(k)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(k, st.ModTime().Add(time.Second), st.ModTime().Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	a.Position = 3 * time.Second
	if e = a.seekCueMarker(k, 1, d); e == nil || a.Position != 3*time.Second {
		t.Fatal("stale marker changed position", e, a.Position)
	}
	if e = a.addCueMarker(k, d); e == nil || len(a.CueMarkers[k].Markers) != 1 {
		t.Fatal("stale set silently replaced", e)
	}
	if e = a.renameCueMarker(k, 1, "Changed", d); e == nil {
		t.Fatal("stale marker edited")
	}
	if e = a.clearCueMarkers(k); e != nil || len(a.CueMarkers) != 0 {
		t.Fatal("explicit stale removal failed", e)
	}
	if e = a.addCueMarker(k, d); e != nil {
		t.Fatal("fresh marker refused after explicit clear", e)
	}
}

func TestCueMarkersCapsAndTransactionalFailure(t *testing.T) {
	a, k, d := cueFixture(t)
	for i := 0; i < cueMaxPerTrack; i++ {
		a.Position = time.Duration(i) * time.Millisecond
		if e := a.addCueMarker(k, d); e != nil {
			t.Fatal(e)
		}
	}
	a.Position = 100 * time.Millisecond
	if e := a.addCueMarker(k, d); e == nil || len(a.CueMarkers[k].Markers) != cueMaxPerTrack {
		t.Fatal("track cap ignored")
	}
	// Deep copy must isolate worker generations and UI mutations.
	cloned := cloneSettings(a.settings)
	v := a.CueMarkers[k]
	v.Markers[0].Label = "Temporary mutation"
	if cloned.CueMarkers[k].Markers[0].Label == "Temporary mutation" {
		t.Fatal("settings clone aliases marker slice")
	}
	v.Markers[0].Label = cueDefaultLabel(1)
	before := slices.Clone(v.Markers)
	if e := os.Mkdir(filepath.Join(a.dir, "state.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := a.renameCueMarker(k, 1, "Unsaved", d); e == nil || !slices.Equal(a.CueMarkers[k].Markers, before) {
		t.Fatal("failed save mutated original slice", e)
	}
	if e := a.removeCueMarker(k, 1); e == nil || !slices.Equal(a.CueMarkers[k].Markers, before) {
		t.Fatal("failed removal mutated state", e)
	}
	many := map[string]cueTrackMarkers{}
	for i := 0; i <= cueMaxTracks; i++ {
		many[filepath.Join(a.Root, fmt.Sprintf("%d.wav", i))] = v
	}
	if validCueStore(many) {
		t.Fatal("global track cap ignored")
	}
	many = map[string]cueTrackMarkers{}
	for i := 0; i <= cueMaxTotal/cueMaxPerTrack; i++ {
		many[filepath.Join(a.Root, fmt.Sprintf("%d.wav", i))] = v
	}
	if len(many) > cueMaxTracks || validCueStore(many) {
		t.Fatal("global marker cap ignored")
	}
}

func TestCueMarkersExpandedWaveformNative(t *testing.T) {
	assets.RegisterFonts()
	a, k, d := cueFixture(t)
	a.Position = 2*time.Second + 350*time.Millisecond
	// Synthetic list context: not additional audio fixtures.
	for i, name := range []string{"Afterglow", "Field notes", "Low tide", "Still water", "Westward", "Blue hour", "Horizon"} {
		key := fmt.Sprintf("cue-demo-%d.wav", i)
		a.paths = append(a.paths, key)
		a.songs[key] = track{Title: name, Artist: "Fictional ensemble", Album: "Illustrative collection", Length: time.Duration(180+i*15) * time.Second}
	}
	a.nav("Library")
	a.show("Now playing")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if _, ok := tt.Find("Markers"); ok {
		t.Fatal("marker UI appeared without expanded waveform")
	}
	click19(t, tt, "Waveform")
	tt.Advance(time.Second)
	click19(t, tt, "Markers")
	tt.Advance(time.Second)
	click19(t, tt, "Add marker")
	if len(a.CueMarkers[k].Markers) != 1 || a.CueMarkers[k].Markers[0].AtMS != 2350 {
		t.Fatal("native Add marker failed", a.CueMarkers)
	}
	click19(t, tt, "Rename marker 1")
	tt.Advance(time.Second)
	click19(t, tt, "Marker label")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Intro")
	click19(t, tt, "Save label")
	if a.CueMarkers[k].Markers[0].Label != "Intro" {
		t.Fatal("inline label failure", a.CueMarkers)
	}
	a.Position = 5 * time.Second
	tt.Frame()
	click19(t, tt, "Seek marker 1")
	if a.Position != 2350*time.Millisecond || a.player != nil {
		t.Fatal("seek started playback", a.Position)
	}
	// A second actual marker and a different playhead make both cue ticks
	// clearly distinguishable from the current-position line in evidence.
	a.Position = 5*time.Second + 200*time.Millisecond
	tt.Frame()
	click19(t, tt, "Add marker")
	if len(a.CueMarkers[k].Markers) != 2 {
		t.Fatal("second marker missing")
	}
	a.Position = 3700 * time.Millisecond
	tt.Move(700, 700)
	tt.Frame()
	if dir := os.Getenv("NADA_CUE_SCREENS"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "36-Markers-Light.png"))
	}
	a.Dark = true
	tt.Frame()
	if dir := os.Getenv("NADA_CUE_SCREENS"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "36-Markers-Dark.png"))
	}
	// Long/oversize audio need not have decoded peaks to use current
	// duration markers. The same optional panel remains accessible.
	a.rememberWaveform(a.waveformFile(k), waveformResult{message: errWaveformLimit.Error()})
	tt.Frame()
	if _, ok := tt.Find("Add marker"); !ok {
		t.Fatal("marker feature depends on waveform analysis")
	}
	a.Position = 3 * time.Second
	tt.Frame()
	click19(t, tt, "Add marker")
	if len(a.CueMarkers[k].Markers) != 3 {
		t.Fatal("could not add when waveform unavailable")
	}
	click19(t, tt, "Remove marker 1")
	if len(a.CueMarkers[k].Markers) != 2 {
		t.Fatal("native marker removal")
	}
	// A different inspected track must not change the active track by
	// clicking a saved marker. The direct API also enforces current key.
	a.Last = "another"
	if e := a.seekCueMarker(k, 2, d); e == nil {
		t.Fatal("noncurrent seek accepted")
	}
}

func TestCueMarkerPausedRealPlayer(t *testing.T) {
	a, k, d := cueFixture(t)
	f, e := os.Open(k)
	if e != nil {
		t.Fatal(e)
	}
	p, e := audio.OpenStream(f)
	if e != nil {
		f.Close()
		t.Fatal(e)
	}
	defer p.Close()
	a.player, a.file = p, f
	p.Seek(1700 * time.Millisecond)
	if e = a.addCueMarker(k, d); e != nil {
		t.Fatal(e)
	}
	p.Seek(5 * time.Second)
	if e = a.seekCueMarker(k, 1, d); e != nil || p.Playing() || a.player != p || p.Position() < 1695*time.Millisecond || p.Position() > 1705*time.Millisecond {
		t.Fatal("paused real-player seek failed", p.Position(), p.Playing(), e)
	}
}

// Replace the path with identical synthetic bytes and timestamps but a
// distinct file identity. A path-level stat or Size/Modified comparison
// alone would silently approve the wrong source.
func replaceCuePathSameMetadata(t *testing.T, k string) {
	t.Helper()
	old, err := os.Stat(k)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(k)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(filepath.Dir(k), "replacement.wav")
	if err = os.WriteFile(tmp, data, old.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(tmp, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(tmp, k); err != nil {
		t.Skip("platform cannot replace open audio path:", err)
	}
	now, err := os.Stat(k)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(old, now) || old.Size() != now.Size() || !old.ModTime().Equal(now.ModTime()) {
		t.Fatal("replacement fixture lacks same metadata/different identity")
	}
}

// MyGo intentionally renders a 5 ms gain ramp after Pause and reports
// audible (rather than queued) position. Drain that ramp before seeking;
// otherwise it can advance the new seek target by 5 ms under a busy mixer.
// Assert the settled position before and after the guard, not approximate
// equality with a marker located seconds earlier.
func settleCueIdentityPause(t *testing.T, p *audio.Player) {
	t.Helper()
	if p.Playing() {
		t.Fatal("fixture did not pause")
	}
	time.Sleep(300 * time.Millisecond)
	if p.Playing() {
		t.Fatal("fixture resumed during pause")
	}
}

func TestCueIdentityNormalActiveStream(t *testing.T) {
	a, k, d := cueFixture(t)
	defer a.close()
	if !a.start(k) || a.player == nil || a.playerSource == nil {
		t.Fatal("production start did not capture source", a.msg)
	}
	a.toggle() // pause
	settleCueIdentityPause(t, a.player)
	a.seekTo(time.Second)
	if e := a.addCueMarker(k, d); e != nil {
		t.Fatal(e)
	}
	a.seekTo(3 * time.Second)
	p := a.player
	position := a.trackPosition()
	if position != 3*time.Second || p.Playing() {
		t.Fatalf("fixture seek did not settle: %v, playing=%v", position, p.Playing())
	}
	replaceCuePathSameMetadata(t, k)
	if e := a.seekCueMarker(k, 1, d); e == nil || a.player != p || p.Playing() || a.trackPosition() != position {
		t.Fatalf("replaced active path accepted for seek: err=%v samePlayer=%v paused=%v before=%v after=%v", e, a.player == p, !p.Playing(), position, a.trackPosition())
	}
	if e := a.addCueMarker(k, d); e == nil || len(a.CueMarkers[k].Markers) != 1 {
		t.Fatal("replaced active path accepted for marker", e)
	}
	a.close()
	if a.playerSource != nil {
		t.Fatal("closed stream retained identity")
	}
}

func TestCueIdentityGaplessCurrentSegmentAndDetach(t *testing.T) {
	a, keys := gaplessAppFixture(t, 80000, 80000, 80000)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil || a.playerSource == nil {
		t.Fatal("gapless source not captured", a.msg)
	}
	p := a.player
	a.toggle()
	settleCueIdentityPause(t, p)
	p.Seek(a.gapless.decoder.SegmentStart(1) + time.Second)
	a.syncGapless()
	k := keys[1]
	info, e := os.Stat(k)
	if e != nil || a.Last != k || !sameWaveFile(a.playerSource, info) {
		t.Fatal("wrong audible segment source", a.Last, e)
	}
	if e = a.addCueMarker(k, a.trackDuration()); e != nil {
		t.Fatal(e)
	}
	a.seekTo(3 * time.Second)
	position := a.trackPosition()
	if position != 3*time.Second || p.Playing() {
		t.Fatalf("fixture seek did not settle: %v, playing=%v", position, p.Playing())
	}
	replaceCuePathSameMetadata(t, k)
	if e = a.seekCueMarker(k, 1, a.trackDuration()); e == nil || a.player != p || p.Playing() || a.trackPosition() != position {
		t.Fatalf("gapless segment identity guard failed: err=%v samePlayer=%v paused=%v before=%v after=%v", e, a.player == p, !p.Playing(), position, a.trackPosition())
	}
	if e = a.addCueMarker(k, a.trackDuration()); e == nil {
		t.Fatal("retargeted gapless source marked")
	}
	a.detachGapless()
	if a.player != nil || a.gaplessActive() != nil || a.playerSource != nil {
		t.Fatal("detaching resumed retargeted track")
	}
}

func TestCueIdentityCrossfadePromotion(t *testing.T) {
	a, old, _, _, second := fadeFixture(t)
	a.dir = t.TempDir()
	a.cancelCrossfade()
	a.fadeOutgoing = old
	a.fadeKey, a.fadePath = second, second
	a.fadeQueue = slices.Clone(a.Queue)
	a.fadeDuration = 2 * time.Second
	a.fadeGeneration++
	a.fadeOpening, a.fadeWorkerBusy = true, true
	var captured os.FileInfo
	next, tap, e := openEQPlayerWithSpectrum(second, a.equalizerControl(), a.spectrumControl(), &captured)
	if e != nil || captured == nil {
		t.Fatal("crossfade prefetch identity unavailable", e)
	}
	a.acceptFadeOpenSource(a.fadeGeneration, old, next, time.Now().Add(-time.Second), captured, tap)
	if a.fadeIncoming != next || !sameWaveFile(a.fadeSource, captured) {
		t.Fatal("acceptance lost incoming identity")
	}
	a.beginFadePlayback(8*time.Second, time.Now())
	replaceCuePathSameMetadata(t, second)
	if !a.crossfadeEnded(old) || a.player != next || a.Last != second || !sameWaveFile(a.playerSource, captured) {
		t.Fatal("promotion lost actual opened descriptor identity")
	}
	a.toggle()
	if e = a.addCueMarker(second, a.trackDuration()); e == nil {
		t.Fatal("promoted retargeted source marked")
	}
	if a.fadeSource != nil {
		t.Fatal("completed fade retained incoming identity")
	}
}
