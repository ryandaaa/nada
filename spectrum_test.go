package main

import (
	"fmt"
	"io"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

// Synthetic isolated test tones/impulse/silence, not musical material.
type spectrumFixture struct {
	rate, ch    int
	length, pos int64
	sample      func(int64, int) float32
	closed      int
}

func (f *spectrumFixture) SampleRate() int           { return f.rate }
func (f *spectrumFixture) Channels() int             { return f.ch }
func (f *spectrumFixture) Len() int64                { return f.length }
func (f *spectrumFixture) SetPosition(n int64) error { f.pos = n; return nil }
func (f *spectrumFixture) Read(b []float32) (int, error) {
	frames := min(int64(len(b)/f.ch), f.length-f.pos)
	for i := range frames {
		for c := range f.ch {
			b[int(i)*f.ch+c] = f.sample(f.pos+i, c)
		}
	}
	f.pos += frames
	if f.pos >= f.length {
		return int(frames) * f.ch, io.EOF
	}
	return int(frames) * f.ch, nil
}
func (f *spectrumFixture) Close() error { f.closed++; return nil }
func makeSpectrumFixture(t *testing.T, sample func(int64, int) float32) (*spectrumTap, *spectrumControl, *spectrumFixture) {
	t.Helper()
	f := &spectrumFixture{rate: 48000, ch: 2, length: 48000 * 12, sample: sample}
	ctl := &spectrumControl{}
	ctl.SetEnabled(true)
	tap, e := newSpectrumTap(f, ctl)
	if e != nil {
		t.Fatal(e)
	}
	return tap, ctl, f
}
func spectrumReadFrames(t *testing.T, tap *spectrumTap, frames int) {
	t.Helper()
	b := make([]float32, min(1024, frames)*tap.Channels())
	for frames > 0 {
		want := min(len(b), frames*tap.Channels())
		n, e := tap.Read(b[:want])
		if n != want || e != nil && e != io.EOF {
			t.Fatal(n, e, want)
		}
		frames -= n / tap.Channels()
	}
}
func TestSpectrumRealFFTAndPassthrough(t *testing.T) {
	for _, freq := range []float64{120, 1000, 8000} {
		sample := func(i int64, c int) float32 { return float32(.5 * math.Sin(2*math.Pi*freq*float64(i)/48000)) }
		tap, _, f := makeSpectrumFixture(t, sample)
		buf := make([]float32, 48000*2)
		n, e := tap.Read(buf)
		if n != len(buf) || e != nil {
			t.Fatal(n, e)
		}
		for i, v := range buf {
			if math.Float32bits(v) != math.Float32bits(sample(int64(i/2), i%2)) {
				t.Fatal("tap changed PCM", i)
			}
		}
		bands, ok := tap.SpectrumAt(time.Second)
		if !ok {
			t.Fatal("missing real PCM")
		}
		peak := 0
		for i, v := range bands {
			if v > bands[peak] {
				peak = i
			}
		}
		expected := int(math.Log(freq/20) / math.Log(20000.0/20) * spectrumBands)
		if math.Abs(float64(peak-expected)) > 1 || bands[peak] < .85 || bands[peak] > .97 {
			t.Fatal("wrong frequency/amplitude", freq, peak, expected, bands)
		}
		if bands[(peak+12)%spectrumBands] > .1 {
			t.Fatal("excess remote frequency energy", freq, bands)
		}
		tap.Close()
		tap.Close()
		if f.closed != 1 {
			t.Fatal("decoder ownership", f.closed)
		}
	}
}
func TestSpectrumSilenceImpulseAndStaleHistory(t *testing.T) {
	tap, ctl, _ := makeSpectrumFixture(t, func(i int64, c int) float32 { return 0 })
	defer tap.Close()
	if _, ok := tap.SpectrumAt(0); ok {
		t.Fatal("unavailable history fabricated")
	}
	spectrumReadFrames(t, tap, 48000)
	bands, ok := tap.SpectrumAt(time.Second)
	if !ok {
		t.Fatal("actual silence unavailable")
	}
	for _, v := range bands {
		if v != 0 {
			t.Fatal("fake silent animation", bands)
		}
	}
	if _, ok := tap.SpectrumAt(2 * time.Second); ok {
		t.Fatal("future data fabricated")
	}
	spectrumReadFrames(t, tap, 48000*4)
	if _, ok := tap.SpectrumAt(time.Second); ok {
		t.Fatal("overwritten PCM reported")
	}
	if _, ok := tap.SpectrumAt(5 * time.Second); !ok {
		t.Fatal("latest PCM missing")
	}
	ctl.SetEnabled(false)
	if _, ok := tap.SpectrumAt(5 * time.Second); ok {
		t.Fatal("disabled data visible")
	}
	ctl.SetEnabled(true)
	if _, ok := tap.SpectrumAt(5 * time.Second); ok {
		t.Fatal("prior enabled epoch visible")
	}
	spectrumReadFrames(t, tap, 48000)
	if _, ok := tap.SpectrumAt(6 * time.Second); !ok {
		t.Fatal("new epoch missing")
	}
	if e := tap.SetPosition(48000 * 2); e != nil {
		t.Fatal(e)
	}
	if _, ok := tap.SpectrumAt(6 * time.Second); ok {
		t.Fatal("pre-seek stale samples visible")
	}
	if _, ok := tap.SpectrumAt(2 * time.Second); ok {
		t.Fatal("seek position fabricated")
	}
	spectrumReadFrames(t, tap, 48000)
	if _, ok := tap.SpectrumAt(3 * time.Second); !ok {
		t.Fatal("post-seek data unavailable")
	}
	tap.Close()
	if _, ok := tap.SpectrumAt(3 * time.Second); ok {
		t.Fatal("closed tap visible")
	}

	impulse, _, _ := makeSpectrumFixture(t, func(i int64, c int) float32 {
		if i == 48000-2048 {
			return 1
		}
		return 0
	})
	defer impulse.Close()
	spectrumReadFrames(t, impulse, 48000)
	bands, ok = impulse.SpectrumAt(time.Second)
	if !ok {
		t.Fatal("impulse unavailable")
	}
	nonzero := 0
	for _, v := range bands {
		if v > 0 {
			nonzero++
		}
	}
	if nonzero < spectrumBands-2 {
		t.Fatal("impulse expected broadband response", bands)
	}
}
func TestSpectrumReadAndQueryConcurrency(t *testing.T) {
	tap, ctl, _ := makeSpectrumFixture(t, func(i int64, c int) float32 { return 0 })
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 200 {
				tap.SpectrumAt(time.Duration(j) * time.Millisecond * 20)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]float32, 8192)
		for i := 0; i < 80; i++ {
			tap.SetPosition(int64(i%10) * 48000)
			tap.Read(buf)
			ctl.SetEnabled(i%3 != 0)
		}
	}()
	wg.Wait()
	tap.Close()
}
func TestSpectrumActualMyGoHeardPosition(t *testing.T) {
	tap, _, _ := makeSpectrumFixture(t, func(i int64, c int) float32 { return 0 })
	p := audio.NewPlayer(tap)
	defer p.Close()
	p.Play()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pos := p.Position()
		bands, ok := tap.SpectrumAt(pos)
		if ok && pos >= 150*time.Millisecond {
			for _, v := range bands {
				if v != 0 {
					t.Fatal("silence fabricated")
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no matching heard-clock source data", p.Position())
}
func BenchmarkSpectrumQuery(b *testing.B) {
	for _, rate := range []int{48000, 192000, 384000} {
		b.Run(fmt.Sprintf("%dHz", rate), func(b *testing.B) {
			f := &spectrumFixture{rate: rate, ch: 2, length: int64(rate * 4), sample: func(i int64, c int) float32 { return .1 }}
			ctl := &spectrumControl{}
			ctl.SetEnabled(true)
			tap, err := newSpectrumTap(f, ctl)
			if err != nil {
				b.Fatal(err)
			}
			defer tap.Close()
			buf := make([]float32, rate*2)
			if n, e := tap.Read(buf); n != len(buf) || e != nil {
				b.Fatal(n, e)
			}
			if _, ok := tap.SpectrumAt(time.Second); !ok {
				b.Fatal("missing spectrum")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := tap.SpectrumAt(time.Second); !ok {
					b.Fatal("missing spectrum")
				}
			}
		})
	}
}
