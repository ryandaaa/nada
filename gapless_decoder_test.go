package main

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
)

// Arbitrary non-musical integer PCM test vectors. Every original sample
// can be compared exactly after decoding. No music or external downloads.
func gaplessTestWAV(t *testing.T, dir, name string, rate, ch, frames, seed int) (string, []float32) {
	t.Helper()
	path := filepath.Join(dir, name+".wav")
	n := frames * ch * 2
	data := make([]byte, 44+n)
	copy(data[:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(36+n))
	copy(data[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], uint16(ch))
	binary.LittleEndian.PutUint32(data[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(data[28:32], uint32(rate*ch*2))
	binary.LittleEndian.PutUint16(data[32:34], uint16(ch*2))
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(n))
	want := make([]float32, frames*ch)
	for i := range want {
		// Different integer patterns for each track, including signed
		// values and nonzero samples at both sides of the join.
		v := int16((i*257+seed*1031+17)%65521 - 32760)
		binary.LittleEndian.PutUint16(data[44+i*2:46+i*2], uint16(v))
		want[i] = float32(v) / 32768
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path, want
}

func requirePCMIdentical(t *testing.T, got, want []float32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("sample length %d want %d", len(got), len(want))
	}
	for i, v := range want {
		if math.Float32bits(got[i]) != math.Float32bits(v) {
			t.Fatalf("PCM[%d]=%.7g, want %.7g", i, got[i], v)
		}
	}
}

func TestGaplessPCMContiguousWAV(t *testing.T) {
	for _, ch := range []int{1, 2} {
		dir := t.TempDir()
		first, a := gaplessTestWAV(t, dir, "first", 48000, ch, 1021, 4)
		second, b := gaplessTestWAV(t, dir, "second", 48000, ch, 2053, 17)
		d, err := openGaplessPair(first, second)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if d.Len() != 3074 || d.SampleRate() != 48000 || d.Channels() != ch || d.BoundaryFrames() != 1021 {
			t.Fatal("combined metadata", d.Len(), d.SampleRate(), d.Channels(), d.BoundaryFrames())
		}
		expected := append(slices.Clone(a), b...)
		// Explicitly demand a single buffer which crosses the first EOF.
		buf := make([]float32, (1021+13)*ch)
		n, e := d.Read(buf)
		if n != len(buf) || e != nil {
			t.Fatalf("first boundary read did not fill: %d %v", n, e)
		}
		requirePCMIdentical(t, buf, expected[:n])
		got := slices.Clone(buf)
		for i := 0; ; i++ {
			chunk := []int{17, 511, 27, 2048}[i%4]
			buf := make([]float32, chunk*ch)
			n, e := d.Read(buf)
			got = append(got, buf[:n]...)
			if e == io.EOF {
				break
			}
			if e != nil || n != len(buf) {
				t.Fatalf("unexpected short read %d %v", n, e)
			}
		}
		requirePCMIdentical(t, got, expected)
		if n, e := d.Read(make([]float32, ch*8)); n != 0 || e != io.EOF {
			t.Fatal("combined end", n, e)
		}
	}
}

func TestGaplessSeekMapping(t *testing.T) {
	dir := t.TempDir()
	first, a := gaplessTestWAV(t, dir, "first", 44100, 2, 947, 1)
	second, b := gaplessTestWAV(t, dir, "second", 44100, 2, 1501, 19)
	d, err := openGaplessPair(first, second)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	expected := append(slices.Clone(a), b...)
	for _, frame := range []int64{400, 947, 1400, 2448, 100, 0, 946, 947, 0} {
		if err := d.SetPosition(frame); err != nil {
			t.Fatal(frame, err)
		}
		buf := make([]float32, 120*2)
		n, err := d.Read(buf)
		want := min(120, int(2448-frame)) * 2
		if n != want {
			t.Fatalf("seek %d read %d want %d (%v)", frame, n, want, err)
		}
		if want < len(buf) || frame+120 == 2448 {
			if err != io.EOF {
				t.Fatal("seek to ending region", frame, err)
			}
		} else if err != nil {
			t.Fatal(frame, err)
		}
		requirePCMIdentical(t, buf[:n], expected[frame*2:frame*2+int64(n)])
	}
	if d.SetPosition(-1) == nil || d.SetPosition(d.Len()+1) == nil {
		t.Fatal("out-of-range seek accepted")
	}
	before := d.SegmentAt(d.Boundary() - time.Nanosecond)
	after := d.SegmentAt(d.Boundary())
	end := d.SegmentAt(time.Hour)
	if before.Index != 0 || after.Index != 1 || after.Position != 0 || end.Index != 1 || end.Position != end.Duration {
		t.Fatal("presentation boundary mapping", before, after, end)
	}
}

func TestGaplessPCMContiguousFLAC(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	first, a := gaplessTestWAV(t, dir, "one", 48000, 2, 7311, 8)
	second, b := gaplessTestWAV(t, dir, "two", 48000, 2, 12317, 23)
	paths := []string{filepath.Join(dir, "one.flac"), filepath.Join(dir, "two.flac")}
	for i, p := range []string{first, second} {
		out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", p, "-c:a", "flac", paths[i]).CombinedOutput()
		if err != nil {
			t.Skipf("lossless fixture encoder unavailable: %v (%s)", err, out)
		}
	}
	for _, pair := range [][2]string{{paths[0], paths[1]}, {first, paths[1]}} {
		d, err := openGaplessPair(pair[0], pair[1])
		if err != nil {
			t.Fatal(err)
		}
		expected := append(slices.Clone(a), b...)
		// FLAC frame block sizes differ from the requested buffer.
		buf := make([]float32, (7311+29)*2)
		n, err := d.Read(buf)
		if err != nil || n != len(buf) {
			t.Fatal("FLAC/WAV boundary read", n, err)
		}
		requirePCMIdentical(t, buf, expected[:n])
		if err := d.SetPosition(7311 - 7); err != nil {
			t.Fatal(err)
		}
		buf = make([]float32, 64*2)
		n, err = d.Read(buf)
		if n != len(buf) || err != nil {
			t.Fatal("FLAC seek across join", n, err)
		}
		requirePCMIdentical(t, buf, expected[(7311-7)*2:(7311-7)*2+n])
		if err := d.SetPosition(0); err != nil {
			t.Fatal(err)
		}
		var got []float32
		for {
			buf := make([]float32, 777*2)
			n, e := d.Read(buf)
			got = append(got, buf[:n]...)
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil || n == 0 {
				t.Fatal(n, e)
			}
		}
		requirePCMIdentical(t, got, expected)
		d.Close()
	}
}

// Controlled fake decoder for malformed-length/error/ownership tests.
type gaplessFake struct {
	rate, ch int
	length   int64
	samples  []float32
	cursor   int
	closed   int
	stall    bool
	partial  bool
}

func (f *gaplessFake) SampleRate() int { return f.rate }
func (f *gaplessFake) Channels() int   { return f.ch }
func (f *gaplessFake) Len() int64      { return f.length }
func (f *gaplessFake) Read(b []float32) (int, error) {
	if f.stall {
		return 0, nil
	}
	n := copy(b, f.samples[f.cursor:])
	if f.partial && n > 0 {
		n--
	}
	f.cursor += n
	if f.cursor == len(f.samples) {
		return n, io.EOF
	}
	return n, nil
}
func (f *gaplessFake) SetPosition(v int64) error {
	if v < 0 || v*int64(f.ch) > int64(len(f.samples)) {
		return errors.New("seek")
	}
	f.cursor = int(v) * f.ch
	return nil
}
func (f *gaplessFake) Close() error { f.closed++; return nil }

func TestGaplessMalformedSourcesAndOwnership(t *testing.T) {
	valid := func() *gaplessFake {
		return &gaplessFake{rate: 48000, ch: 2, length: 2, samples: []float32{.1, -.1, .2, -.2}}
	}
	for _, tc := range []struct {
		name   string
		modify func(*gaplessFake)
		want   error
	}{
		{"early EOF", func(f *gaplessFake) { f.samples = f.samples[:2] }, io.ErrUnexpectedEOF},
		{"excess frames", func(f *gaplessFake) { f.samples = append(f.samples, .3, -.3) }, errGaplessLength},
		{"stalled decoder", func(f *gaplessFake) { f.stall = true }, io.ErrNoProgress},
		{"partial stereo frame", func(f *gaplessFake) { f.partial = true }, errGaplessFrame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := valid(), valid()
			tc.modify(first)
			d, err := newGaplessDecoder(gaplessInput{first, "wav", first}, gaplessInput{second, "flac", second})
			if err != nil {
				t.Fatal(err)
			}
			got := make([]float32, 12)
			n, err := d.Read(got)
			if !errors.Is(err, tc.want) || n > 4 {
				t.Fatal("unsafe decoder continued to second source", n, err)
			}
			if n2, err2 := d.Read(got); n2 != 0 || !errors.Is(err2, tc.want) {
				t.Fatal("terminal error not stable", n2, err2)
			}
			d.Close()
			d.Close()
			if first.closed != 1 || second.closed != 1 {
				t.Fatal("source closed more than once", first.closed, second.closed)
			}
			if n, err := d.Read(got); n != 0 || !errors.Is(err, io.ErrClosedPipe) {
				t.Fatal("closed pair still decodes", n, err)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		modify func(*gaplessFake)
		format string
	}{
		{"codec", func(*gaplessFake) {}, "mp3"},
		{"rate", func(f *gaplessFake) { f.rate = 44100 }, "flac"},
		{"channel layout", func(f *gaplessFake) { f.ch = 1 }, "flac"},
		{"unknown length", func(f *gaplessFake) { f.length = -1 }, "flac"},
		{"zero length", func(f *gaplessFake) { f.length = 0 }, "flac"},
		{"oversize", func(f *gaplessFake) { f.length = math.MaxInt64 }, "flac"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := valid(), valid()
			tc.modify(second)
			d, err := newGaplessDecoder(gaplessInput{first, "wav", first}, gaplessInput{second, tc.format, second})
			if d != nil || !errors.Is(err, errGaplessIncompatible) {
				t.Fatal("incompatible pair accepted", d, err)
			}
			if first.closed != 0 || second.closed != 0 {
				t.Fatal("constructor stole failed inputs")
			}
			first.Close()
			second.Close()
		})
	}
}

func TestGaplessActualMyGoTimeline(t *testing.T) {
	// Silence only: use actual PCM vectors of zeros for null-clock playback.
	dir := t.TempDir()
	first, _ := gaplessTestWAV(t, dir, "one", 8000, 1, 1801, 1)
	second, _ := gaplessTestWAV(t, dir, "two", 8000, 1, 2003, 2)
	for _, path := range []string{first, second} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		clear(data[44:])
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := openGaplessPair(first, second)
	if err != nil {
		t.Fatal(err)
	}
	p := audio.NewPlayer(d)
	defer p.Close()
	if p.Duration() != d.frameTime(d.Len()) {
		t.Fatal("MyGo combined duration", p.Duration())
	}
	p.Seek(d.Boundary())
	if segment := d.SegmentAt(p.Position()); segment.Index != 1 || segment.Position > time.Millisecond {
		t.Fatal("combined position not mapped", segment, p.Position())
	}
	p.Seek(0)
	ended := make(chan struct{}, 2)
	off := p.OnEnd(func() {
		select {
		case ended <- struct{}{}:
		default:
		}
	})
	defer off()
	p.Play()
	witnessedSecond := false
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ticker.C:
			if d.SegmentAt(p.Position()).Index == 1 && p.Playing() {
				witnessedSecond = true
			}
		case <-ended:
			if !witnessedSecond || p.Playing() {
				t.Fatal("natural EOF fired before second segment clock")
			}
			return
		case <-timer.C:
			t.Fatal("combined playback did not reach final end")
		}
	}
}

func TestGaplessRejectRealLossyFile(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	wav, _ := gaplessTestWAV(t, dir, "source", 44100, 2, 4410, 1)
	data, err := os.ReadFile(wav)
	if err != nil {
		t.Fatal(err)
	}
	clear(data[44:])
	if err := os.WriteFile(wav, data, 0600); err != nil {
		t.Fatal(err)
	}
	mp3 := filepath.Join(dir, "lossy.mp3")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", wav, mp3).CombinedOutput(); err != nil {
		t.Skipf("lossy fixture encoder unavailable: %v (%s)", err, out)
	}
	pair, err := openGaplessPair(wav, mp3)
	if pair != nil {
		pair.Close()
		t.Fatal("lossy decoder unexpectedly admitted")
	}
	if !errors.Is(err, errGaplessIncompatible) {
		t.Fatal("lossy source did not produce incompatibility", err)
	}
}

