package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"time"
)

func timingSTTS(entries ...[2]uint32) []byte {
	body := make([]byte, 8+8*len(entries))
	binary.BigEndian.PutUint32(body[4:], uint32(len(entries)))
	for i, e := range entries {
		binary.BigEndian.PutUint32(body[8+i*8:], e[0])
		binary.BigEndian.PutUint32(body[12+i*8:], e[1])
	}
	return fuzzMP4Box("stts", body)
}
func TestMP4TimingGuardOverflowBoundary(t *testing.T) {
	bad := fuzzMP4Header(18446744075, 48000)
	if err := CheckMP4HeaderBounds(bytes.NewReader(bad), int64(len(bad))); !errors.Is(err, errMP4UnsafeTiming) {
		t.Fatal("previously overflowing 204-byte header admitted", err)
	}
	if _, _, err := ProbeMP4Reader(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Fatal("overflowing metadata probe accepted")
	}
	const scale = uint64(48000)
	safe := fuzzMP4Header(maxMP4SafeTicks, uint32(scale))
	codec, duration, err := ProbeMP4Reader(bytes.NewReader(safe), int64(len(safe)))
	want := time.Duration(maxMP4SafeTicks/scale)*time.Second + time.Duration(maxMP4SafeTicks%scale*1_000_000_000/scale)
	if err != nil || codec != "alac" || duration != want {
		t.Fatal("boundary-valid header rejected/misreported", codec, duration, want, err)
	}
	bad = fuzzMP4Header(maxMP4SafeTicks+1, 48000)
	if err = CheckMP4HeaderBounds(bytes.NewReader(bad), int64(len(bad))); !errors.Is(err, errMP4UnsafeTiming) {
		t.Fatal("first unsafe tick accepted", err)
	}
}
func TestMP4TimingGuardSampleTable(t *testing.T) {
	first := uint64(math.MaxUint32)
	remainder := uint32(maxMP4SafeTicks - 2*first)
	safe := fuzzMP4Header(48000, 48000, timingSTTS([2]uint32{math.MaxUint32, 1}, [2]uint32{math.MaxUint32, 1}, [2]uint32{remainder, 1}))
	if err := CheckMP4HeaderBounds(bytes.NewReader(safe), int64(len(safe))); err != nil {
		t.Fatal("valid checked-sum boundary rejected", err)
	}
	for _, b := range [][]byte{
		fuzzMP4Header(48000, 48000, timingSTTS([2]uint32{math.MaxUint32, math.MaxUint32})),
		fuzzMP4Header(48000, 48000, timingSTTS([2]uint32{1000000, 8000}, [2]uint32{1000000, 8000})),
		fuzzMP4Header(48000, 48000, timingSTTS([2]uint32{math.MaxUint32, 1}, [2]uint32{math.MaxUint32, 1}, [2]uint32{remainder + 1, 1})),
		fuzzMP4Header(48000, 48000, fuzzMP4Box("stts", []byte{0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})),
	} {
		if err := CheckMP4HeaderBounds(bytes.NewReader(b), int64(len(b))); !errors.Is(err, errMP4UnsafeTiming) {
			t.Fatal("unsafe sample time accepted", err)
		}
	}
}
func timingExtendedBox(kind string, body ...[]byte) []byte {
	b := make([]byte, 16)
	binary.BigEndian.PutUint32(b, 1)
	copy(b[4:], kind)
	for _, p := range body {
		b = append(b, p...)
	}
	binary.BigEndian.PutUint64(b[8:], uint64(len(b)))
	return b
}
func timingZeroBox(kind string, body ...[]byte) []byte {
	b := make([]byte, 8)
	copy(b[4:], kind)
	for _, p := range body {
		b = append(b, p...)
	}
	return b
}
func timingMediaHeader(ticks uint64, handler string) ([]byte, []byte) {
	mdhd := make([]byte, 32)
	mdhd[0] = 1
	binary.BigEndian.PutUint32(mdhd[20:], 48000)
	binary.BigEndian.PutUint64(mdhd[24:], ticks)
	hdlr := make([]byte, 12)
	copy(hdlr[8:], handler)
	return fuzzMP4Box("mdhd", mdhd), fuzzMP4Box("hdlr", hdlr)
}
func TestMP4TimingGuardExtendedAndZeroBoxes(t *testing.T) {
	mdhd, hdlr := timingMediaHeader(48000, "soun")
	stts := timingSTTS([2]uint32{10, 4800})
	media := timingExtendedBox("mdia", mdhd, hdlr, timingZeroBox("minf", timingExtendedBox("stbl", stts)))
	body := timingExtendedBox("trak", media)
	// A non-audio track may legitimately have enormous duration timescale
	// ticks; upstream only uses the first sound track.
	vh, vhandler := timingMediaHeader(math.MaxUint64, "vide")
	body = append(fuzzMP4Box("trak", fuzzMP4Box("mdia", vh, vhandler)), body...)
	budget := maxMP4Boxes
	if err := guardMP4MovieTiming(bytes.NewReader(body), 0, int64(len(body)), &budget); err != nil {
		t.Fatal("valid nested ext/zero boxes rejected", err)
	}
	budget = 1
	if err := guardMP4MovieTiming(bytes.NewReader(body), 0, int64(len(body)), &budget); !errors.Is(err, errMP4UnsafeTiming) {
		t.Fatal("nested box budget bypassed", err)
	}
	bad := append([]byte(nil), media...)
	binary.BigEndian.PutUint64(bad[8:], math.MaxUint64)
	body = fuzzMP4Box("trak", bad)
	budget = maxMP4Boxes
	if err := guardMP4MovieTiming(bytes.NewReader(body), 0, int64(len(body)), &budget); !errors.Is(err, errMP4UnsafeTiming) {
		t.Fatal("extended child beyond parent accepted", err)
	}
}
