package app

import (
	"errors"
	"fmt"
	"io"
	"nada/internal/media"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/audio"
)

// This is deliberately a bounded lossless-run proof, not an installed
// playback mode. The output is one contiguous decoded source timeline
// using 2–12 compatible lossless inputs. It adds no samples, trims no
// valid source samples, and does not claim hardware/output gaplessness.
// MP3/AAC encoder padding and sample-rate conversion between tracks are
// deliberately outside the scope.
const maxGaplessHours = 24
const maxGaplessTracks = 12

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
	parts          []gaplessInput
	sources        []os.FileInfo // captured from actual owned input descriptors
	lengths        []int64
	starts         []int64
	rate, channels int
	total          int64
	part           int // len(parts) means EOF
	within         int64
	position       int64
	terminal       error
	probe          []float32 // exactly one decoded frame, used only to verify EOF
	closeOnce      sync.Once
	closeErr       error
	closed         atomic.Bool
	failed         atomic.Bool
	failureFrame   atomic.Int64
}

// newGaplessDecoder takes ownership of both inputs only on success. On
// failure the caller still owns both. Both sources must expose independent
// seekable decoders at the same decoded rate and mono/stereo layout.
func newGaplessDecoder(first, second gaplessInput) (*gaplessDecoder, error) {
	return newGaplessRun([]gaplessInput{first, second})
}

// newGaplessRun takes ownership only on success. No caller slice alias
// is retained. Each source decoder and owning closer must be independent.
func newGaplessRun(inputs []gaplessInput) (d *gaplessDecoder, err error) {
	defer func() {
		if recover() != nil {
			d = nil
			err = errGaplessIncompatible
		}
	}()
	if len(inputs) < 2 || len(inputs) > maxGaplessTracks || inputs[0].decoder == nil {
		return nil, errGaplessIncompatible
	}
	rate, ch := inputs[0].decoder.SampleRate(), inputs[0].decoder.Channels()
	if rate <= 0 || rate > 384000 || (ch != 1 && ch != 2) {
		return nil, errGaplessIncompatible
	}
	maxFrames := int64(rate) * maxGaplessHours * 60 * 60
	lengths, starts := make([]int64, len(inputs)), make([]int64, len(inputs))
	sources := make([]os.FileInfo, len(inputs))
	var total int64
	for i, input := range inputs {
		if input.decoder == nil || !gaplessFormat(input.format) ||
			input.decoder.SampleRate() != rate || input.decoder.Channels() != ch {
			return nil, errGaplessIncompatible
		}
		for _, prior := range inputs[:i] {
			if gaplessSameObject(input.decoder, prior.decoder) ||
				gaplessSameObject(input.closer, prior.closer) ||
				gaplessSameObject(input.decoder, prior.closer) ||
				gaplessSameObject(input.closer, prior.decoder) {
				return nil, errGaplessIncompatible
			}
		}
		n := input.decoder.Len()
		if n <= 0 || n > maxFrames-total {
			return nil, errGaplessIncompatible
		}
		if f, ok := input.closer.(*os.File); ok {
			info, e := f.Stat()
			if e != nil || !info.Mode().IsRegular() {
				return nil, errGaplessIncompatible
			}
			sources[i] = info
		}
		starts[i], lengths[i] = total, n
		total += n
	}
	for i, input := range inputs {
		if err := input.decoder.SetPosition(0); err != nil {
			return nil, fmt.Errorf("gapless: source %d seek: %w", i+1, err)
		}
	}
	return &gaplessDecoder{
		parts: append([]gaplessInput(nil), inputs...), sources: sources, lengths: lengths, starts: starts,
		rate: rate, channels: ch, total: total, probe: make([]float32, ch),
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
	rate := int64(d.rate)
	return time.Duration(n/rate)*time.Second + time.Duration((n%rate)*int64(time.Second)/rate)
}
func (d *gaplessDecoder) Boundary() time.Duration { return d.frameTime(d.lengths[0]) }
func (d *gaplessDecoder) SegmentCount() int       { return len(d.parts) }

// SegmentFileInfo is immutable and can be compared on the app thread;
// the decoder remains the only owner of its underlying file.
func (d *gaplessDecoder) SegmentFileInfo(index int) os.FileInfo {
	if index < 0 || index >= len(d.sources) {
		return nil
	}
	return d.sources[index]
}

func (d *gaplessDecoder) SegmentBounds(index int) (startFrame, endFrame int64, ok bool) {
	if index < 0 || index >= len(d.parts) {
		return 0, 0, false
	}
	return d.starts[index], d.starts[index] + d.lengths[index], true
}

func (d *gaplessDecoder) SegmentStart(index int) time.Duration {
	start, _, ok := d.SegmentBounds(index)
	if !ok {
		return 0
	}
	return d.frameTime(start)
}

// Difference of combined boundary timestamps avoids a rounding error
// accumulating when individually rounded segment durations are summed.
func (d *gaplessDecoder) SegmentDuration(index int) time.Duration {
	start, end, ok := d.SegmentBounds(index)
	if !ok {
		return 0
	}
	return d.frameTime(end) - d.frameTime(start)
}

func (d *gaplessDecoder) SegmentAt(position time.Duration) gaplessSegment {
	position = max(0, min(d.frameTime(d.total), position))
	for i := range d.parts {
		start, duration := d.SegmentStart(i), d.SegmentDuration(i)
		if i == len(d.parts)-1 || position < start+duration {
			return gaplessSegment{Index: i, Position: min(duration, position-start), Duration: duration}
		}
	}
	panic("gapless: invalid empty run")
}

// Failed reports a decode/seek error to the owner without reading worker
// state. Natural EOF and ordinary close are not failures.
func (d *gaplessDecoder) Failed() bool { return d.failed.Load() }

// FailedAt is the decoded timeline endpoint, not the read-ahead clock.
// It prevents attributing an exact failed boundary to an unplayed track.
func (d *gaplessDecoder) FailedAt() (time.Duration, bool) {
	if !d.failed.Load() {
		return 0, false
	}
	return d.frameTime(d.failureFrame.Load()), true
}

func (d *gaplessDecoder) fail(n int, err error) (int, error) {
	d.failureFrame.Store(d.position)
	d.failed.Store(true)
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

// Read fills a caller's buffer even when it straddles any track's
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
	for n < limit && d.part < len(d.parts) {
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
	if d.part == len(d.parts) {
		return n, io.EOF
	}
	return n, nil
}

// SetPosition seeks by combined source frames. Seeking into any
// source resets all following sources to zero, so later reads never
// inherit stale cursors from a prior traversal.
func (d *gaplessDecoder) SetPosition(frame int64) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("gapless: decoder seek failed")
			d.terminal = err
			d.failureFrame.Store(frame)
			d.failed.Store(true)
		}
	}()
	if d.closed.Load() {
		return io.ErrClosedPipe
	}
	if frame < 0 || frame > d.total {
		return errors.New("gapless: seek out of range")
	}
	if frame == d.total {
		d.part, d.within, d.position, d.terminal = len(d.parts), 0, frame, nil
		d.failed.Store(false)
		return nil
	}
	part := 0
	for i := range d.starts {
		if d.starts[i] > frame {
			break
		}
		part = i
	}
	relative := frame - d.starts[part]
	if err := d.parts[part].decoder.SetPosition(relative); err != nil {
		d.terminal = err
		d.failureFrame.Store(frame)
		d.failed.Store(true)
		return err
	}
	for i := part + 1; i < len(d.parts); i++ {
		if err := d.parts[i].decoder.SetPosition(0); err != nil {
			d.terminal = err
			d.failureFrame.Store(frame)
			d.failed.Store(true)
			return err
		}
	}
	d.part, d.within, d.position, d.terminal = part, relative, frame, nil
	d.failed.Store(false)
	return nil
}

