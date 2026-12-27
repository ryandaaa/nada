package app

import (
	"bytes"
	"image"
	"math"
	"nada/internal/localfile"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

const (
	maxOverviewCoverSide    = 512
	maxOverviewCoverPixels  = 125000
	maxOverviewCoverBytes   = 24 << 20
	maxOverviewCoverEntries = 48
)

type overviewCoverEntry struct {
	image ui.ImageSource
	bytes int64
}
type playlistOverviewCoverState struct {
	overviewCovers     map[string]overviewCoverEntry
	overviewCoverOrder []string // oldest first
	overviewCoverBytes int64
	overviewCoverBusy  bool
	overviewCoverEpoch uint64
}

// Only actual user-selected JPEG/PNG covers. Preserve aspect ratio and
// focal-point crop (the shared tile uses playlist.Offset). The separate
// thumbnail cache avoids evicting higher-resolution playlist header art.
func decodePlaylistOverviewCover(path string) (src ui.ImageSource, cost int64) {
	defer func() {
		if recover() != nil {
			src, cost = nil, 0
		}
	}()
	data, err := localfile.ReadBoundedRegularFile(path, maxPlaylistCoverFile)
	if err != nil {
		return nil, 0
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 25_000_000 {
		return nil, 0
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || im.Bounds().Dx() != cfg.Width || im.Bounds().Dy() != cfg.Height {
		return nil, 0
	}
	scale := math.Min(1, float64(maxOverviewCoverSide)/float64(max(cfg.Width, cfg.Height)))
	scale = math.Min(scale, math.Sqrt(float64(maxOverviewCoverPixels)/(float64(cfg.Width)*float64(cfg.Height))))
	w, h := max(1, int(float64(cfg.Width)*scale)), max(1, int(float64(cfg.Height)*scale))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(out, out.Bounds(), im, im.Bounds(), draw.Src, nil)
	return ui.NewBitmap(out), int64(len(out.Pix))
}
func (a *app) removePlaylistOverviewCover(path string) {
	if old, ok := a.overviewCovers[path]; ok {
		delete(a.overviewCovers, path)
		a.overviewCoverBytes -= old.bytes
		if i := slices.Index(a.overviewCoverOrder, path); i >= 0 {
			a.overviewCoverOrder = slices.Delete(a.overviewCoverOrder, i, i+1)
		}
	}
}
func (a *app) invalidatePlaylistOverviewCover(path string) {
	if path == "" {
		return
	}
	a.removePlaylistOverviewCover(path)
	// One in-flight decode may refer to the old contents. Drop its
	// result; queue another only when a visible tile asks for it.
	a.overviewCoverEpoch++
}
func (a *app) rememberPlaylistOverviewCover(path string, src ui.ImageSource, cost int64) {
	a.removePlaylistOverviewCover(path)
	if a.overviewCovers == nil {
		a.overviewCovers = make(map[string]overviewCoverEntry)
	}
	a.overviewCovers[path] = overviewCoverEntry{src, cost}
	a.overviewCoverOrder = append(a.overviewCoverOrder, path)
	a.overviewCoverBytes += cost
	for len(a.overviewCoverOrder) > maxOverviewCoverEntries || a.overviewCoverBytes > maxOverviewCoverBytes {
		a.removePlaylistOverviewCover(a.overviewCoverOrder[0])
	}
}
func (a *app) playlistOverviewCover(path string, allow bool) ui.ImageSource {
	if path == "" {
		return nil
	}
	if entry, ok := a.overviewCovers[path]; ok {
		if i := slices.Index(a.overviewCoverOrder, path); i >= 0 {
			a.overviewCoverOrder = slices.Delete(a.overviewCoverOrder, i, i+1)
			a.overviewCoverOrder = append(a.overviewCoverOrder, path)
		}
		return entry.image
	}
	if !allow {
		return nil
	}
	// Native toolkit tester has no app event loop; same local thumbnail
	// decoder/cache runs synchronously for deterministic screenshots.
	if a.win == nil {
		img, cost := decodePlaylistOverviewCover(path)
		a.rememberPlaylistOverviewCover(path, img, cost)
		return img
	}
	if a.overviewCoverBusy {
		return nil
	}
	a.overviewCoverBusy = true
	epoch := a.overviewCoverEpoch
	go func() {
		img, cost := decodePlaylistOverviewCover(path)
		mygo.RunOnMain(func() { a.acceptPlaylistOverviewCover(epoch, path, img, cost) })
	}()
	return nil
}

// Main-thread acceptance is separate from decoding. A cover invalidated
// while one worker was reading cannot reappear from that old completion.
func (a *app) acceptPlaylistOverviewCover(epoch uint64, path string, img ui.ImageSource, cost int64) {
	a.overviewCoverBusy = false
	if a.overviewCoverEpoch == epoch {
		a.rememberPlaylistOverviewCover(path, img, cost)
	}
	if a.page == playlistOverviewPage {
		a.refresh()
	}
}
