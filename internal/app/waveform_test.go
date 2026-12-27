package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// A deterministic non-musical PCM test signal: silent and alternating signed
// sample blocks at different amplitudes. Not a musical composition or asset.
func waveformSignalFixture(t *testing.T) string {
	t.Helper()
	const rate = 8000
	const seconds = 8
	const count = rate * seconds
	const byteCount = count * 2
	b := make([]byte, 44+byteCount)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], 36+byteCount)
	copy(b[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], 1)
	binary.LittleEndian.PutUint16(b[22:24], 1)
	binary.LittleEndian.PutUint32(b[24:28], rate)
	binary.LittleEndian.PutUint32(b[28:32], rate*2)
	binary.LittleEndian.PutUint16(b[32:34], 2)
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:40], "data")
	binary.LittleEndian.PutUint32(b[40:44], byteCount)
	amps := [16]int16{0, 0, 4000, 9000, 3000, 18000, 28000, 12000, 23000, 15000, 28000, 6000, 22000, 11000, 4000, 0}
	for i := range count {
		a := amps[min(15, i/(count/16))]
		if i%2 == 1 {
			a = -a
		}
		binary.LittleEndian.PutUint16(b[44+i*2:46+i*2], uint16(a))
	}
	path := filepath.Join(t.TempDir(), "waveform-test-signal.wav")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestWaveformRealDecoder(t *testing.T) {
	path := waveformSignalFixture(t)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w, err := readWaveform(context.Background(), path)
	if err != nil || len(w.peaks) != waveformBins || w.duration != 8*time.Second {
		t.Fatalf("PCM analysis: %v %d %v", err, len(w.peaks), w.duration)
	}
	if w.peaks[0] != (audio.Peak{}) {
		t.Fatal("silence must not invent waveform amplitude")
	}
	if p := w.peaks[200]; p.Min > -.8 || p.Max < .8 {
		t.Fatalf("known pulse not represented: %+v", p)
	}
	if p := w.peaks[len(w.peaks)-1]; p.Min != 0 || p.Max != 0 {
		t.Fatal("silent tail should be flat")
	}
	if after, e := os.ReadFile(path); e != nil || !bytes.Equal(original, after) {
		t.Fatal("waveform modified source", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readWaveform(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled decode", err)
	}
	tooBig := filepath.Join(t.TempDir(), "oversized.wav")
	if err := os.WriteFile(tooBig, []byte{}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(tooBig, waveformFileLimit+1); err != nil {
		t.Fatal(err)
	}
	if _, err := readWaveform(context.Background(), tooBig); !errors.Is(err, errWaveformLimit) {
		t.Fatal("oversize not rejected", err)
	}
}

type infiniteWaveDecoder struct{}

func (infiniteWaveDecoder) SampleRate() int         { return 8000 }
func (infiniteWaveDecoder) Channels() int           { return 1 }
func (infiniteWaveDecoder) Len() int64              { return 1 }
func (infiniteWaveDecoder) SetPosition(int64) error { return nil }
func (infiniteWaveDecoder) Read(buf []float32) (int, error) {
	for i := range buf {
		buf[i] = 1
	}
	return len(buf), nil
}
func TestWaveformDecoderBudget(t *testing.T) {
	d := &waveBudgetDecoder{Decoder: infiniteWaveDecoder{}, Context: context.Background(), left: 1024}
	p, _, err := audio.ReadPeaks(d, 1)
	if !errors.Is(err, errWaveformLimit) || p != nil {
		t.Fatal("underreported decoder must not allocate unbounded peaks", err)
	}
}
func TestWaveformCacheAndScope(t *testing.T) {
	a := newApp("")
	for i := range waveformCacheSize + 5 {
		k := waveformKey{track: fmt.Sprint(i), path: fmt.Sprintf("%d.wav", i)}
		a.rememberWaveform(k, waveformResult{message: "Unavailable"})
	}
	if len(a.waveformCache) != waveformCacheSize {
		t.Fatal("cache capacity")
	}
	k := waveformKey{track: "36", path: "36.wav"}
	if _, ok := a.waveformCache[k]; !ok {
		t.Fatal("newest cache item missing")
	}
	a.invalidateWaveformTracks([]string{k.track}, nil)
	if _, ok := a.waveformCache[k]; ok {
		t.Fatal("file refresh retained stale peaks")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.waveformRunning = &waveformJob{key: waveformKey{track: "old", path: "old"}, cancel: cancel}
	a.waveformExpanded = true
	a.Last = "new"
	a.panel = "Now playing"
	a.waveformScope()
	if ctx.Err() != context.Canceled {
		t.Fatal("track change must cancel decoder")
	}
	if got := a.waveformFile("tg:uncached"); got.path != "" {
		t.Fatal("uncached Telegram track must not initiate network")
	}
	a.tg.cache = map[string]string{"tg:cached": "stored.wav"}
	if got := a.waveformFile("tg:cached"); got.path != "stored.wav" {
		t.Fatal("cached Telegram file not resolved")
	}
}
func TestWaveformNativePreviewAndSeek(t *testing.T) {
	assets.RegisterFonts()
	path := waveformSignalFixture(t)
	w, err := readWaveform(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp("")
	a.paths = []string{path, "other.wav", "another.wav"}
	a.songs[path] = track{Title: "Local waveform test", Artist: "Synthetic fixture", Album: "Demo", Length: w.duration}
	a.songs["other.wav"] = track{Title: "Second file", Artist: "Synthetic fixture", Length: 220 * time.Second}
	a.songs["another.wav"] = track{Title: "Third file", Artist: "Synthetic fixture", Length: 198 * time.Second}
	a.rememberWaveform(a.waveformFile(path), waveformResult{data: w})
	a.nav("Library")
	a.inspectTrack(path)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "Waveform")
	tt.Advance(time.Second)
	r, ok := tt.Find("Waveform preview")
	if !ok {
		t.Fatal("waveform preview not displayed", tt.Texts())
	}
	tt.Move(r.X+r.W*.8, r.Y+r.H/2)
	tt.Frame()
	if _, ok := tt.Find("Waveform time 0:06"); !ok {
		t.Fatalf("hover does not report source position: %v", tt.Texts())
	}
	if dir := os.Getenv("NADA_WAVEFORM_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "22-Waveform-Preview-Light.png"))
	}
	tt.ClickAt(r.X+r.W*.8, r.Y+r.H/2)
	tt.Frame()
	if a.Last != "" || a.player != nil {
		t.Fatal("inspecting another track waveform started playback")
	}
	// Current, paused/restored track can change its saved seek position.
	a.Last = path
	a.Position = 2 * time.Second
	a.Dark = true
	a.show("Now playing")
	tt.Frame()
	tt.Advance(time.Second)
	r, ok = tt.Find("Waveform seek")
	if !ok {
		t.Fatal("playing/current waveform seek not displayed", tt.Texts())
	}
	tt.ClickAt(r.X+r.W*.74, r.Y+r.H/2)
	tt.Frame()
	if a.Position < 5*time.Second || a.Position > 7*time.Second || a.player != nil {
		t.Fatalf("paused waveform seek failed: %v", a.Position)
	}
	if dir := os.Getenv("NADA_WAVEFORM_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "22-Waveform-Seek-Dark.png"))
	}
}
