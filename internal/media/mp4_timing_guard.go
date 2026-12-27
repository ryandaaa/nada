package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"time"
)

// MyGo v0.11.1 currently converts MP4 ticks to time.Duration with the
// multiplication first. Reject unsafe timing values before either its
// metadata probe or decoder can overflow, even when division would've
// made the final duration representable. This conservative limit permits
// >53h at 48 kHz and all ordinary music/mixes.
const maxMP4SafeTicks uint64 = uint64(math.MaxInt64 / int64(time.Second))

var errMP4UnsafeTiming = errors.New("MP4: invalid or excessive audio timing metadata")

type boundedMP4Box struct {
	kind      string
	body, end int64
}

// Walk only explicitly entered containers. All lengths, including extended
// and parent-to-end boxes, are checked against the immediate parent before
// advancing. The caller shares the original box budget across all levels.
func walkBoundedMP4(r io.ReaderAt, start, end int64, budget *int, visit func(boundedMP4Box) error) error {
	if start < 0 || end < start {
		return errMP4UnsafeTiming
	}
	var h [16]byte
	for off := start; off < end; {
		if *budget <= 0 || end-off < 8 {
			return errMP4UnsafeTiming
		}
		*budget--
		if n, e := r.ReadAt(h[:8], off); e != nil || n != 8 {
			return errMP4UnsafeTiming
		}
		n, head := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		switch n {
		case 0:
			n = end - off
		case 1:
			if end-off < 16 {
				return errMP4UnsafeTiming
			}
			if got, e := r.ReadAt(h[8:], off+8); e != nil || got != 8 {
				return errMP4UnsafeTiming
			}
			u := binary.BigEndian.Uint64(h[8:])
			if u > uint64(end-off) {
				return errMP4UnsafeTiming
			}
			n, head = int64(u), 16
		}
		if n < head || n > end-off {
			return errMP4UnsafeTiming
		}
		b := boundedMP4Box{kind: string(h[4:8]), body: off + head, end: off + n}
		if err := visit(b); err != nil {
			return err
		}
		off += n
	}
	return nil
}

func readMP4TimingBytes(r io.ReaderAt, b boundedMP4Box, dst []byte, offset int64) error {
	if offset < 0 || offset > b.end-b.body || int64(len(dst)) > b.end-b.body-offset {
		return errMP4UnsafeTiming
	}
	n, err := r.ReadAt(dst, b.body+offset)
	if err != nil || n != len(dst) {
		return errMP4UnsafeTiming
	}
	return nil
}

// The upstream parser uses track-level mdhd, so guard its duration before
// conversion. Reject a truncated v1 instead of falling through to v0.
func guardMP4MediaHeader(r io.ReaderAt, b boundedMP4Box) error {
	var v [1]byte
	if err := readMP4TimingBytes(r, b, v[:], 0); err != nil {
		return err
	}
	switch v[0] {
	case 0:
		var h [20]byte
		if err := readMP4TimingBytes(r, b, h[:], 0); err != nil {
			return err
		}
		if binary.BigEndian.Uint32(h[12:]) == 0 {
			return errMP4UnsafeTiming
		}
	case 1:
		var h [32]byte
		if err := readMP4TimingBytes(r, b, h[:], 0); err != nil {
			return err
		}
		if binary.BigEndian.Uint32(h[20:]) == 0 || binary.BigEndian.Uint64(h[24:]) > maxMP4SafeTicks {
			return errMP4UnsafeTiming
		}
	default:
		return errMP4UnsafeTiming
	}
	return nil
}

