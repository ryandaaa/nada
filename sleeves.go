package main

import (
	"embed"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"hash/fnv"
	"os"
	"path/filepath"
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
	if !online || a.NoOnlineArt || a.dir == "" {
		return a.stock[i]
	}
	if a.remoteStock[i] != nil {
		return a.remoteStock[i]
	}
	if !a.requested[i] {
		a.requested[i] = true
		dir := a.dir
		go func() {
			src, color := stockPhotoSample(dir, stockIDs[i], getArt)
			if src != nil {
				mygo.RunOnMain(func() { a.remoteStock[i], a.remoteTint[i] = src, color; a.refresh() })
			}
		}()
	}
	return a.stock[i]
}
func stockPhoto(dir string, id int, fetch func(string) []byte) ui.ImageSource {
	src, _ := stockPhotoSample(dir, id, fetch)
	return src
}
func stockPhotoSample(dir string, id int, fetch func(string) []byte) (ui.ImageSource, ui.Color) {
	file := filepath.Join(dir, "scenes", fmt.Sprintf("picsum-%d.jpg", id))
	if b, e := os.ReadFile(file); e == nil {
		if src, color := artworkSample(b); src != nil {
			return src, color
		}
	}
	data := fetch(fmt.Sprintf("https://picsum.photos/id/%d/800/800", id))
	src, color := artworkSample(data)
	if src != nil && os.MkdirAll(filepath.Dir(file), 0700) == nil {
		os.WriteFile(file, data, 0600)
	}
	return src, color
}
