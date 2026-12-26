package main

import (
	"errors"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
)

const spectrumBands = 24
const spectrumRingSeconds = 3

// An immutable epoch (low bit enable flag) prevents data from an earlier
// enabled session becoming visible after disable/enable while paused.
type spectrumControl struct{ state atomic.Uint64 }

func (c *spectrumControl) SetEnabled(enabled bool) {
	if c == nil {
		return
	}
	for {
		old := c.state.Load()
		if old&1 == 0 && !enabled || old&1 == 1 && enabled {
			return
		}
		if c.state.CompareAndSwap(old, old+1) {
			return
		}
	}
}
func (c *spectrumControl) Enabled() bool { return c != nil && c.state.Load()&1 == 1 }
func (c *spectrumControl) epoch() uint64 {
	if c == nil {
		return 0
	}
	return c.state.Load()
}

// spectrumTap is an analysis-only PCM wrapper. It never alters decoded
// samples or inserts playback latency beyond bounded copying. Source PCM
// after EQ is not the final mixed output, OS volume, DAC, or room sound.
// Front stereo is averaged to mono so opposite-phase content may cancel.
type spectrumTap struct {
	decoder  audio.Decoder
	ctl      *spectrumControl
	rate, ch int
	length   int64
	// MyGo serializes decode and seek, but guard external callers too.
	decodeMu        sync.Mutex
	pos             int64
	positionValid   bool
	closeErr        error
	mu              sync.Mutex
	ring            []float32
	begin, end      int64 // [begin,end) in absolute source frames
	epoch, revision uint64
	closed          bool
	// Scratch FFT data belongs to the caller/analysis mutex only.
	analysisMu sync.Mutex
	fft        []complex128
	window     []float64
	n          int
	windowSum  float64
	bandBins   [spectrumBands][2]int
}

func newSpectrumTap(d audio.Decoder, ctl *spectrumControl) (*spectrumTap, error) {
	if d == nil {
		return nil, errors.New("spectrum: missing decoder")
	}
	rate, ch := d.SampleRate(), d.Channels()
	if rate < 1000 || rate > 384000 || ch < 1 || ch > 32 {
		return nil, errors.New("spectrum: unsupported PCM layout")
	}
	n := 1024
	for n < rate/12 && n < 32768 {
		n *= 2
	}
	return &spectrumTap{decoder: d, ctl: ctl, rate: rate, ch: ch, length: d.Len(), n: n, positionValid: true}, nil
}
func (t *spectrumTap) SampleRate() int { return t.rate }
func (t *spectrumTap) Channels() int   { return t.ch }
func (t *spectrumTap) Len() int64      { return t.length }

func (t *spectrumTap) invalidateLocked() {
	t.begin, t.end = 0, 0
	t.revision++
}
func (t *spectrumTap) invalidate() {
	t.mu.Lock()
	t.invalidateLocked()
	t.mu.Unlock()
}
func spectrumFiniteSample(v float64) float32 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return float32(max(-1, min(1, v)))
}

func (t *spectrumTap) Read(buf []float32) (n int, err error) {
	t.decodeMu.Lock()
	defer t.decodeMu.Unlock()
	defer func() {
		if recover() != nil {
			t.positionValid = false
			t.invalidate()
			n, err = 0, errors.New("spectrum: decoder read failed")
		}
	}()
	if t.closed {
		return 0, io.ErrClosedPipe
	}
	n, err = t.decoder.Read(buf)
	if n < 0 || n > len(buf) || n%t.ch != 0 {
		t.positionValid = false
		t.invalidate()
		return 0, errors.New("spectrum: invalid decoder frame count")
	}
	frames := int64(n / t.ch)
	if frames > math.MaxInt64-t.pos {
		t.positionValid = false
		t.invalidate()
		return n, err
	}
	from := t.pos
	t.pos += frames
	epoch := t.ctl.epoch()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.epoch != epoch {
		t.epoch = epoch
		t.invalidateLocked()
	}
	if epoch&1 == 0 {
		t.ring = nil
		return n, err
	}
	if !t.positionValid || frames == 0 {
		return n, err
	}
	if t.ring == nil {
		t.ring = make([]float32, t.rate*spectrumRingSeconds)
	}
	if t.end != from || t.begin == t.end {
		t.begin, t.end = from, from
	}
	capacity := int64(len(t.ring))
	// A huge caller read remains bounded: only the newest 3 seconds can
	// be visible, so earlier samples need no analysis copy.
	skip := max(int64(0), frames-capacity)
	for i := skip; i < frames; i++ {
		index := int(i) * t.ch
		v := float64(buf[index])
		if t.ch > 1 {
			v = (v + float64(buf[index+1])) * .5
		}
		t.ring[(from+i)%capacity] = spectrumFiniteSample(v)
	}
	t.end = t.pos
	t.begin = max(t.begin, t.end-capacity)
	return n, err
}