func TestGaplessRunMixedFourTracks(t *testing.T) {
	dir := t.TempDir()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	lengths := []int{1021, 7311, 333, 12317}
	paths := []string{}
	expected := []float32{}
	start := int64(0)
	starts := []int64{}
	for i, n := range lengths {
		name := []string{"a", "b", "c", "d"}[i]
		path, samples := gaplessTestWAV(t, dir, name, 44100, 2, n, 9+i)
		if i%2 == 1 {
			dest := filepath.Join(dir, name+".flac")
			if out, e := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", path, "-c:a", "flac", dest).CombinedOutput(); e != nil {
				t.Skipf("FLAC fixture: %v %s", e, out)
			}
			path = dest
		}
		paths = append(paths, path)
		expected = append(expected, samples...)
		starts = append(starts, start)
		start += int64(n)
	}
	d, err := openGaplessRun(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.SegmentCount() != 4 || d.Len() != start {
		t.Fatal("metadata", d.SegmentCount(), d.Len())
	}
	buf := make([]float32, len(expected))
	if n, e := d.Read(buf); n != len(buf) || e != io.EOF || d.Failed() {
		t.Fatal("all three joins", n, e, d.Failed())
	}
	requirePCMIdentical(t, buf, expected)
	for _, i := range []int{3, 1, 2, 0, 3, 0} {
		s, e, ok := d.SegmentBounds(i)
		if !ok || s != starts[i] || e-s != int64(lengths[i]) {
			t.Fatal("bounds", i, s, e, ok)
		}
		segment := d.SegmentAt(d.SegmentStart(i))
		if segment.Index != i || segment.Position != 0 || segment.Duration != d.SegmentDuration(i) {
			t.Fatal("time map", i, segment)
		}
		if i > 0 && d.SegmentAt(d.SegmentStart(i)-time.Nanosecond).Index != i-1 {
			t.Fatal("pre-boundary", i)
		}
		at := max(int64(0), s-3)
		if err := d.SetPosition(at); err != nil {
			t.Fatal(err)
		}
		buf := make([]float32, min(211, int(d.Len()-at))*2)
		n, readErr := d.Read(buf)
		if n != len(buf) || (readErr != nil && readErr != io.EOF) {
			t.Fatal("seek read", i, n, readErr)
		}
		requirePCMIdentical(t, buf, expected[at*2:at*2+int64(n)])
	}
	for i := 0; i < 3; i++ {
		if d.SegmentStart(i)+d.SegmentDuration(i) != d.SegmentStart(i+1) {
			t.Fatal("rounding discontinuity", i)
		}
	}
}

