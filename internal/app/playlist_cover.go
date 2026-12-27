package app

import (
	"bytes"
	"container/list"
	"image"
	"math"
	"nada/internal/localfile"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

const (
	maxPlaylistCoverFile   = 24 << 20
	maxPlaylistCoverSide   = 1600
	maxPlaylistCoverPixels = 1_600_000
	maxPlaylistCoverBytes  = 48 << 20
	maxPlaylistCoverRows   = 24
)

type playlistCoverEntry struct {
	path  string
	image ui.ImageSource
	bytes int64
}

// Window/UI-owned cache. The pixels retained by source entries are bounded;
// live renderer textures and scene references may outlive an evicted entry.
// Negative results also occupy a bounded LRU row to avoid retrying a bad
// file every frame. Reselecting a cover explicitly invalidates that entry.
type playlistCoverCache struct {
	rows  map[string]*list.Element
	order list.List
	bytes int64
}

func (cache *playlistCoverCache) get(path string) ui.ImageSource {
	if path == "" {
		return nil
	}
	if row := cache.rows[path]; row != nil {
		cache.order.MoveToFront(row)
		return row.Value.(playlistCoverEntry).image
	}
	var src ui.ImageSource
	var cost int64
	if data, err := localfile.ReadBoundedRegularFile(path, maxPlaylistCoverFile); err == nil {
		src, cost = decodePlaylistCover(data)
	}
	cache.insert(path, src, cost)
	return src
}

func (cache *playlistCoverCache) invalidate(path string) {
	if row := cache.rows[path]; row != nil {
		cache.remove(row)
	}
}

func (cache *playlistCoverCache) remove(row *list.Element) {
	entry := row.Value.(playlistCoverEntry)
	delete(cache.rows, entry.path)
	cache.order.Remove(row)
	cache.bytes -= entry.bytes
}

func (cache *playlistCoverCache) insert(path string, src ui.ImageSource, cost int64) {
	cache.invalidate(path)
	if cache.rows == nil {
		cache.rows = make(map[string]*list.Element)
	}
	cache.rows[path] = cache.order.PushFront(playlistCoverEntry{path, src, cost})
	cache.bytes += cost
	for cache.order.Len() > maxPlaylistCoverRows || cache.bytes > maxPlaylistCoverBytes {
		cache.remove(cache.order.Back())
	}
}

func playlistCoverDimensions(width, height int) (int, int) {
	scale := math.Min(1, float64(maxPlaylistCoverSide)/float64(max(width, height)))
	scale = math.Min(scale, math.Sqrt(float64(maxPlaylistCoverPixels)/(float64(width)*float64(height))))
	return max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
}

func decodePlaylistCover(data []byte) (ui.ImageSource, int64) {
	if len(data) == 0 || len(data) > maxPlaylistCoverFile {
		return nil, 0
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	// Same header bound as decode(), plus positive dimensions and explicit
	// formats. Never allocate the original pixel buffer for oversized headers.
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 25_000_000 {
		return nil, 0
	}
	original, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || original.Bounds().Dx() != cfg.Width || original.Bounds().Dy() != cfg.Height {
		return nil, 0
	}
	w, h := playlistCoverDimensions(cfg.Width, cfg.Height)
	// Always create the compact RGBA destination so the source bitmap does
	// not retain a decoder's larger backing allocation.
	target := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(target, target.Bounds(), original, original.Bounds(), draw.Src, nil)
	return ui.NewBitmap(target), int64(len(target.Pix))
}
