package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
)

// This is deliberately a bounded two-source proof, not an installed
// playback mode. The output is one contiguous decoded source timeline
// using two compatible lossless inputs. It adds no samples, trims no
// valid source samples, and does not claim hardware/output gaplessness.
// MP3/AAC encoder padding and sample-rate conversion between tracks are
// deliberately outside the scope.
const maxGaplessHours = 24

var (
	errGaplessIncompatible = errors.New("gapless: incompatible or unsupported lossless sources")
	errGaplessLength       = errors.New("gapless: decoder length does not match its declared frames")
	errGaplessFrame        = errors.New("gapless: decoder returned an invalid frame count")
)

type gaplessInput struct {
	decoder audio.Decoder
	format  string
	closer  io.Closer // owns the input file; decoder Close if any is also honored
}

func gaplessFormat(format string) bool {
	switch strings.ToLower(format) {
	case "wav", "flac":
		return true
	default:
		return false
	}
}
func gaplessSameObject(a, b any) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	if a == nil || b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	return ta == tb && ta.Comparable() && a == b
}
func gaplessCloseOne(c io.Closer) (err error) {
	if c == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			err = errors.New("gapless: source close failed")
		}
	}()
	err = c.Close()
	if errors.Is(err, os.ErrClosed) {
		err = nil
	}
	return
}
func (s gaplessInput) close() error {
	var err error
	if c, ok := s.decoder.(io.Closer); ok {
		err = gaplessCloseOne(c)
		if gaplessSameObject(c, s.closer) {
			return err
		}
	}
	return errors.Join(err, gaplessCloseOne(s.closer))
}

type gaplessDecoder struct {
	parts          [2]gaplessInput
	lengths        [2]int64
	rate, channels int
	total          int64
	part           int // 0 or 1; 2 means EOF
	within         int64
	position       int64
	terminal       error
	probe          []float32 // exactly one decoded frame, used only to verify EOF
	closeOnce      sync.Once
	closeErr       error
	closed         atomic.Bool
}

// newGaplessDecoder takes ownership of both inputs only on success. On
// failure the caller still owns both. Both sources must expose independent
// seekable decoders at the same decoded rate and mono/stereo layout.
func newGaplessDecoder(first, second gaplessInput) (d *gaplessDecoder, err error) {
	defer func() {
		if recover() != nil {
			d = nil
			err = errGaplessIncompatible
		}
	}()
	if first.decoder == nil || second.decoder == nil || gaplessSameObject(first.decoder, second.decoder) ||
		!gaplessFormat(first.format) || !gaplessFormat(second.format) {
		return nil, errGaplessIncompatible
	}
	rate, ch := first.decoder.SampleRate(), first.decoder.Channels()
	if rate <= 0 || rate > 384000 || (ch != 1 && ch != 2) ||
		second.decoder.SampleRate() != rate || second.decoder.Channels() != ch {
		return nil, errGaplessIncompatible
	}
	a, b := first.decoder.Len(), second.decoder.Len()
	// Positive exact lengths and checked frame/time arithmetic. Bound a
	// pair to a generous 24 hours; never materialize a file's whole PCM.
	maxFrames := int64(rate) * maxGaplessHours * 60 * 60
	if a <= 0 || b <= 0 || a > maxFrames || b > maxFrames-a {
		return nil, errGaplessIncompatible
	}
	if err := first.decoder.SetPosition(0); err != nil {
		return nil, fmt.Errorf("gapless: first source seek: %w", err)
	}
	if err := second.decoder.SetPosition(0); err != nil {
		return nil, fmt.Errorf("gapless: second source seek: %w", err)
	}
	return &gaplessDecoder{
		parts: [2]gaplessInput{first, second}, lengths: [2]int64{a, b},
		rate: rate, channels: ch, total: a + b, probe: make([]float32, ch),
	}, nil
}

func (d *gaplessDecoder) SampleRate() int       { return d.rate }
func (d *gaplessDecoder) Channels() int         { return d.channels }
func (d *gaplessDecoder) Len() int64            { return d.total }
func (d *gaplessDecoder) BoundaryFrames() int64 { return d.lengths[0] }

// Segment mapping for a potential app integration. The UI must use the
// Player's heard combined position, not decoder read-ahead, when changing
// displayed track identity. The mapping is bounded and keeps timeline
// arithmetic independent of the decoder's worker state.
type gaplessSegment struct {
	Index              int
	Position, Duration time.Duration
}

func (d *gaplessDecoder) frameTime(n int64) time.Duration {
	return time.Duration(float64(n) * float64(time.Second) / float64(d.rate))
}
func (d *gaplessDecoder) Boundary() time.Duration { return d.frameTime(d.lengths[0]) }
func (d *gaplessDecoder) SegmentAt(position time.Duration) gaplessSegment {
	position = max(0, min(d.frameTime(d.total), position))
	if position < d.Boundary() {
		return gaplessSegment{Index: 0, Position: position, Duration: d.Boundary()}
	}
	duration := d.frameTime(d.lengths[1])
	return gaplessSegment{Index: 1, Position: min(duration, position-d.Boundary()), Duration: duration}
}

func (d *gaplessDecoder) fail(n int, err error) (int, error) {
	d.terminal = err
	return n, err
}

