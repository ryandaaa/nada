package app

import (
	"encoding/binary"
	"math"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func makeSpectrumAppFixture(t *testing.T) string {
	t.Helper()
	// A stationary non-musical frequency test signal, not a song.
	const rate = 48000
	path, _ := gaplessTestWAV(t, t.TempDir(), "Spectrum test signal", rate, 1, rate*5, 1)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < rate*5; i++ {
		x := float64(i) / rate
		v := .24*math.Sin(2*math.Pi*120*x) + .23*math.Sin(2*math.Pi*1000*x) + .2*math.Sin(2*math.Pi*8000*x)
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(int16(math.Round(v*32767))))
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestSpectrumAppNative31(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	path := makeSpectrumAppFixture(t)
	a.paths = []string{path}
	a.songs[path] = readTrack(path)
	defer a.close()
	if !a.NoOnlineArt || a.SpectrumEnabled {
		t.Fatal("fresh privacy/spectrum defaults incorrect")
	}
	a.setSpectrum(true)
	if !a.playCollection([]string{path}, path) || a.currentSpectrum == nil {
		t.Fatal("real decoder tap missing", a.msg)
	}
	var bands [spectrumBands]float32
	var ok bool
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		bands, ok = a.currentSpectrumBands()
		if ok && a.trackPosition() > 200*time.Millisecond {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	maxBand := float32(0)
	for _, v := range bands {
		maxBand = max(maxBand, v)
	}
	if !ok || maxBand < .2 {
		t.Fatal("no measured spectrum", ok, bands)
	}
	a.toggle()
	a.full(true)
	tt := ui.NewTester(a.view, 1520, 960)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Source spectrum") {
		t.Fatal("spectrum missing", tt.Texts())
	}
	if d := os.Getenv("NADA_MILESTONE31"); d != "" {
		snapshot(t, tt, filepath.Join(d, "31-Source-Spectrum.png"))
	}
	a.seekTo(2 * time.Second)
	if _, ok := a.currentSpectrumBands(); ok {
		t.Fatal("spectrum used stale seek data")
	}
	a.setSpectrum(false)
	if _, ok := a.currentSpectrumBands(); ok {
		t.Fatal("disabled spectrum visible")
	}
}
func TestSpectrumGaplessOwnership31(t *testing.T) {
	a, keys := gaplessAppFixture(t, 80000, 80000)
	a.setSpectrum(true)
	if !a.playCollection(keys, keys[0]) || a.gaplessActive() == nil || a.currentSpectrum == nil {
		t.Fatal("gapless tap missing", a.msg)
	}
	first := a.currentSpectrum
	a.toggle()
	a.seekTo(time.Second)
	a.changeShuffle()
	if a.gaplessActive() != nil || a.currentSpectrum == nil || a.currentSpectrum == first {
		t.Fatal("detached tap still bound to old stream")
	}
	a.close()
	if a.currentSpectrum != nil || a.player != nil {
		t.Fatal("close retained analysis")
	}
}
