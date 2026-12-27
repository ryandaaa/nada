package app

import (
	"errors"
	"fmt"
	"io"
	"math"
	"nada/internal/media"
	"os"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// A five-band, fixed-frequency parametric EQ. The source decoder emits
// interleaved PCM; the filters operate at that source's sample rate before
// MyGo resamples/pans/mixes it. Settings are shared, histories are not.
var eqFrequencies = [5]float64{80, 250, 1000, 4000, 10000}
var eqLabels = [5]string{"80 Hz", "250 Hz", "1 kHz", "4 kHz", "10 kHz"}

const (
	eqMinDB = -12.0
	eqMaxDB = 12.0
	eqQ     = .85
)

type equalizerSettings struct {
	EqualizerEnabled bool
	EqualizerGains   [5]float64
}

type equalizerConfig struct {
	Enabled bool
	Gains   [5]float64
}

func eqClampDB(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return min(eqMaxDB, max(eqMinDB, v))
}

func (s equalizerSettings) config() equalizerConfig {
	c := equalizerConfig{Enabled: s.EqualizerEnabled}
	for i, v := range s.EqualizerGains {
		c.Gains[i] = eqClampDB(v)
	}
	return c
}

type equalizerControl struct {
	value atomic.Pointer[equalizerConfig]
}

func (c *equalizerControl) set(s equalizerSettings) {
	v := s.config()
	if old := c.value.Load(); old != nil && *old == v {
		return
	}
	c.value.Store(&v) // immutable snapshot for decoder workers
}
func (c *equalizerControl) load() equalizerConfig {
	if c != nil {
		if v := c.value.Load(); v != nil {
			return *v
		}
	}
	return equalizerConfig{}
}
func (a *app) equalizerControl() *equalizerControl {
	if a.audioEQ == nil {
		a.audioEQ = &equalizerControl{}
		a.audioEQ.set(a.equalizerSettings)
	}
	return a.audioEQ
}
func (a *app) publishEqualizer() {
	a.equalizerControl().set(a.equalizerSettings)
}
func (a *app) setEqualizer(enabled bool, gains [5]float64) {
	if enabled {
		a.detachGapless()
	}
	a.cancelCrossfade()
	a.EqualizerEnabled = enabled
	for i, v := range gains {
		a.EqualizerGains[i] = eqClampDB(v)
	}
	a.publishEqualizer()
	if a.player != nil {
		a.player.SetVolume(a.playVolume(a.Last))
	}
	a.crossfadeWatch()
	a.save()
	a.refresh()
}

// RBJ peaking biquad coefficients, normalized by a0. Frequencies near or
// above Nyquist are deliberately omitted, not folded back into the band.
type eqCoefficients struct {
	b0, b1, b2, a1, a2 float64
}

func eqPeaking(rate int, freq, db float64) (eqCoefficients, bool) {
	if rate <= 0 || freq <= 0 || freq >= .45*float64(rate) || db == 0 {
		return eqCoefficients{}, false
	}
	db = eqClampDB(db)
	if db == 0 {
		return eqCoefficients{}, false
	}
	amp := math.Pow(10, db/40)
	w := 2 * math.Pi * freq / float64(rate)
	c := math.Cos(w)
	alpha := math.Sin(w) / (2 * eqQ)
	a0 := 1 + alpha/amp
	b := eqCoefficients{(1 + alpha*amp) / a0, -2 * c / a0, (1 - alpha*amp) / a0, -2 * c / a0, (1 - alpha/amp) / a0}
	return b, true
}
func (c eqCoefficients) magnitude(freq float64, rate int) float64 {
	w := 2 * math.Pi * freq / float64(rate)
	z := complex(math.Cos(w), -math.Sin(w))
	z2 := z * z
	n := complex(c.b0, 0) + complex(c.b1, 0)*z + complex(c.b2, 0)*z2
	d := 1 + complex(c.a1, 0)*z + complex(c.a2, 0)*z2
	if real(d) == 0 && imag(d) == 0 {
		return 1
	}
	v := n / d
	return math.Hypot(real(v), imag(v))
}

// Estimate the cascade's maximum steady-state gain on a dense log sweep
// plus every band's exact center. Apply a 0.5dB cushion when boosting.
// Transient peaks can still exceed this estimate, so processed PCM is
// separately bounded. Flat/disabled configurations have no attenuation.
func eqHeadroom(coeffs []eqCoefficients, rate int) float64 {
	if len(coeffs) == 0 || rate <= 0 {
		return 1
	}
	peak := 1.0
	check := func(f float64) {
		m := 1.0
		for _, c := range coeffs {
			m *= c.magnitude(f, rate)
		}
		if !math.IsNaN(m) && !math.IsInf(m, 0) {
			peak = max(peak, m)
		}
	}
	for i := 0; i <= 256; i++ {
		f := min(.499*float64(rate), 10*math.Pow(max(1, float64(rate)/20), float64(i)/256))
		check(f)
	}
	for _, freq := range eqFrequencies {
		if freq < .5*float64(rate) {
			check(freq)
		}
	}
	if peak > 1.0001 {
		return 1 / (peak * math.Pow(10, .5/20))
	}
	return 1
}

type eqHistory struct{ z1, z2 float64 }

func (h *eqHistory) step(c eqCoefficients, x float64) float64 {
	y := c.b0*x + h.z1
	h.z1 = c.b1*x - c.a1*y + h.z2
	h.z2 = c.b2*x - c.a2*y
	if math.Abs(h.z1) < 1e-26 {
		h.z1 = 0
	}
	if math.Abs(h.z2) < 1e-26 {
		h.z2 = 0
	}
	if math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(h.z1) || math.IsInf(h.z1, 0) || math.IsNaN(h.z2) || math.IsInf(h.z2, 0) {
		*h = eqHistory{}
		return 0
	}
	return y
}

type equalizerBank struct {
	coeffs  [5]eqCoefficients
	hist    [2][5]eqHistory // MyGo emits only the first two input channels
	count   int
	preGain float64
}

func newEQBank(c equalizerConfig, rate int) equalizerBank {
	b := equalizerBank{preGain: 1}
	if !c.Enabled {
		return b
	}
	for i, freq := range eqFrequencies {
		if q, ok := eqPeaking(rate, freq, c.Gains[i]); ok {
			b.coeffs[b.count] = q
			b.count++
		}
	}
	b.preGain = eqHeadroom(b.coeffs[:b.count], rate)
	return b
}
func eqFinitePCM(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return max(-1, min(1, v))
}
func (b *equalizerBank) sample(ch int, x float64) float64 {
	x = eqFinitePCM(x)
	if b.count == 0 {
		return x
	}
	x *= b.preGain
	for i := 0; i < b.count; i++ {
		x = b.hist[ch][i].step(b.coeffs[i], x)
	}
	return eqFinitePCM(x)
}

// The wrapper is called by one MyGo decoding worker at a time, per stream.
// Only its control is shared. The enabled path transitions between filter
// banks over ~10ms to avoid a step on gain edits. Disabling itself is a
// strict raw PCM bypass (including the first subsequent read).
type equalizerDecoder struct {
	audio.Decoder
	control                      *equalizerControl
	closer                       io.Closer
	closeOnce                    sync.Once
	closeErr                     error
	rate, channels               int
	config                       equalizerConfig
	current, previous            equalizerBank
	transition, transitionFrames int
}

func newEqualizerDecoder(d audio.Decoder, closer io.Closer, ctl *equalizerControl) (*equalizerDecoder, error) {
	if d == nil {
		return nil, errors.New("no audio decoder")
	}
	rate, ch := d.SampleRate(), d.Channels()
	if rate < 1 || rate > 384000 || ch < 1 || ch > 32 {
		return nil, errors.New("unsupported audio sample rate or channel count")
	}
	return &equalizerDecoder{Decoder: d, closer: closer, control: ctl, rate: rate, channels: ch, transitionFrames: max(1, rate/100)}, nil
}

func (d *equalizerDecoder) reset() {
	d.config = equalizerConfig{}
	d.current = equalizerBank{preGain: 1}
	d.previous = equalizerBank{preGain: 1}
	d.transition = 0
}

func (d *equalizerDecoder) Read(buf []float32) (n int, err error) {
	defer func() {
		if recover() != nil {
			n = 0
			err = errors.New("audio decoder failed")
		}
	}()
	n, err = d.Decoder.Read(buf)
	if n < 0 || n > len(buf) || n%d.channels != 0 {
		return 0, errors.New("audio decoder produced invalid frame count")
	}
	c := d.control.load()
	if !c.Enabled {
		// Strictly bit-exact: no copy, conversion, clipping, or gain.
		if d.config.Enabled {
			d.reset()
		}
		return n, err
	}
	if c != d.config {
		d.previous = d.current
		d.current = newEQBank(c, d.rate)
		d.transition = 0
		d.config = c
	}
	// The flat bank is an identity transform once the previous edit's
	// transition has settled.
	if d.current.count == 0 && (d.previous.count == 0 || d.transition >= d.transitionFrames) {
		return n, err
	}
	for frame := 0; frame < n; frame += d.channels {
		blend := min(1, float64(d.transition)/float64(d.transitionFrames))
		for ch := 0; ch < min(d.channels, 2); ch++ {
			x := float64(buf[frame+ch])
			y := d.current.sample(ch, x)
			if blend < 1 {
				old := d.previous.sample(ch, x)
				y = old*(1-blend) + y*blend
			}
			buf[frame+ch] = float32(eqFinitePCM(y))
		}
		if d.transition < d.transitionFrames {
			d.transition++
		}
	}
	return n, err
}
func (d *equalizerDecoder) SetPosition(frame int64) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("audio decoder seek failed")
		}
	}()
	d.reset()
	return d.Decoder.SetPosition(frame)
}
func eqSafeClose(c io.Closer) (err error) {
	if c == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			err = errors.New("audio decoder close failed")
		}
	}()
	return c.Close()
}
func (d *equalizerDecoder) Close() error {
	d.closeOnce.Do(func() {
		if c, ok := d.Decoder.(io.Closer); ok {
			d.closeErr = eqSafeClose(c)
		}
		if d.closer != nil {
			e := eqSafeClose(d.closer)
			if d.closeErr == nil && !errors.Is(e, os.ErrClosed) {
				d.closeErr = e
			}
		}
	})
	return d.closeErr
}