// Verify declared length at the boundary rather than silently trimming
// extra frames from a malformed FLAC/header. A decoder may return n>0
// with io.EOF, in which case its end has already been established.
func (d *gaplessDecoder) verifyEOF(part int) error {
	n, err := d.parts[part].decoder.Read(d.probe)
	if n < 0 || n > len(d.probe) || n%d.channels != 0 {
		return errGaplessFrame
	}
	if n > 0 {
		return errGaplessLength
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return io.ErrNoProgress
}
func (d *gaplessDecoder) advance() {
	d.part++
	d.within = 0
}

// Read fills a caller's buffer even when it straddles the first track's
// EOF. Only an invalid stream or final EOF may end the read early.
func (d *gaplessDecoder) Read(buf []float32) (n int, err error) {
	defer func() {
		if recover() != nil {
			n, err = d.fail(n, errors.New("gapless: decoder failed"))
		}
	}()
	if d.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	if d.terminal != nil {
		return 0, d.terminal
	}
	if len(buf) == 0 {
		return 0, nil
	}
	limit := len(buf) / d.channels * d.channels
	if limit == 0 {
		return 0, io.ErrShortBuffer
	}
	for n < limit && d.part < 2 {
		remaining := d.lengths[d.part] - d.within
		if remaining <= 0 {
			// The previous call reached an exact boundary. Validate the
			// source's EOF before continuing; never insert padding.
			if e := d.verifyEOF(d.part); e != nil {
				return d.fail(n, e)
			}
			d.advance()
			continue
		}
		wantFrames := min(int64((limit-n)/d.channels), remaining)
		want := int(wantFrames) * d.channels
		k, e := d.parts[d.part].decoder.Read(buf[n : n+want])
		if k < 0 || k > want || k%d.channels != 0 {
			return d.fail(n, errGaplessFrame)
		}
		n += k
		frames := int64(k / d.channels)
		d.within += frames
		d.position += frames
		if e != nil && !errors.Is(e, io.EOF) {
			return d.fail(n, e)
		}
		if errors.Is(e, io.EOF) && d.within != d.lengths[d.part] {
			return d.fail(n, io.ErrUnexpectedEOF)
		}
		if k == 0 && e == nil {
			return d.fail(n, io.ErrNoProgress)
		}
		if d.within == d.lengths[d.part] {
			if !errors.Is(e, io.EOF) {
				if e := d.verifyEOF(d.part); e != nil {
					return d.fail(n, e)
				}
			}
			d.advance()
		}
	}
	if d.part == 2 {
		return n, io.EOF
	}
	return n, nil
}

// SetPosition seeks by combined source frames. Seeking into the first
// source resets the second to zero up front, so later reads crossing the
// boundary never inherit the previous second-source cursor.
func (d *gaplessDecoder) SetPosition(frame int64) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("gapless: decoder seek failed")
			d.terminal = err
		}
	}()
	if d.closed.Load() {
		return io.ErrClosedPipe
	}
	if frame < 0 || frame > d.total {
		return errors.New("gapless: seek out of range")
	}
	if frame == d.total {
		d.part, d.within, d.position, d.terminal = 2, 0, frame, nil
		return nil
	}
	part, relative := 0, frame
	if frame >= d.lengths[0] {
		part, relative = 1, frame-d.lengths[0]
	}
	if err := d.parts[part].decoder.SetPosition(relative); err != nil {
		d.terminal = err
		return err
	}
	if part == 0 {
		if err := d.parts[1].decoder.SetPosition(0); err != nil {
			d.terminal = err
			return err
		}
	}
	d.part, d.within, d.position, d.terminal = part, relative, frame, nil
	return nil
}

func (d *gaplessDecoder) Close() error {
	d.closeOnce.Do(func() {
		d.closed.Store(true)
		d.closeErr = errors.Join(d.parts[0].close(), d.parts[1].close())
	})
	return d.closeErr
}

// The inputs are ordinary user-owned regular lossless files. Format is
// checked by the actual registered decoder, not by the extension.
func openGaplessInput(path string) (out gaplessInput, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return out, err
	}
	if !st.Mode().IsRegular() {
		return out, errGaplessIncompatible
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	out.closer = f
	defer func() {
		if recover() != nil {
			err = errGaplessIncompatible
		}
		if err != nil {
			out.close()
			out = gaplessInput{}
		}
	}()
	out.decoder, out.format, err = audio.NewDecoder(f)
	if err != nil {
		return out, err
	}
	if out.decoder == nil || !gaplessFormat(out.format) {
		return out, errGaplessIncompatible
	}
	return out, nil
}

// openGaplessPair pre-opens two files and transfers ownership to one
// continuous decoder. This does not itself schedule any playback.
func openGaplessPair(firstPath, secondPath string) (*gaplessDecoder, error) {
	first, err := openGaplessInput(firstPath)
	if err != nil {
		return nil, err
	}
	second, err := openGaplessInput(secondPath)
	if err != nil {
		first.close()
		return nil, err
	}
	d, err := newGaplessDecoder(first, second)
	if err != nil {
		first.close()
		second.close()
		return nil, err
	}
	return d, nil
}

var _ audio.Decoder = (*gaplessDecoder)(nil)
var _ io.Closer = (*gaplessDecoder)(nil)
