package app

import (
	"io"
	"math"
	"nada/internal/assets"
	"nada/internal/media"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// All signals below are synthetic, non-musical test PCM. Sine carriers
// verify frequency response; silence and impulses verify state and bounds.
type eqTestPCM struct {
	rate, ch int
	samples  []float32
	pos      int
	closed   int
}

func (d *eqTestPCM) SampleRate() int { return d.rate }
func (d *eqTestPCM) Channels() int   { return d.ch }
func (d *eqTestPCM) Len() int64      { return int64(len(d.samples) / d.ch) }
func (d *eqTestPCM) Read(buf []float32) (int, error) {
	n := min(len(buf)/d.ch*d.ch, len(d.samples)-d.pos)
	copy(buf, d.samples[d.pos:d.pos+n])
	d.pos += n
	if d.pos == len(d.samples) {
		return n, io.EOF
	}
	return n, nil
}
func (d *eqTestPCM) SetPosition(frame int64) error {
	d.pos = int(min(max(0, frame), d.Len())) * d.ch
	return nil
}
func (d *eqTestPCM) Close() error { d.closed++; return nil }

type eqTestCloser struct{ count int }

func (c *eqTestCloser) Close() error { c.count++; return nil }

func eqSinePCM(rate, ch, frames int, freq, amp float64) []float32 {
	out := make([]float32, frames*ch)
	for i := 0; i < frames; i++ {
		out[i*ch] = float32(amp * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)))
	}
	return out // second channel, if any, intentionally silent
}
func eqDecode(t *testing.T, pcm []float32, rate, ch int, ctl *equalizerControl) []float32 {
	t.Helper()
	d, err := newEqualizerDecoder(&eqTestPCM{rate: rate, ch: ch, samples: pcm}, nil, ctl)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	buf := make([]float32, 1024*ch)
	var out []float32
	for {
		n, err := d.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 {
			t.Fatal(err, n)
		}
	}
	return out
}
func eqRMS(data []float32, channels, skip int) float64 {
	sum := 0.0
	count := 0
	for i := skip * channels; i < len(data); i += channels {
		v := float64(data[i])
		sum += v * v
		count++
	}
	if count == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(count))
}
func TestEqualizerBypassAndFlat(t *testing.T) {
	pcm := []float32{0, math.Float32frombits(0x80000000), .25, -.8, 1, -1, math.Float32frombits(1)}
	ctl := &equalizerControl{}
	ctl.set(equalizerSettings{EqualizerEnabled: false, EqualizerGains: [5]float64{12, 12, 12, 12, 12}})
	for _, enabled := range []bool{false, true} {
		if enabled {
			ctl.set(equalizerSettings{EqualizerEnabled: true})
		}
		got := eqDecode(t, pcm, 48000, 1, ctl)
		if len(got) != len(pcm) {
			t.Fatal("length changed")
		}
		for i, v := range pcm {
			if math.Float32bits(got[i]) != math.Float32bits(v) {
				t.Fatalf("bypass differs at sample %d", i)
			}
		}
	}
}
func TestEqualizerFrequencyResponse(t *testing.T) {
	const rate = 48000
	ctl := &equalizerControl{}
	signal := func(freq float64) []float32 { return eqSinePCM(rate, 1, rate*2, freq, .18) }
	center, other := signal(1000), signal(8000)
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: [5]float64{0, 0, 6, 0, 0}})
	centerBoost := eqRMS(eqDecode(t, center, rate, 1, ctl), 1, rate/2)
	otherBoost := eqRMS(eqDecode(t, other, rate, 1, ctl), 1, rate/2)
	ratio := 20 * math.Log10(centerBoost/otherBoost)
	if ratio < 5.4 || ratio > 6.2 {
		t.Fatal("center boost relative response (dB)", ratio)
	}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: [5]float64{0, 0, -6, 0, 0}})
	centerCut := eqRMS(eqDecode(t, center, rate, 1, ctl), 1, rate/2)
	otherCut := eqRMS(eqDecode(t, other, rate, 1, ctl), 1, rate/2)
	ratio = 20 * math.Log10(centerCut/otherCut)
	if ratio > -5.4 || ratio < -6.2 {
		t.Fatal("center cut relative response (dB)", ratio)
	}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: eqPresets[1].Gains})
	bass := eqRMS(eqDecode(t, signal(80), rate, 1, ctl), 1, rate/2)
	high := eqRMS(eqDecode(t, other, rate, 1, ctl), 1, rate/2)
	if bass <= 1.7*high {
		t.Fatal("Bass preset does not alter relative frequency response", bass, high)
	}
}
func TestEqualizerNyquistBoundsStereo(t *testing.T) {
	ctl := &equalizerControl{}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: [5]float64{math.NaN(), math.Inf(1), 99, -99, 6}})
	c := ctl.load()
	if c.Gains != [5]float64{0, 0, 12, -12, 6} {
		t.Fatal("invalid gains", c.Gains)
	}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: [5]float64{0, 0, 0, 12, 12}})
	// Both requested centers exceed an 8 kHz source's Nyquist.
	input := eqSinePCM(8000, 2, 16000, 800, .9)
	out := eqDecode(t, input, 8000, 2, ctl)
	for i, v := range input {
		if math.Float32bits(out[i]) != math.Float32bits(v) {
			t.Fatal("Nyquist bands folded or modified PCM", i)
		}
	}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: [5]float64{12, 12, 12, 12, 12}})
	input[0] = 1
	input[16] = math.Float32frombits(0x7fc00000)
	input[20] = float32(math.Inf(1))
	out = eqDecode(t, input, 8000, 2, ctl)
	for i, v := range out {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v > 1 || v < -1 {
			t.Fatal("unbounded processed PCM", i, v)
		}
		if i%2 == 1 && v != 0 {
			t.Fatal("left/right filter state crosstalk", i, v)
		}
	}
}
func TestEqualizerLiveSeekIsolationAndClose(t *testing.T) {
	ctl := &equalizerControl{}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: eqPresets[1].Gains})
	input := eqSinePCM(48000, 1, 48000, 250, .4)
	oneRaw := &eqTestPCM{rate: 48000, ch: 1, samples: input}
	twoRaw := &eqTestPCM{rate: 48000, ch: 1, samples: input}
	closer := &eqTestCloser{}
	one, err := newEqualizerDecoder(oneRaw, closer, ctl)
	if err != nil {
		t.Fatal(err)
	}
	two, err := newEqualizerDecoder(twoRaw, nil, ctl)
	if err != nil {
		t.Fatal(err)
	}
	defer two.Close()
	a, b := make([]float32, 2048), make([]float32, 2048)
	if _, err := one.Read(a); err != nil {
		t.Fatal(err)
	}
	if _, err := one.Read(a); err != nil {
		t.Fatal(err)
	}
	if err := one.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	if _, err := one.Read(a); err != nil {
		t.Fatal(err)
	}
	if _, err := two.Read(b); err != nil {
		t.Fatal(err)
	}
	for i, v := range a {
		if v != b[i] {
			t.Fatal("seek reset or per-stream independence", i)
		}
	}
	ctl.set(equalizerSettings{EqualizerEnabled: false, EqualizerGains: eqPresets[1].Gains})
	if _, err := one.Read(a); err != nil {
		t.Fatal(err)
	}
	for i, v := range a {
		if math.Float32bits(v) != math.Float32bits(input[2048+i]) {
			t.Fatal("live disabled bypass differs", i)
		}
	}
	one.Close()
	one.Close()
	if closer.count != 1 || oneRaw.closed != 1 {
		t.Fatal("source ownership not closed exactly once", closer.count, oneRaw.closed)
	}
}