// All existing registered audio formats use the same decoder as
// OpenStream. The wrapper owns the source file, and MyGo asynchronously
// closes it when the player's decoder worker exits.
func openEQPlayer(path string, ctl *equalizerControl) (*audio.Player, error) {
	p, _, err := openEQPlayerWithSpectrum(path, ctl, nil)
	return p, err
}
func openEQPlayerWithSpectrum(path string, ctl *equalizerControl, spec *spectrumControl, source ...*os.FileInfo) (p *audio.Player, tap *spectrumTap, err error) {
	// The decoder exclusively owns its file descriptor. Capture immutable
	// identity from that opened descriptor instead of retaining another
	// owner or trusting a path-level stat after the stream is created.
	if len(source) > 0 && source[0] != nil {
		*source[0] = nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, nil, errors.New("audio source is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	var wrapper *equalizerDecoder
	defer func() {
		if recover() != nil {
			p = nil
			err = errors.New("could not open audio decoder")
		}
		if p == nil {
			if tap != nil {
				tap.Close()
				tap = nil
			} else if wrapper != nil {
				wrapper.Close()
			} else {
				f.Close()
			}
		}
	}()
	opened, e := f.Stat()
	if e != nil || !sameWaveFile(st, opened) {
		return nil, nil, errors.New("audio source changed while opening")
	}
	mp4Codec, err := media.ValidateAudioContainer(f)
	if err != nil {
		return nil, nil, err
	}
	d, format, err := audio.NewDecoder(f)
	if err == nil && format == "mp4" && mp4Codec == "" {
		err = errors.New("MP4: unverified header")
	}
	if err != nil {
		if c, ok := d.(io.Closer); ok {
			eqSafeClose(c)
		}
		return nil, nil, err
	}
	wrapper, err = newEqualizerDecoder(d, f, ctl)
	if err != nil {
		if c, ok := d.(io.Closer); ok {
			eqSafeClose(c)
		}
		return nil, nil, err
	}
	p, tap = makeSpectrumPlayer(wrapper, spec)
	if p != nil && len(source) > 0 && source[0] != nil {
		*source[0] = opened
	}
	return p, tap, nil
}

type equalizerPreset struct {
	Name  string
	Gains [5]float64
}

var eqPresets = []equalizerPreset{
	{"Flat", [5]float64{}},
	{"Bass", [5]float64{6, 3, 0, -1, -1}},
	{"Vocal", [5]float64{-3, 0, 4, 2, -1}},
	{"Treble", [5]float64{-2, -1, 0, 3, 6}},
}

func eqDBLabel(v float64) string {
	v = eqClampDB(v)
	if v == 0 {
		return "0 dB"
	}
	return fmt.Sprintf("%+g dB", v)
}
func (s screen) equalizerPreferences() {
	c := s.c
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		s.text("Equalizer (experimental)").Font("Onest Bold").FontSize(13).Grow(1).Tooltip("Changes follow the decoded buffer (about one second). Out-of-range bands are skipped.")
		label := "EQ off"
		if s.EqualizerEnabled {
			label = "EQ on"
		}
		s.option(label, s.EqualizerEnabled, func() { s.setEqualizer(!s.EqualizerEnabled, s.EqualizerGains) })
	})
	ui.Row(c).Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
		for _, preset := range eqPresets {
			s.option(preset.Name, s.EqualizerEnabled && s.equalizerSettings.config().Gains == preset.Gains, func() { s.setEqualizer(true, preset.Gains) })
		}
	})
	if !s.EqualizerEnabled {
		return
	}
	ui.Row(c).Wrap().Gap(15).AlignItems(ui.Start).Children(func() {
		for i, label := range eqLabels {
			ui.Column(c).Width(65).Gap(5).AlignItems(ui.Center).Children(func() {
				v := eqClampDB(s.EqualizerGains[i])
				s.text(eqDBLabel(v)).FontSize(12).TextColor(s.mut)
				if s.equalizerSlider(label, &v).Changed() {
					gains := s.EqualizerGains
					gains[i] = v
					s.setEqualizer(true, gains)
				}
				s.text(label).FontSize(12)
			})
		}
	})
}