func (d *gaplessDecoder) Close() error {
	d.closeOnce.Do(func() {
		d.closed.Store(true)
		for _, input := range d.parts {
			d.closeErr = errors.Join(d.closeErr, input.close())
		}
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
	opened, e := f.Stat()
	if e != nil || !sameWaveFile(st, opened) {
		return out, errGaplessIncompatible
	}
	if _, err = media.ValidateAudioContainer(f); err != nil {
		return out, err
	}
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
	return openGaplessRun([]string{firstPath, secondPath})
}

// openGaplessRun preopens at most 12 regular local lossless files. It
// releases every opened input on failure, including incompatible later tracks.
func openGaplessRun(paths []string) (*gaplessDecoder, error) {
	if len(paths) < 2 || len(paths) > maxGaplessTracks {
		return nil, errGaplessIncompatible
	}
	inputs := make([]gaplessInput, 0, len(paths))
	closeInputs := func() {
		for _, input := range inputs {
			_ = input.close()
		}
	}
	for _, path := range paths {
		input, err := openGaplessInput(path)
		if err != nil {
			closeInputs()
			return nil, err
		}
		inputs = append(inputs, input)
	}
	d, err := newGaplessRun(inputs)
	if err != nil {
		closeInputs()
		return nil, err
	}
	return d, nil
}

var _ audio.Decoder = (*gaplessDecoder)(nil)
var _ io.Closer = (*gaplessDecoder)(nil)
