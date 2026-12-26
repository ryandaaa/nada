package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

// Arbitrary signed non-musical PCM test values, exact decoding and seek.
func makeAIFFFixture(bits, ch, rate int, little bool) ([]byte, []float32) {
	values := []int32{-1 << (bits - 1), -1, 0, 1, (1 << (bits - 1)) - 1, 7}
	if bits == 32 {
		values = []int32{math.MinInt32, -1, 0, 1, math.MaxInt32, 7}
	}
	values = values[:len(values)/ch*ch]
	comm := make([]byte, 18)
	kind := "AIFF"
	if little {
		kind = "AIFC"
		comm = append(comm, []byte("sowt")...)
		comm = append(comm, 0, 0)
	}
	binary.BigEndian.PutUint16(comm[:2], uint16(ch))
	binary.BigEndian.PutUint32(comm[2:6], uint32(len(values)/ch))
	binary.BigEndian.PutUint16(comm[6:8], uint16(bits))
	exp := int(math.Floor(math.Log2(float64(rate))))
	binary.BigEndian.PutUint16(comm[8:10], uint16(exp+16383))
	binary.BigEndian.PutUint64(comm[10:18], uint64(rate)<<uint(63-exp))
	ssnd := make([]byte, 8)
	for _, v := range values {
		for j := 0; j < bits/8; j++ {
			shift := 8 * j
			if !little {
				shift = bits - 8 - shift
			}
			ssnd = append(ssnd, byte(uint32(v)>>uint(shift)))
		}
	}
	var body bytes.Buffer
	body.WriteString(kind)
	chunk := func(tag string, data []byte) {
		body.WriteString(tag)
		var lenbuf [4]byte
		binary.BigEndian.PutUint32(lenbuf[:], uint32(len(data)))
		body.Write(lenbuf[:])
		body.Write(data)
		if len(data)%2 != 0 {
			body.WriteByte(0)
		}
	}
	chunk("JUNK", []byte{1, 2, 3}) // unknown odd-size chunk skipped safely
	chunk("COMM", comm)
	chunk("SSND", ssnd)
	var out bytes.Buffer
	out.WriteString("FORM")
	var lenbuf [4]byte
	binary.BigEndian.PutUint32(lenbuf[:], uint32(body.Len()))
	out.Write(lenbuf[:])
	out.Write(body.Bytes())
	want := make([]float32, len(values))
	for i, v := range values {
		want[i] = float32(float64(v) / float64(uint64(1)<<uint(bits-1)))
	}
	return out.Bytes(), want
}
func TestAdditionalAIFFPCMExact(t *testing.T) {
	for _, bits := range []int{8, 16, 24, 32} {
		for _, ch := range []int{1, 2} {
			for _, little := range []bool{false, true} {
				data, want := makeAIFFFixture(bits, ch, 44100, little)
				d, format, err := audio.NewDecoder(bytes.NewReader(data))
				if err != nil || format != "aiff" || d.SampleRate() != 44100 || d.Channels() != ch || d.Len() != int64(len(want)/ch) {
					t.Fatal(bits, ch, little, format, err)
				}
				dst := make([]float32, len(want)+ch)
				n, e := d.Read(dst)
				if n != len(want) || !errors.Is(e, io.EOF) {
					t.Fatal(bits, ch, little, n, e)
				}
				for i, v := range want {
					if math.Float32bits(dst[i]) != math.Float32bits(v) {
						t.Fatal(bits, ch, little, i, dst[i], v)
					}
				}
				if errs := d.SetPosition(1); errs != nil {
					t.Fatal(errs)
				}
				if n, e := d.Read(dst[:ch]); n != ch || e != nil {
					t.Fatal(n, e)
				}
				for i := range ch {
					if dst[i] != want[ch+i] {
						t.Fatal("seek sample", bits, ch, little, i, dst[i], want[ch+i])
					}
				}
			}
		}
	}
}