func (s screen) equalizerSlider(label string, v *float64) ui.Element {
	el := ui.SliderBase(s.c.Key("eq:"+label), v, eqMinDB, eqMaxDB).Vertical().Step(.5).
		Label("EQ " + label).Width(32).Height(96)
	ratio := float32((eqClampDB(*v) - eqMinDB) / (eqMaxDB - eqMinDB))
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		y0, y1 := r.Y+3, r.Y+r.H-3
		mid := (y0 + y1) / 2
		at := y1 - (y1-y0)*ratio
		x := r.X + r.W/2
		accent := ui.Hex("#294465")
		if s.Dark {
			accent = ui.Hex("#b9d7ff")
		}
		p.Fill(ui.Rect{X: x - 2, Y: y0, W: 4, H: y1 - y0}, s.mut, 2)
		if delta := float32(math.Abs(float64(at - mid))); delta > 1 {
			p.Fill(ui.Rect{X: x - 3, Y: min(at, mid), W: 6, H: delta}, accent, 3)
		}
		p.Fill(ui.Rect{X: x - 7, Y: mid - 1, W: 14, H: 2}, s.mut, 1)
		p.Fill(ui.Rect{X: x - 10, Y: at - 2, W: 20, H: 4}, accent, 2)
	})
}

// EQ has its own headroom; do not amplify processed PCM above unity.
func (a *app) playVolume(k string) float64 {
	v := media.EffectiveVolume(a.Volume, a.ReplayGainMode, a.songs[k].Gain)
	if a.EqualizerEnabled {
		return min(v, 1)
	}
	return v
}
