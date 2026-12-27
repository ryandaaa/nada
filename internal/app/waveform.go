package app

import (
	"context"
	"errors"
	"io"
	"math"
	"nada/internal/assets"
	"nada/internal/media"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

const (
	waveformBins              = 512
	waveformCacheSize         = 32
	waveformFileLimit   int64 = 128 << 20
	waveformFrameLimit  int64 = 40_000_000
	waveformSampleLimit int64 = 80_000_000
	waveformTimeLimit         = 12 * time.Second
)

var (
	errWaveformLimit       = errors.New("This track is too large for waveform preview.")
	errWaveformUnavailable = errors.New("Waveform unavailable for this audio file.")
	errWaveformChanged     = errors.New("This file changed while analyzing. Reopen the waveform to retry.")
)

type waveformKey struct{ track, path string }
type waveformData struct {
	peaks    []audio.Peak
	duration time.Duration
}
type waveformResult struct {
	data    waveformData
	message string
}
type waveformJob struct {
	key    waveformKey
	cancel context.CancelFunc
}
type waveformState struct {
	waveformExpanded bool
	waveformRunning  *waveformJob
	waveformCache    map[waveformKey]waveformResult
	waveformOrder    []waveformKey
}

func (a *app) waveformFile(key string) waveformKey {
	if key == "" || a.libraryRootUnavailable(key) {
		return waveformKey{track: key}
	}
	path := key
	if strings.HasPrefix(key, "tg:") {
		path = a.cachedTrackPath(key)
	}
	return waveformKey{track: key, path: path}
}

func (a *app) waveTarget() waveformKey {
	if !a.waveformExpanded || a.immersive || a.mini {
		return waveformKey{}
	}
	switch a.panel {
	case "Now playing":
		return a.waveformFile(a.Last)
	case "Track details":
		return a.waveformFile(a.detailKey)
	}
	return waveformKey{}
}
func (a *app) waveformScope() {
	if job := a.waveformRunning; job != nil && job.key != a.waveTarget() {
		job.cancel()
	}
}
func (a *app) invalidateWaveformTracks(updated, removed []string) {
	changed := func(k string) bool { return slices.Contains(updated, k) || slices.Contains(removed, k) }
	if job := a.waveformRunning; job != nil && changed(job.key.track) {
		job.cancel()
	}
	a.waveformOrder = slices.DeleteFunc(a.waveformOrder, func(k waveformKey) bool {
		if changed(k.track) {
			delete(a.waveformCache, k)
			return true
		}
		return false
	})
}
func (a *app) rememberWaveform(k waveformKey, r waveformResult) {
	if a.waveformCache == nil {
		a.waveformCache = map[waveformKey]waveformResult{}
	}
	if _, ok := a.waveformCache[k]; ok {
		a.waveformCache[k] = r
		return
	}
	if len(a.waveformOrder) >= waveformCacheSize {
		delete(a.waveformCache, a.waveformOrder[0])
		a.waveformOrder = a.waveformOrder[1:]
	}
	a.waveformCache[k] = r
	a.waveformOrder = append(a.waveformOrder, k)
}

func (a *app) requestWaveform(key waveformKey) {
	if key.path == "" || a.win == nil || key != a.waveTarget() {
		return
	}
	if _, ok := a.waveformCache[key]; ok {
		return
	}
	// Keep only one decoder alive at any moment. A canceled decoder closes
	// its file and releases the worker before another starts.
	if a.waveformRunning != nil {
		return
	}
	owner, cancel := context.WithCancel(context.Background())
	job := &waveformJob{key: key, cancel: cancel}
	a.waveformRunning = job
	go func() {
		ctx, deadline := context.WithTimeout(owner, waveformTimeLimit)
		defer deadline()
		data, err := readWaveform(ctx, key.path)
		mygo.RunOnMain(func() {
			if a.waveformRunning != job {
				return
			}
			a.waveformRunning = nil
			if owner.Err() == nil && key == a.waveTarget() {
				result := waveformResult{data: data}
				if err != nil {
					switch {
					case errors.Is(err, context.DeadlineExceeded):
						result.message = "Waveform analysis timed out."
					case errors.Is(err, errWaveformLimit) || errors.Is(err, errWaveformChanged):
						result.message = err.Error()
					default:
						result.message = errWaveformUnavailable.Error()
					}
				}
				a.rememberWaveform(key, result)
			}
			cancel()
			a.refresh()
		})
	}()
}

// A cancel-aware ReadSeeker prevents format opening/indexing from ignoring
// cancellation between disk reads. The worker owns its own file, never the
// decoder or file currently producing playback.
type waveReader struct {
	context.Context
	r io.ReadSeeker
}

func (r waveReader) Read(b []byte) (int, error) {
	if e := r.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}
func (r waveReader) Seek(offset int64, whence int) (int64, error) {
	if e := r.Err(); e != nil {
		return 0, e
	}
	return r.r.Seek(offset, whence)
}

type waveBudgetDecoder struct {
	audio.Decoder
	context.Context
	left int64
}

func (d *waveBudgetDecoder) Read(b []float32) (int, error) {
	if e := d.Err(); e != nil {
		return 0, e
	}
	n, e := d.Decoder.Read(b)
	ch := d.Channels()
	if ch <= 0 || n < 0 || n > len(b) || n%ch != 0 {
		return 0, errWaveformUnavailable
	}
	d.left -= int64(n / ch)
	if d.left < 0 {
		return 0, errWaveformLimit
	}
	return n, e
}

// Peaks come from actual decoded PCM. Unknown or unreasonable advertised
// lengths are declined, and the decoder must fit a strict budget even if
// a malformed file advertises far fewer frames than it contains.
func readWaveform(ctx context.Context, path string) (data waveformData, err error) {
	defer func() {
		if recover() != nil {
			data = waveformData{}
			err = errWaveformUnavailable
		}
	}()
	if e := ctx.Err(); e != nil {
		return data, e
	}
	before, e := os.Stat(path)
	if e != nil || !before.Mode().IsRegular() {
		return data, errWaveformUnavailable
	}
	if before.Size() <= 0 || before.Size() > waveformFileLimit {
		return data, errWaveformLimit
	}
	f, e := os.Open(path)
	if e != nil {
		return data, e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !sameWaveFile(before, opened) {
		return data, errWaveformChanged
	}
	mp4Codec, e := media.ValidateAudioContainer(f)
	if e != nil {
		return data, e
	}
	d, format, e := audio.NewDecoder(waveReader{Context: ctx, r: f})
	if e == nil && format == "mp4" && mp4Codec == "" {
		e = errWaveformUnavailable
	}
	if e != nil {
		if ctx.Err() != nil {
			return data, ctx.Err()
		}
		return data, e
	}
	if closer, ok := d.(io.Closer); ok {
		defer closer.Close()
	}
	n, rate, ch := d.Len(), d.SampleRate(), d.Channels()
	if n <= 0 || rate <= 0 || rate > 192000 || ch <= 0 || ch > 8 {
		return data, errWaveformUnavailable
	}
	maxFrames := min(waveformFrameLimit, waveformSampleLimit/int64(ch))
	if n > maxFrames {
		return data, errWaveformLimit
	}
	group := max(int64(1), (n+waveformBins-1)/waveformBins)
	// ReadPeaks returns one peak for every group frames. Never let it
	// allocate more than ~1024 entries, including underreported Len().
	budget := min(maxFrames, group*waveformBins*2)
	peaks, frames, e := audio.ReadPeaks(&waveBudgetDecoder{Decoder: d, Context: ctx, left: budget}, int(group))
	if ctx.Err() != nil {
		return data, ctx.Err()
	}
	if e != nil {
		return data, e
	}
	if frames <= 0 || len(peaks) == 0 {
		return data, errWaveformUnavailable
	}
	after, e := os.Stat(path)
	if e != nil || !sameWaveFile(opened, after) {
		return data, errWaveformChanged
	}
	// Compact frames into at most 512 min/max bins without smoothing over
	// transients. Duration comes from actual decoded frames, not file size.
	return waveformData{peaks: aggregateWavePeaks(peaks, waveformBins), duration: time.Duration(frames) * time.Second / time.Duration(rate)}, nil
}
func sameWaveFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}
func aggregateWavePeaks(peaks []audio.Peak, count int) []audio.Peak {
	count = min(len(peaks), max(0, count))
	if count == 0 {
		return nil
	}
	out := make([]audio.Peak, count)
	for i := range count {
		start, end := i*len(peaks)/count, (i+1)*len(peaks)/count
		p := audio.Peak{Min: 1, Max: -1}
		for _, q := range peaks[start:end] {
			lo, hi := q.Min, q.Max
			if math.IsNaN(float64(lo)) {
				lo = 0
			}
			if math.IsNaN(float64(hi)) {
				hi = 0
			}
			p.Min = min(p.Min, max(-1, min(1, lo)))
			p.Max = max(p.Max, max(-1, min(1, hi)))
		}
		out[i] = p
	}
	return out
}

func drawWaveform(p *ui.Painter, r ui.Rect, peaks []audio.Peak, ratio float32, accent, unplayed, bg ui.Color, seek bool) {
	if r.W < 2 || r.H < 2 {
		return
	}
	p.Fill(r, bg, 10)
	mid := r.Y + r.H/2
	amp := max(1, r.H/2-6)
	cols := aggregateWavePeaks(peaks, max(1, int(r.W/3)))
	for i, q := range cols {
		frac := (float32(i) + .5) / float32(len(cols))
		x := r.X + r.W*frac
		top := mid - q.Max*amp
		bottom := mid - q.Min*amp
		if bottom-top < 1 {
			top -= .5
			bottom += .5
		}
		color := unplayed
		if seek && frac <= ratio {
			color = accent
		}
		p.Fill(ui.Rect{X: x - 1, Y: top, W: 2, H: max(1, bottom-top)}, color, 1)
	}
	if seek {
		x := min(r.X+r.W-1, max(r.X+1, r.X+r.W*ratio))
		p.Fill(ui.Rect{X: x - .75, Y: r.Y + 4, W: 1.5, H: r.H - 8}, accent, 1)
	}
}

func (s screen) waveform(k string) {
	if k == "" {
		return
	}
	c := s.c
	target := s.waveformFile(k)
	b := ui.Row(c.Key("waveform-toggle:" + k)).Gap(8).Height(30).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Radius(7).Label("Waveform").OnClick(func() {
		s.waveformExpanded = !s.waveformExpanded
		s.waveformScope()
	})
	if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() {
		s.text("Waveform").Font("Onest Bold").FontSize(13).Grow(1)
		rotation := float32(0)
		if s.waveformExpanded {
			rotation = 180
		}
		ui.Icon(c, assets.Symbols["Chevron"]).Size(15, 15).TextColor(s.mut).Rotate(rotation)
	})
	if !s.waveformExpanded {
		return
	}
	cueD := s.songs[k].Length
	if k == s.Last && s.player != nil {
		cueD = s.trackDuration()
	}
	defer func() { s.cueMarkers(k, cueD) }()
	if k == s.Last {
		s.abLoopControls()
	}
	if target.path == "" {
		label := "Waveform becomes available after download."
		if s.libraryRootUnavailable(k) {
			label = "Waveform becomes available when the folder reconnects."
		}
		ui.Text(c, label).Font("Onest").FontSize(12).TextColor(s.mut)
		return
	}
	r, ok := s.waveformCache[target]
	if !ok {
		s.requestWaveform(target)
		s.text("Analyzing local audio…").TextColor(s.mut).FontSize(12)
		return
	}
	if r.message != "" {
		ui.Text(c, r.message).Font("Onest").FontSize(12).TextColor(s.mut)
		if r.message != errWaveformLimit.Error() {
			s.action("Retry waveform", func() {
				delete(s.waveformCache, target)
				s.waveformOrder = slices.DeleteFunc(s.waveformOrder, func(v waveformKey) bool { return v == target })
				s.requestWaveform(target)
			})
		}
		return
	}
	d := r.data.duration
	canSeek := k == s.Last && d > 0
	pos := time.Duration(0)
	if canSeek {
		pos = s.Position
		if s.player != nil {
			pos = s.trackPosition()
			if actual := s.trackDuration(); actual > 0 {
				d = actual
			}
		}
	}
	cueD = d
	cuePins := s.cueTicks(k, d)
	ratio := float32(0)
	if canSeek {
		ratio = float32(max(0, min(1, float64(pos)/float64(d))))
	}
	accent := ui.Hex("#294465")
	if s.Dark {
		accent = ui.Hex("#b9d7ff")
	}
	var el ui.Element
	if canSeek {
		v := pos.Seconds()
		el = ui.SliderBase(c.Key("waveform-seek:"+k), &v, 0, d.Seconds()).Label("Waveform seek").Height(58).Cursor(ui.CursorPointer)
		if el.Changed() {
			seek := time.Duration(v * float64(time.Second))
			s.seekTo(seek)
		}
	} else {
		el = ui.Row(c.Key("waveform-preview:" + k)).Height(58).Label("Waveform preview")
	}
	el.Draw(func(p *ui.Painter, rect ui.Rect) {
		drawWaveform(p, rect, r.data.peaks, ratio, accent, s.mut, s.soft, canSeek)
		if canSeek {
			s.drawABRange(p, rect, d)
		}
		drawCueTicks(p, rect, cuePins, d, s.ink)
	})
	x, _, over := el.PointerPosition()
	shown := clock(pos)
	if over {
		if rect := el.Bounds(); rect.W > 0 {
			shown = clock(time.Duration(float64(d) * float64(min(1, max(0, x/rect.W)))))
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text(shown).TextColor(s.mut).FontSize(11).Label("Waveform time " + shown).Grow(1)
		s.text(clock(d)).TextColor(s.mut).FontSize(11)
	})
}