func (t *spectrumTap) SetPosition(frame int64) (err error) {
	t.decodeMu.Lock()
	defer t.decodeMu.Unlock()
	defer func() {
		if recover() != nil {
			t.positionValid = false
			err = errors.New("spectrum: decoder seek failed")
		}
	}()
	if t.closed {
		return io.ErrClosedPipe
	}
	if frame < 0 || t.length >= 0 && frame > t.length {
		return errors.New("spectrum: seek outside source")
	}
	t.invalidate()
	t.positionValid = false
	if err = t.decoder.SetPosition(frame); err != nil {
		return err
	}
	t.pos, t.positionValid = frame, true
	return nil
}
func (t *spectrumTap) Close() (err error) {
	t.decodeMu.Lock()
	defer t.decodeMu.Unlock()
	if t.closed {
		return t.closeErr
	}
	t.mu.Lock()
	t.closed = true
	t.ring = nil
	t.invalidateLocked()
	t.mu.Unlock()
	defer func() {
		if recover() != nil {
			t.closeErr = errors.New("spectrum: decoder close failed")
			err = t.closeErr
		}
	}()
	if c, ok := t.decoder.(io.Closer); ok {
		t.closeErr = c.Close()
	}
	return t.closeErr
}

// setupFFT is lazy, once per enabled tap (outside decoder worker).
func (t *spectrumTap) setupFFT() {
	if t.fft != nil {
		return
	}
	t.fft = make([]complex128, t.n)
	t.window = make([]float64, t.n)
	for i := range t.n {
		v := .5 - .5*math.Cos(2*math.Pi*float64(i)/float64(t.n-1))
		t.window[i] = v
		t.windowSum += v
	}
	// Log bands from 20Hz to the lower of 20kHz and Nyquist. Very
	// narrow bass bands can share one nearest bin at lower resolution.
	maxHz := min(20000, float64(t.rate)/2)
	for i := range spectrumBands {
		lo := 20 * math.Pow(maxHz/20, float64(i)/spectrumBands)
		hi := 20 * math.Pow(maxHz/20, float64(i+1)/spectrumBands)
		start := max(1, int(math.Ceil(lo*float64(t.n)/float64(t.rate))))
		end := min(t.n/2+1, int(math.Ceil(hi*float64(t.n)/float64(t.rate))))
		if start >= end {
			start = min(t.n/2, max(1, int(math.Round(math.Sqrt(lo*hi)*float64(t.n)/float64(t.rate)))))
			end = start + 1
		}
		t.bandBins[i] = [2]int{start, end}
	}
}

func spectrumFFT(x []complex128) {
	n := len(x)
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for width := 2; width <= n; width *= 2 {
		theta := -2 * math.Pi / float64(width)
		s, c := math.Sincos(theta)
		step := complex(c, s)
		half := width / 2
		for i := 0; i < n; i += width {
			w := complex(1, 0)
			for k := 0; k < half; k++ {
				a, b := x[i+k], w*x[i+k+half]
				x[i+k], x[i+k+half] = a+b, a-b
				w *= step
			}
		}
	}
}

// SpectrumAt queries only a trailing window ending at the player's heard
// source-relative position. It rejects stale, future, overwritten, or
// pre-seek samples. Silence is valid data (all zero bands); false means
// no matching decoded PCM is available and the UI must not fake it.
func (t *spectrumTap) SpectrumAt(position time.Duration) ([spectrumBands]float32, bool) {
	var bands [spectrumBands]float32
	epoch := t.ctl.epoch()
	if epoch&1 == 0 || position < 0 {
		return bands, false
	}
	// Duration is rounded by Player.Position; nearest frame recovers the
	// actual clock for integer-frame positions (within half a sample).
	frame := int64(position/time.Second)*int64(t.rate) + (int64(position%time.Second)*int64(t.rate)+int64(time.Second)/2)/int64(time.Second)
	begin := frame - int64(t.n)
	t.analysisMu.Lock()
	defer t.analysisMu.Unlock()
	t.setupFFT()
	t.mu.Lock()
	if t.closed || t.epoch != epoch || len(t.ring) == 0 || begin < t.begin || frame > t.end {
		t.mu.Unlock()
		return bands, false
	}
	revision := t.revision
	capacity := int64(len(t.ring))
	// Remove DC to avoid a false low-frequency response from bias.
	var mean float64
	for i := range t.n {
		mean += float64(t.ring[(begin+int64(i))%capacity])
	}
	mean /= float64(t.n)
	for i := range t.n {
		t.fft[i] = complex((float64(t.ring[(begin+int64(i))%capacity])-mean)*t.window[i], 0)
	}
	t.mu.Unlock()
	spectrumFFT(t.fft)
	for i, bin := range t.bandBins {
		peak := 0.0
		for j := bin[0]; j < bin[1]; j++ {
			x := t.fft[j]
			amp := 2 * math.Hypot(real(x), imag(x)) / t.windowSum
			peak = max(peak, amp)
		}
		if peak > 0 {
			db := 20 * math.Log10(peak)
			bands[i] = float32(max(0, min(1, (db+72)/72)))
		}
	}
	t.mu.Lock()
	ok := !t.closed && t.revision == revision && t.epoch == epoch
	t.mu.Unlock()
	if !ok || t.ctl.epoch() != epoch {
		return [spectrumBands]float32{}, false
	}
	return bands, true
}

var _ audio.Decoder = (*spectrumTap)(nil)
var _ io.Closer = (*spectrumTap)(nil)