func TestAdditionalAIFFRejectMalformed(t *testing.T) {
	data, _ := makeAIFFFixture(16, 2, 44100, false)
	for _, mutate := range []func([]byte) []byte{
		func(b []byte) []byte { return b[:len(b)-1] },
		func(b []byte) []byte { binary.BigEndian.PutUint32(b[4:8], 0xffffffff); return b },
		func(b []byte) []byte {
			i := bytes.Index(b, []byte("COMM"))
			binary.BigEndian.PutUint32(b[i+10:i+14], 0xffffffff)
			return b
		},
		func(b []byte) []byte {
			i := bytes.Index(b, []byte("COMM"))
			binary.BigEndian.PutUint16(b[i+16:i+18], 0x7fff)
			return b
		},
		func(b []byte) []byte {
			i := bytes.Index(b, []byte("SSND"))
			binary.BigEndian.PutUint32(b[i+8:i+12], 0xffffffff)
			return b
		},
		func(b []byte) []byte {
			i := bytes.Index(b, []byte("SSND"))
			binary.BigEndian.PutUint32(b[i+12:i+16], 1)
			return b
		},
	} {
		b := mutate(bytes.Clone(data))
		d, _, err := audio.NewDecoder(bytes.NewReader(b))
		if d != nil || err == nil {
			t.Fatal("malformed AIFF admitted")
		}
	}
	data, _ = makeAIFFFixture(16, 2, 44100, true)
	copy(data[bytes.Index(data, []byte("sowt")):], []byte("ima4"))
	if d, _, e := audio.NewDecoder(bytes.NewReader(data)); d != nil || e == nil {
		t.Fatal("compressed AIFF-C admitted")
	}
}
func makeSilentCodec(t *testing.T, format, codec string, extra ...string) string {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	path := filepath.Join(t.TempDir(), "silence."+format)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "0.25", "-c:a", codec}
	args = append(args, extra...)
	args = append(args, path)
	if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Skipf("fixture encoder unavailable: %v (%s)", err, out)
	}
	return path
}
func verifySilentDecoder(t *testing.T, path, format string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, fmtName, err := audio.NewDecoder(f)
	if err != nil || fmtName != format || d == nil || d.Channels() != 2 || d.SampleRate() != 44100 || d.Len() < 10000 {
		t.Fatal(fmtName, err, d)
	}
	if err := d.SetPosition(1234); err != nil {
		t.Fatal(err)
	}
	b := make([]float32, 512)
	n, err := d.Read(b)
	if err != nil || n != len(b) {
		t.Fatal("real fixture read", n, err)
	}
	for _, v := range b {
		if v != 0 {
			t.Fatal("non-silent sample", v)
		}
	}
	if err := d.SetPosition(0); err != nil {
		t.Fatal(err)
	}
	var total int
	for {
		n, err := d.Read(b)
		total += n
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 {
			t.Fatal(total, err)
		}
		for _, v := range b[:n] {
			if v != 0 {
				t.Fatal("non-silent sample", v)
			}
		}
	}
	if int64(total) != d.Len()*int64(d.Channels()) {
		t.Fatal("wrong PCM length", total, d.Len())
	}
}
func TestAdditionalAIFFRealSilentFile(t *testing.T) {
	path := makeSilentCodec(t, "aiff", "pcm_s24be")
	if duration, err := probeAIFFCodec(path); err != nil || duration != 250*time.Millisecond {
		t.Fatal("AIFF probe", duration, err)
	}
	verifySilentDecoder(t, path, "aiff")
}
func TestAdditionalALACRealSilentFile(t *testing.T) {
	path := makeSilentCodec(t, "m4a", "alac")
	codec, dur, err := probeMP4Codec(path)
	if codec != "alac" || err != nil || dur < 200*time.Millisecond {
		t.Fatal(codec, dur, err)
	}
	verifySilentDecoder(t, path, "mp4")
}
func TestAdditionalFLACMP4RealSilentFile(t *testing.T) {
	path := makeSilentCodec(t, "mp4", "flac", "-strict", "experimental")
	codec, dur, err := probeMP4Codec(path)
	if codec != "fLaC" || err != nil || dur < 200*time.Millisecond {
		t.Fatal(codec, dur, err)
	}
	verifySilentDecoder(t, path, "mp4")
}
func TestAdditionalAACNotAdvertised(t *testing.T) {
	path := makeSilentCodec(t, "m4a", "aac")
	codec, _, err := probeMP4Codec(path)
	if codec != "mp4a" || err == nil {
		t.Fatal("AAC advertised without licensed dependency", codec, err)
	}
}
func TestAdditionalMP4BoundedHeader(t *testing.T) {
	for _, header := range [][]byte{
		{0, 0, 0, 4, 'm', 'o', 'o', 'v'},
		{0, 0, 0, 1, 'm', 'o', 'o', 'v', 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		{0, 0, 0, 8, 'm', 'o', 'o', 'f'},
		{0, 0, 0, 8, 'm', 'd', 'a', 't'},
	} {
		if checkMP4HeaderBounds(bytes.NewReader(header), int64(len(header))) == nil {
			t.Fatal("bad header admitted")
		}
	}
}
