package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/flac" // registers FLAC and FLAC-in-MP4
	"github.com/egoist/mygo/audio/mp4"
)

// AIFF support is deliberately limited to integer PCM (AIFF and AIFC
// NONE/twos/sowt). No pretending that AIFF-C compression is playable.
func init() {
	audio.RegisterFormat("aiff", "FORM????AIFF", OpenAIFF)
	audio.RegisterFormat("aiff", "FORM????AIFC", OpenAIFF)
}

var errAIFF = errors.New("AIFF: invalid or unsupported PCM file")

const maxAIFFChunks = 65536
const maxAIFFReadFrames = 4096

type aiffDecoder struct {
	r                  io.ReadSeeker
	rate, ch, bits     int
	little             bool
	start, length, pos int64
	buf                []byte
}

func aiffSampleRate(b []byte) (int, bool) {
	// IEEE extended 80-bit (big endian). Normal, positive, integral
	// rates only; reject negative, NaN, denormal and non-integral rates.
	exp := binary.BigEndian.Uint16(b[:2])
	mantissa := binary.BigEndian.Uint64(b[2:])
	if exp == 0 || exp >= 0x7fff || mantissa>>63 == 0 {
		return 0, false
	}
	rate := math.Ldexp(float64(mantissa), int(exp)-16383-63)
	if rate < 1 || rate > 384000 || math.Trunc(rate) != rate || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, false
	}
	return int(rate), true
}