func TestGaplessRunMalformedMiddle(t *testing.T) {
	valid := func() *gaplessFake {
		return &gaplessFake{rate: 48000, ch: 2, length: 2, samples: []float32{.1, -.1, .2, -.2}}
	}
	fakes := []*gaplessFake{valid(), valid(), valid(), valid()}
	fakes[2].samples = fakes[2].samples[:2]
	inputs := []gaplessInput{}
	for _, f := range fakes {
		inputs = append(inputs, gaplessInput{f, "wav", f})
	}
	d, err := newGaplessRun(inputs)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 16)
	n, err := d.Read(buf)
	if n != 10 || !errors.Is(err, io.ErrUnexpectedEOF) || !d.Failed() || fakes[3].cursor != 0 {
		t.Fatal("malformed middle leaked to later source", n, err, d.Failed(), fakes[3].cursor)
	}
	if err := d.SetPosition(6); err != nil || d.Failed() {
		t.Fatal("valid explicit seek should recover", err, d.Failed())
	}
	if n, e := d.Read(buf); n != 4 || e != io.EOF || d.Failed() {
		t.Fatal("recovered final source", n, e, d.Failed())
	}
	d.Close()
	d.Close()
	for _, f := range fakes {
		if f.closed != 1 {
			t.Fatal("not closed exactly once", f.closed)
		}
	}
}