// Guard the cumulative stts time as well. Read fixed-size chunks, rather
// than allocating by the untrusted entry_count or looping per audio sample.
// A count*delta product is checked prior to multiplication and addition.
func guardMP4TimeToSample(r io.ReaderAt, b boundedMP4Box) error {
	var header [8]byte
	if err := readMP4TimingBytes(r, b, header[:], 0); err != nil {
		return err
	}
	if header[0] != 0 {
		return errMP4UnsafeTiming
	}
	count := uint64(binary.BigEndian.Uint32(header[4:]))
	if count > uint64((b.end-b.body-8)/8) {
		return errMP4UnsafeTiming
	}
	var scratch [4096]byte
	var total uint64
	for off := uint64(0); off < count; {
		n := min(count-off, uint64(len(scratch)/8))
		data := scratch[:int(n*8)]
		if err := readMP4TimingBytes(r, b, data, int64(8+off*8)); err != nil {
			return err
		}
		for i := 0; i < len(data); i += 8 {
			samples := uint64(binary.BigEndian.Uint32(data[i:]))
			delta := uint64(binary.BigEndian.Uint32(data[i+4:]))
			if delta != 0 && samples > (maxMP4SafeTicks-total)/delta {
				return errMP4UnsafeTiming
			}
			total += samples * delta
		}
		off += n
	}
	return nil
}

func guardMP4SampleTable(r io.ReaderAt, b boundedMP4Box, budget *int) error {
	seen := false
	return walkBoundedMP4(r, b.body, b.end, budget, func(child boundedMP4Box) error {
		if child.kind != "stts" {
			return nil
		}
		if seen {
			return errMP4UnsafeTiming
		}
		seen = true
		return guardMP4TimeToSample(r, child)
	})
}
func guardMP4MediaInfo(r io.ReaderAt, b boundedMP4Box, budget *int) error {
	seen := false
	return walkBoundedMP4(r, b.body, b.end, budget, func(child boundedMP4Box) error {
		if child.kind != "stbl" {
			return nil
		}
		if seen {
			return errMP4UnsafeTiming
		}
		seen = true
		return guardMP4SampleTable(r, child, budget)
	})
}

func guardMP4MediaTiming(r io.ReaderAt, b boundedMP4Box, budget *int) error {
	var mdhd, minf boundedMP4Box
	var haveHeader, haveInfo, haveHandler, sound bool
	// Discover the handler before touching timing data, since box order
	// is not prescribed. Only sound tracks are admitted to timing checks.
	if err := walkBoundedMP4(r, b.body, b.end, budget, func(child boundedMP4Box) error {
		switch child.kind {
		case "hdlr":
			if haveHandler {
				return errMP4UnsafeTiming
			}
			haveHandler = true
			var data [12]byte
			if err := readMP4TimingBytes(r, child, data[:], 0); err != nil {
				return err
			}
			sound = string(data[8:]) == "soun"
		case "mdhd":
			if haveHeader {
				return errMP4UnsafeTiming
			}
			haveHeader = true
			mdhd = child
		case "minf":
			if haveInfo {
				return errMP4UnsafeTiming
			}
			haveInfo = true
			minf = child
		}
		return nil
	}); err != nil {
		return err
	}
	if !sound {
		return nil
	}
	if !haveHeader {
		return errMP4UnsafeTiming
	}
	if err := guardMP4MediaHeader(r, mdhd); err != nil {
		return err
	}
	if haveInfo {
		return guardMP4MediaInfo(r, minf, budget)
	}
	return nil
}

func guardMP4MovieTiming(r io.ReaderAt, start, end int64, budget *int) error {
	// Call only inside an already bounded moov. Reject fragmented movie
	// descriptors early, consistent with Nada's progressive-file policy.
	return walkBoundedMP4(r, start, end, budget, func(b boundedMP4Box) error {
		if b.kind == "mvex" {
			return errMP4UnsafeTiming
		}
		if b.kind != "trak" {
			return nil
		}
		seen := false
		return walkBoundedMP4(r, b.body, b.end, budget, func(child boundedMP4Box) error {
			if child.kind != "mdia" {
				return nil
			}
			if seen {
				return errMP4UnsafeTiming
			}
			seen = true
			return guardMP4MediaTiming(r, child, budget)
		})
	})
}