func OpenAIFF(r io.ReadSeeker) (audio.Decoder, error) {
	base, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil || size-base < 12 {
		return nil, errAIFF
	}
	if _, err = r.Seek(base, io.SeekStart); err != nil {
		return nil, err
	}
	var header [12]byte
	if _, err = io.ReadFull(r, header[:]); err != nil || string(header[:4]) != "FORM" {
		return nil, errAIFF
	}
	formSize := int64(binary.BigEndian.Uint32(header[4:8]))
	if formSize < 4 || formSize > size-base-8 {
		return nil, errAIFF
	}
	formEnd := base + 8 + formSize
	kind := string(header[8:])
	if kind != "AIFF" && kind != "AIFC" {
		return nil, errAIFF
	}
	d := &aiffDecoder{r: r}
	var comm, ssnd bool
	var dataBytes int64
	offset := base + 12
	for count := 0; offset < formEnd; count++ {
		if count >= maxAIFFChunks || formEnd-offset < 8 {
			return nil, errAIFF
		}
		if _, err = r.Seek(offset, io.SeekStart); err != nil {
			return nil, err
		}
		var h [8]byte
		if _, err = io.ReadFull(r, h[:]); err != nil {
			return nil, errAIFF
		}
		n := int64(binary.BigEndian.Uint32(h[4:]))
		if n+(n&1) > formEnd-offset-8 {
			return nil, errAIFF
		}
		body := offset + 8
		switch string(h[:4]) {
		case "COMM":
			if comm || n < 18 || kind == "AIFC" && n < 22 {
				return nil, errAIFF
			}
			var b [22]byte
			need := 18
			if kind == "AIFC" {
				need = 22
			}
			if _, err = io.ReadFull(r, b[:need]); err != nil {
				return nil, errAIFF
			}
			d.ch = int(binary.BigEndian.Uint16(b[:2]))
			d.length = int64(binary.BigEndian.Uint32(b[2:6]))
			d.bits = int(binary.BigEndian.Uint16(b[6:8]))
			rate, ok := aiffSampleRate(b[8:18])
			if !ok {
				return nil, errAIFF
			}
			d.rate = rate
			if d.ch < 1 || d.ch > 2 || d.length <= 0 || d.bits != 8 && d.bits != 16 && d.bits != 24 && d.bits != 32 {
				return nil, errAIFF
			}
			if kind == "AIFC" {
				switch string(b[18:]) {
				case "NONE", "twos":
				case "sowt":
					d.little = true
				default:
					return nil, errAIFF
				}
			}
			comm = true
		case "SSND":
			if ssnd || n < 8 {
				return nil, errAIFF
			}
			var b [8]byte
			if _, err = io.ReadFull(r, b[:]); err != nil {
				return nil, errAIFF
			}
			skip := int64(binary.BigEndian.Uint32(b[:4]))
			block := binary.BigEndian.Uint32(b[4:])
			if skip > n-8 || block != 0 {
				return nil, errAIFF
			}
			d.start = body + 8 + skip
			dataBytes = n - 8 - skip
			ssnd = true
		}
		offset = body + n + (n & 1)
	}
	if !comm || !ssnd || d.length*int64(d.frameBytes()) != dataBytes {
		return nil, errAIFF
	}
	if err = d.SetPosition(0); err != nil {
		return nil, err
	}
	return d, nil
}
func (d *aiffDecoder) SampleRate() int { return d.rate }
func (d *aiffDecoder) Channels() int   { return d.ch }
func (d *aiffDecoder) Len() int64      { return d.length }
func (d *aiffDecoder) frameBytes() int { return d.ch * (d.bits / 8) }
func (d *aiffDecoder) SetPosition(frame int64) error {
	if frame < 0 || frame > d.length {
		return errors.New("AIFF: seek outside track")
	}
	if _, err := d.r.Seek(d.start+frame*int64(d.frameBytes()), io.SeekStart); err != nil {
		return err
	}
	d.pos = frame
	return nil
}
func (d *aiffDecoder) Read(dst []float32) (int, error) {
	if d.pos >= d.length {
		return 0, io.EOF
	}
	if len(dst) == 0 {
		return 0, nil
	}
	frames := min(int64(min(len(dst)/d.ch, maxAIFFReadFrames)), d.length-d.pos)
	if frames <= 0 {
		return 0, io.ErrShortBuffer
	}
	fb := d.frameBytes()
	want := int(frames) * fb
	if cap(d.buf) < want {
		d.buf = make([]byte, want)
	}
	b := d.buf[:want]
	n, err := io.ReadFull(d.r, b)
	decoded := n / fb
	bps := d.bits / 8
	for i := 0; i < decoded*d.ch; i++ {
		s := b[i*bps : (i+1)*bps]
		var u uint32
		if d.little {
			for j := bps - 1; j >= 0; j-- {
				u = u<<8 | uint32(s[j])
			}
		} else {
			for _, v := range s {
				u = u<<8 | uint32(v)
			}
		}
		shift := uint(32 - d.bits)
		v := int32(u<<shift) >> shift
		dst[i] = float32(float64(v) / float64(uint64(1)<<uint(d.bits-1)))
	}
	d.pos += int64(decoded)
	if err != nil || n != want {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || err == nil {
			err = io.ErrUnexpectedEOF
		}
		return decoded * d.ch, err
	}
	if d.pos == d.length {
		return decoded * d.ch, io.EOF
	}
	return decoded * d.ch, nil
}

var _ audio.Decoder = (*aiffDecoder)(nil)

const maxMP4MovieBytes = 16 << 20
const maxMP4Boxes = 65536