func TestGaplessRunBoundsAndDuplicateOwnership(t *testing.T) {
	inputs := make([]gaplessInput, maxGaplessTracks+1)
	for i := range inputs {
		f := &gaplessFake{rate: 48000, ch: 1, length: 1, samples: []float32{.1}}
		inputs[i] = gaplessInput{f, "wav", f}
	}
	if d, e := newGaplessRun(inputs); d != nil || e == nil {
		t.Fatal("unbounded run", d, e)
	}
	if d, e := newGaplessRun(inputs[:1]); d != nil || e == nil {
		t.Fatal("single input run", d, e)
	}
	if d, e := newGaplessRun([]gaplessInput{inputs[0], inputs[0]}); d != nil || e == nil {
		t.Fatal("duplicate decoder ownership", d, e)
	}
	d, e := newGaplessRun(inputs[:maxGaplessTracks])
	if e != nil {
		t.Fatal(e)
	}
	buf := make([]float32, maxGaplessTracks)
	if n, e := d.Read(buf); n != len(buf) || e != io.EOF || d.Failed() {
		t.Fatal(n, e)
	}
	d.Close()
	for i, input := range inputs {
		expected := 1
		if i == maxGaplessTracks {
			expected = 0
		}
		if input.decoder.(*gaplessFake).closed != expected {
			t.Fatal(i, "wrong closure ownership")
		}
	}
}
