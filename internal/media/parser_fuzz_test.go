package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"
)

// Local parsers only. Inputs are synthetic headers/text or Go-generated
// mutations; no audio output, remote files, external URLs, or user media.
// The harness adds its own 64 KiB cap regardless of production limits.
const parserFuzzMaxBytes = 64 << 10

func FuzzNadaAIFFHeader(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("FORM\x00\x00\x00\x04AIFF"))
	f.Add([]byte("FORM\xff\xff\xff\xffAIFC"))
	for _, bits := range []int{8, 16, 24, 32} {
		for _, little := range []bool{false, true} {
			b, _ := makeAIFFFixture(bits, 2, 44100, little)
			f.Add(b)
			f.Add(b[:len(b)-1])
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		d, err := OpenAIFF(bytes.NewReader(data))
		if err != nil {
			return
		}
		if d == nil || d.Channels() < 1 || d.Channels() > 2 || d.SampleRate() < 1 || d.SampleRate() > 384000 || d.Len() <= 0 || d.Len() > int64(len(data)) {
			t.Fatal("invalid successful AIFF descriptor")
		}
		if err = d.SetPosition(-1); err == nil {
			t.Fatal("negative frame seek accepted")
		}
		if err = d.SetPosition(d.Len() + 1); err == nil {
			t.Fatal("seek beyond end accepted")
		}
		if err = d.SetPosition(d.Len() / 2); err != nil {
			t.Fatalf("valid frame seek failed: %v", err)
		}
		buf := make([]float32, 32*d.Channels())
		n, e := d.Read(buf)
		if n < 0 || n > len(buf) || n%d.Channels() != 0 || int64(n/d.Channels()) > d.Len()-d.Len()/2 || n == 0 && e == nil {
			t.Fatal("invalid bounded sample count")
		}
		for _, x := range buf[:n] {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || x < -1 || x > 1 {
				t.Fatal("invalid PCM sample")
			}
		}
		if err = d.SetPosition(d.Len()); err != nil {
			t.Fatal("seek EOF failed", err)
		}
		if n, e = d.Read(buf); n != 0 || e != io.EOF {
			t.Fatal("EOF read produced data", n, e)
		}
	})
}

// Minimal in-memory ISO BMFF metadata fixture. There are no packet/media
// data or samples. The lossless config permits exercising the deep movie
// header parser without invoking the actual player or a network service.
func fuzzMP4Box(kind string, body ...[]byte) []byte {
	b := make([]byte, 8)
	copy(b[4:], kind)
	for _, x := range body {
		b = append(b, x...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}
func fuzzMP4Header(ticks uint64, timescale uint32, sampleBoxes ...[]byte) []byte {
	mdhd := make([]byte, 32)
	mdhd[0] = 1
	binary.BigEndian.PutUint32(mdhd[20:], timescale)
	binary.BigEndian.PutUint64(mdhd[24:], ticks)
	hdlr := make([]byte, 12)
	copy(hdlr[8:], "soun")
	cookie := make([]byte, 24)
	binary.BigEndian.PutUint32(cookie, 64)
	cookie[5], cookie[6], cookie[7], cookie[8], cookie[9] = 16, 40, 10, 14, 2
	binary.BigEndian.PutUint32(cookie[20:], 48000)
	entry := fuzzMP4Box("alac", make([]byte, 28), fuzzMP4Box("alac", make([]byte, 4), cookie))
	stsd := fuzzMP4Box("stsd", make([]byte, 8), entry)
	stbl := fuzzMP4Box("stbl", append([][]byte{stsd}, sampleBoxes...)...)
	mdia := fuzzMP4Box("mdia", fuzzMP4Box("mdhd", mdhd), fuzzMP4Box("hdlr", hdlr), fuzzMP4Box("minf", stbl))
	return append(fuzzMP4Box("ftyp", []byte("M4A \x00\x00\x00\x00")), fuzzMP4Box("moov", fuzzMP4Box("trak", mdia))...)
}
func FuzzNadaMP4Header(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0, 8, 'f', 't', 'y', 'p'})
	f.Add([]byte{0, 0, 0, 1, 'f', 't', 'y', 'p', 255, 255, 255, 255, 255, 255, 255, 255})
	b := fuzzMP4Header(48000, 48000)
	f.Add(b)
	f.Add(b[:len(b)-1])
	f.Add(fuzzMP4Header(0, 48000))
	f.Add(fuzzMP4Header(48000, 0))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		bounds := CheckMP4HeaderBounds(bytes.NewReader(data), int64(len(data)))
		codec, duration, err := ProbeMP4Reader(bytes.NewReader(data), int64(len(data)))
		if bounds != nil && err == nil {
			t.Fatal("probe bypassed header bounds")
		}
		if err == nil && (duration <= 0 || codec != "alac" && codec != "fLaC") {
			t.Fatal("invalid successful MP4 metadata")
		}
	})
}

func TestMediaParserFuzzSeedsAreMeaningful(t *testing.T) {
	data, _ := makeAIFFFixture(16, 2, 44100, false)
	d, err := OpenAIFF(bytes.NewReader(data))
	if err != nil || d.Len() != 3 || d.SampleRate() != 44100 {
		t.Fatal("valid AIFF seed not admitted", err)
	}
	h := fuzzMP4Header(48000, 48000)
	codec, duration, e := ProbeMP4Reader(bytes.NewReader(h), int64(len(h)))
	if e != nil || codec != "alac" || duration != time.Second {
		t.Fatal("valid metadata-only MP4 seed not admitted", codec, duration, e)
	}
}