func TestEqualizerConcurrentControl(t *testing.T) {
	ctl := &equalizerControl{}
	input := eqSinePCM(48000, 2, 96000, 1200, .5)
	d, err := newEqualizerDecoder(&eqTestPCM{rate: 48000, ch: 2, samples: input}, nil, ctl)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			ctl.set(equalizerSettings{EqualizerEnabled: i%2 == 0, EqualizerGains: eqPresets[i%len(eqPresets)].Gains})
		}
	}()
	buf := make([]float32, 2048)
	for {
		n, err := d.Read(buf)
		for _, v := range buf[:n] {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v > 1 || v < -1 {
				t.Fatal("invalid live PCM", v)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestEqualizerActualOpen(t *testing.T) {
	path := silentWAV19(t, "equalizer-player")
	ctl := &equalizerControl{}
	ctl.set(equalizerSettings{EqualizerEnabled: true, EqualizerGains: eqPresets[3].Gains})
	p, err := openEQPlayer(path, ctl)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Duration() != readTrack(path).Length {
		t.Fatal("wrapped stream duration", p.Duration())
	}
	p.SetVolume(.63).SetSpeed(1.25)
	ctl.set(equalizerSettings{EqualizerEnabled: false})
	if p.Volume() != .63 || p.Speed() != 1.25 {
		t.Fatal("EQ unexpectedly changed transport/volume")
	}
	if _, err := openEQPlayer(filepath.Join(t.TempDir(), "missing.wav"), ctl); err == nil {
		t.Fatal("missing file should error")
	}
}

func TestEqualizerSettingsNative(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	tt := ui.NewTester(func(c *ui.Context) {
		s := screen{app: a, c: c, ink: ui.Hex("#19202b"), paper: ui.Hex("#fafbfe"), bg: ui.Hex("#e1eaf5"), soft: ui.Hex("#edf0f6"), mut: ui.Hex("#657185")}
		ui.Column(c).Fill().Padding(32).Gap(18).Background(s.paper).Children(s.equalizerPreferences)
	}, 1100, 600)
	if a.EqualizerEnabled {
		t.Fatal("EQ should start disabled")
	}
	click19(t, tt, "Bass")
	if !a.EqualizerEnabled || a.EqualizerGains != eqPresets[1].Gains || a.equalizerControl().load().Gains != eqPresets[1].Gains {
		t.Fatal("preset not applied")
	}
	r, ok := tt.Find("EQ 1 kHz")
	if !ok {
		t.Fatal("slider missing", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+.18*r.H)
	tt.Frame()
	if a.EqualizerGains[2] <= 0 || a.equalizerControl().load().Gains[2] != a.EqualizerGains[2] {
		t.Fatal("native gain did not update DSP", a.EqualizerGains)
	}
	persist := newApp(a.dir)
	if !persist.EqualizerEnabled || persist.EqualizerGains != a.EqualizerGains {
		t.Fatal("settings did not persist")
	}
	click19(t, tt, "EQ on")
	if a.EqualizerEnabled || a.equalizerControl().load().Enabled {
		t.Fatal("live EQ off failed")
	}
}

func TestEqualizerScreens(t *testing.T) {
	dir := os.Getenv("NADA_EQ_SCREENS")
	if dir == "" {
		t.Skip("NADA_EQ_SCREENS not set")
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := fixture(1)
		a.Dark = dark
		a.EqualizerEnabled = true
		a.EqualizerGains = eqPresets[1].Gains
		a.nav("Settings")
		tt := ui.NewTester(a.view, 1520, 960)
		click19(t, tt, "Settings Playback")
		tt.Scroll(1100, 650, 0, 750)
		tt.Advance(time.Second)
		if _, ok := tt.Find("EQ 1 kHz"); !ok {
			t.Fatal("native EQ sliders not visible", tt.Texts())
		}
		name := "Equalizer-Light.png"
		if dark {
			name = "Equalizer-Dark.png"
		}
		snapshot(t, tt, filepath.Join(dir, name))
	}
}

var _ audio.Decoder = (*equalizerDecoder)(nil)
var _ io.Closer = (*equalizerDecoder)(nil)

// Test the integrated normal playback entry point, including ReplayGain's
// downstream cap when altered PCM is enabled and atomic control reuse.
func TestEqualizerPlaybackLifecycle(t *testing.T) {
	a := newApp("")
	defer a.close()
	path := silentWAV19(t, "eq-lifecycle")
	track := readTrack(path)
	track.Gain = media.ReplayGain{TrackDB: 12, TrackPeak: .2, HasTrack: true}
	a.songs[path] = track
	a.paths = []string{path}
	a.ReplayGainMode = "Track"
	a.Volume = .72
	a.start(path)
	p := a.player
	if p == nil || p.Volume() <= 1 || a.equalizerControl().load().Enabled {
		t.Fatal("default no-EQ playback should preserve gain", a.msg)
	}
	ctl := a.equalizerControl()
	a.setEqualizer(true, eqPresets[1].Gains)
	if a.player != p || p.Volume() > 1 || !ctl.load().Enabled || ctl.load().Gains != eqPresets[1].Gains {
		t.Fatal("EQ enable restarted the stream or exceeded post-EQ gain", p.Volume())
	}
	next := openCrossfadeStream(path, ctl)
	if next == nil {
		t.Fatal("crossfade preopen cannot use same EQ control")
	}
	defer next.Close()
	a.setEqualizer(false, eqPresets[1].Gains)
	if a.player != p || a.equalizerControl() != ctl || ctl.load().Enabled || p.Volume() <= 1 {
		t.Fatal("EQ disable failed to restore existing playback/gain")
	}
}

func TestEqualizerInvalidSource(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "invalid.wav")
	if err := os.WriteFile(bad, []byte("not an audio file"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, bad, filepath.Join(dir, "missing.wav")} {
		p, err := openEQPlayer(path, &equalizerControl{})
		if p != nil {
			p.Close()
			t.Fatal("invalid source produced player", path)
		}
		if err == nil {
			t.Fatal("invalid source returned no error", path)
		}
	}
}