// ProbeMP4Codec inspects a local regular M4A/MP4 container without opening
// a player. A recognized extension alone cannot distinguish AAC, ALAC,
// FLAC, Opus, or unsupported compressed content. This build deliberately
// admits only registered lossless codecs; fragmented streams are excluded.
// Packet corruption may still be detected later by the actual decoder.
func ProbeMP4Codec(path string) (codec string, duration time.Duration, err error) {
	defer func() {
		if recover() != nil {
			codec, duration, err = "", 0, errors.New("MP4: invalid movie header")
		}
	}()
	st, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !st.Mode().IsRegular() {
		return "", 0, errors.New("MP4: not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(st, actual) {
		return "", 0, errors.New("MP4: file changed")
	}
	return ProbeMP4Reader(f, actual.Size())
}

func ProbeMP4Reader(r io.ReaderAt, size int64) (codec string, duration time.Duration, err error) {
	defer func() {
		if recover() != nil {
			codec, duration, err = "", 0, errors.New("MP4: invalid movie header")
		}
	}()
	if err = CheckMP4HeaderBounds(r, size); err != nil {
		return "", 0, err
	}
	t, err := mp4.ReadTrack(r, size)
	if err != nil {
		return "", 0, err
	}
	if t.Fragmented || t.Duration <= 0 {
		return t.Codec, 0, errors.New("MP4: unsupported fragmented or unknown-duration audio")
	}
	if t.Codec != "alac" && t.Codec != "fLaC" || !t.Decodable() {
		return t.Codec, t.Duration, fmt.Errorf("MP4: unsupported codec %s", t.Codec)
	}
	return t.Codec, t.Duration, nil
}

// Verify a potentially MP4 source through the already opened regular file,
// before tag parsing or decoder construction. ID3-prefixed MP4 is not an
// admitted layout; normal ID3 MP3/FLAC still reach their existing decoder.
func ValidateAudioContainer(f *os.File) (string, error) {
	var head [16]byte
	n, _ := f.ReadAt(head[:], 0)
	if n >= 8 && string(head[4:8]) == "ftyp" {
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("MP4: invalid source")
		}
		codec, _, err := ProbeMP4Reader(f, info.Size())
		if err != nil {
			return "", err
		}
		if codec == "alac" {
			return "ALAC", nil
		}
		return "FLAC", nil
	}
	if n >= 10 && string(head[:3]) == "ID3" {
		size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		var after [8]byte
		if n, _ := f.ReadAt(after[:], 10+size); n == 8 && string(after[4:]) == "ftyp" {
			return "", errors.New("MP4: unsupported ID3 prefix")
		}
	}
	return "", nil
}

func CheckMP4HeaderBounds(r io.ReaderAt, size int64) error {
	var haveMovie bool
	budget := maxMP4Boxes
	for off, count := int64(0), 0; off < size; count++ {
		if budget <= 0 || size-off < 8 {
			return errors.New("MP4: invalid box bounds")
		}
		budget--
		var b [16]byte
		if _, err := r.ReadAt(b[:8], off); err != nil {
			return err
		}
		n := int64(binary.BigEndian.Uint32(b[:4]))
		h := int64(8)
		switch n {
		case 0:
			n = size - off
		case 1:
			if size-off < 16 {
				return errors.New("MP4: invalid extended box")
			}
			if _, err := r.ReadAt(b[8:], off+8); err != nil {
				return err
			}
			u := binary.BigEndian.Uint64(b[8:])
			if u > uint64(size-off) {
				return errors.New("MP4: invalid extended size")
			}
			n = int64(u)
			h = 16
		}
		if n < h || n > size-off {
			return errors.New("MP4: invalid box size")
		}
		kind := string(b[4:8])
		if count == 0 && kind != "ftyp" {
			return errors.New("MP4: unsupported file signature")
		}
		if kind == "moov" {
			if haveMovie || n > maxMP4MovieBytes {
				return errors.New("MP4: invalid or oversized movie metadata")
			}
			if err := guardMP4MovieTiming(r, off+h, off+n, &budget); err != nil {
				return err
			}
			haveMovie = true
		}
		if kind == "moof" {
			return errors.New("MP4: fragmented playback unsupported")
		}
		off += n
	}
	if !haveMovie {
		return errors.New("MP4: missing movie metadata")
	}
	return nil
}

// ProbeAIFFCodec checks the actual PCM header. The scanner can reject
// compressed or malformed AIFF-C instead of listing an unplayable track.
func ProbeAIFFCodec(path string) (duration time.Duration, err error) {
	st, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() {
		return 0, errAIFF
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(st, actual) {
		return 0, errAIFF
	}
	d, err := OpenAIFF(f)
	if err != nil {
		return 0, err
	}
	frames, rate := d.Len(), int64(d.SampleRate())
	return time.Duration(frames/rate)*time.Second + time.Duration(frames%rate*int64(time.Second)/rate), nil
}
