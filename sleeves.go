package main

import (
	"context"
	"embed"
	"fmt"
	"github.com/egoist/mygo/ui"
	"hash/fnv"
)

//go:embed sleeves/*.jpg
var photos embed.FS
var stockIDs = [...]int{1039, 1018, 1015, 1043, 1016, 1022}

func slot(t track) int {
	h := fnv.New32a()
	fmt.Fprint(h, t.Artist, "\x00", t.Title)
	return int(h.Sum32() % uint32(len(stockIDs)))
}
func (a *app) sleeve(t track, online bool) ui.ImageSource {
	i := slot(t)
	if a.stock[i] == nil {
		files, _ := photos.ReadDir("sleeves")
		data, _ := photos.ReadFile("sleeves/" + files[i].Name())
		a.stock[i], a.stockTint[i] = artworkSample(data)
	}
	if !online || a.NoOnlineArt || a.artStopped || a.dir == "" {
		return a.stock[i]
	}
	if a.remoteStock[i] != nil {
		return a.remoteStock[i]
	}
	if !a.requested[i] {
		ctx, generation, fetch, dispatch, ok := a.onlineArtSession()
		if !ok {
			return a.stock[i]
		}
		a.requested[i] = true
		dir := a.dir
		go func() {
			src, color := stockPhotoSampleContext(ctx, dir, stockIDs[i], fetch)
			if src == nil || ctx.Err() != nil {
				return
			}
			dispatch(func() {
				if a.onlineArtCurrent(ctx, generation) {
					a.remoteStock[i], a.remoteTint[i] = src, color
					a.refresh()
				}
			})
		}()
	}
	return a.stock[i]
}
func stockPhoto(dir string, id int, fetch func(string) []byte) ui.ImageSource {
	src, _ := stockPhotoSample(dir, id, fetch)
	return src
}
func stockPhotoSample(dir string, id int, fetch func(string) []byte) (ui.ImageSource, ui.Color) {
	return stockPhotoSampleContext(context.Background(), dir, id, func(_ context.Context, u string) []byte { return fetch(u) })
}
func stockPhotoSampleContext(ctx context.Context, dir string, id int, fetch artFetcher) (ui.ImageSource, ui.Color) {
	if ctx.Err() != nil {
		return nil, ui.Transparent
	}
	file := fmt.Sprintf("picsum-%d.jpg", id)
	if b := readArtCache(ctx, dir, file); len(b) > 0 {
		if src, color := artworkSample(b); src != nil && ctx.Err() == nil {
			return src, color
		}
	}
	data := fetchOnlineArt(ctx, fetch, fmt.Sprintf("https://picsum.photos/id/%d/800/800", id))
	if ctx.Err() != nil {
		return nil, ui.Transparent
	}
	src, color := artworkSample(data)
	if src != nil && ctx.Err() == nil {
		_ = writeArtCache(ctx, dir, file, data)
	}
	if ctx.Err() != nil {
		return nil, ui.Transparent
	}
	return src, color
}
