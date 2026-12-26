package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func coverPNG37(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{40, 80, 120, 255}}, image.Point{}, draw.Src)
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestPlaylistCoverDecodeBounds37(t *testing.T) {
	for _, s := range []struct{ w, h int }{{32, 16}, {2400, 1200}, {1200, 2400}, {2000, 2000}, {8192, 1}, {1, 8192}} {
		data := coverPNG37(t, s.w, s.h)
		src, size := decodePlaylistCover(data)
		w, h := ui.ImageSize(src)
		wantW, wantH := playlistCoverDimensions(s.w, s.h)
		if src == nil || int(w) != wantW || int(h) != wantH || max(w, h) > maxPlaylistCoverSide || int(w*h) > maxPlaylistCoverPixels || size != int64(w*h*4) {
			t.Fatalf("%dx%d -> %.0fx%.0f, cost %d", s.w, s.h, w, h, size)
		}
	}
	var jpg bytes.Buffer
	if e := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 30, 50)), nil); e != nil {
		t.Fatal(e)
	}
	if src, size := decodePlaylistCover(jpg.Bytes()); src == nil || size != 30*50*4 {
		t.Fatal("JPEG support lost", src, size)
	}
	small := coverPNG37(t, 16, 16)
	huge := bytes.Clone(small)
	binary.BigEndian.PutUint32(huge[16:20], 9000)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	for _, b := range [][]byte{nil, []byte("not an image"), small[:len(small)-16], huge, bytes.Repeat([]byte{'x'}, maxPlaylistCoverFile+1)} {
		if src, size := decodePlaylistCover(b); src != nil || size != 0 {
			t.Fatal("unsafe image accepted", size)
		}
	}
}

func TestPlaylistCoverCacheLRUAndInvalidation37(t *testing.T) {
	root := t.TempDir()
	a := newApp("")
	s := screen{app: a}
	small := coverPNG37(t, 32, 16)
	first := filepath.Join(root, "first.png")
	if e := os.WriteFile(first, small, 0600); e != nil {
		t.Fatal(e)
	}
	initial := s.cover(first)
	if initial == nil || a.playlistCovers.bytes != 32*16*4 || s.cover(first) != initial {
		t.Fatal("initial image cache failure")
	}
	// Both blank/failed entries and good images are LRU-counted; a hot,
	// successful entry survives many different missing paths.
	for i := 0; i < 100; i++ {
		if s.cover(filepath.Join(root, fmt.Sprintf("missing-%d.png", i))) != nil {
			t.Fatal("absent cover")
		}
		if s.cover(first) != initial {
			t.Fatal("hot entry evicted")
		}
	}
	if len(a.playlistCovers.rows) != maxPlaylistCoverRows || a.playlistCovers.order.Len() != maxPlaylistCoverRows || a.playlistCovers.bytes != 32*16*4 {
		t.Fatal("negative entries bypassed cache bound")
	}
	// Replacing a bad file needs explicit invalidation when reselecting.
	repaired := filepath.Join(root, "repaired.png")
	if s.cover(repaired) != nil {
		t.Fatal("unexpected source")
	}
	if e := os.WriteFile(repaired, small, 0600); e != nil {
		t.Fatal(e)
	}
	if s.cover(repaired) != nil {
		t.Fatal("negative cache unexpectedly retried")
	}
	a.playlistCovers.invalidate(repaired)
	if s.cover(repaired) == nil {
		t.Fatal("explicit reselect not reloaded")
	}
	// Existing successful image is replaced on explicit reselect, too.
	if e := os.WriteFile(first, coverPNG37(t, 20, 20), 0600); e != nil {
		t.Fatal(e)
	}
	a.playlistCovers.invalidate(first)
	if w, h := ui.ImageSize(s.cover(first)); w != 20 || h != 20 {
		t.Fatal("cover not invalidated", w, h)
	}
}

func TestPlaylistCoverCachePixelEviction37(t *testing.T) {
	root := t.TempDir()
	a := newApp("")
	s := screen{app: a}
	data := coverPNG37(t, 1600, 1000)
	var paths []string
	for i := 0; i < 10; i++ {
		p := filepath.Join(root, fmt.Sprintf("cover-%d.png", i))
		if e := os.WriteFile(p, data, 0600); e != nil {
			t.Fatal(e)
		}
		paths = append(paths, p)
		if s.cover(p) == nil {
			t.Fatal("image load", p)
		}
		if a.playlistCovers.bytes > maxPlaylistCoverBytes || a.playlistCovers.order.Len() > maxPlaylistCoverRows {
			t.Fatal("cache bound exceeded", a.playlistCovers.bytes)
		}
	}
	// 6.4 MB RGBA each. At most seven can remain under 48 MiB.
	if a.playlistCovers.rows[paths[0]] != nil || a.playlistCovers.rows[paths[9]] == nil || len(a.playlistCovers.rows) != 7 || a.playlistCovers.bytes != 7*1600*1000*4 {
		t.Fatal("wrong LRU byte eviction", len(a.playlistCovers.rows), a.playlistCovers.bytes)
	}
	a.playlistCovers.invalidate(paths[9])
	if a.playlistCovers.bytes != 6*1600*1000*4 {
		t.Fatal("invalidation not accounting pixel cost")
	}
}
