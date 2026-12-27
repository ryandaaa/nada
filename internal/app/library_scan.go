package app

import (
	"github.com/dhowden/tag"
	"github.com/egoist/mygo/audio"
	"io"
	"nada/internal/media"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func readTrack(path string) (t track) {
	t.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	defer func() { recover() }()
	mp4Codec, err := media.ValidateAudioContainer(f)
	if err != nil {
		return
	}
	if m, e := tag.ReadFrom(f); e == nil {
		if m.Title() != "" {
			t.Title = m.Title()
		}
		t.Artist = m.Artist()
		t.Year = m.Year()
		t.Genre = m.Genre()
		t.Album = m.Album()
		t.AlbumArtist = m.AlbumArtist()
		t.Disc, _ = m.Disc()
		t.Number, _ = m.Track()
		t.Gain = media.ParseReplayGain(m.Raw())
	}
	if t.Artist == "" {
		if left, right, ok := strings.Cut(t.Title, " - "); ok {
			t.Artist = left
			t.Title = right
		}
	}
	f.Seek(0, 0)
	if decoder, format, e := audio.NewDecoder(f); e == nil {
		if closer, ok := decoder.(io.Closer); ok {
			defer closer.Close()
		}
		if decoder.SampleRate() <= 0 || decoder.Len() <= 0 || format == "mp4" && mp4Codec == "" {
			return
		}
		t.Length = time.Duration(float64(decoder.Len()) / float64(decoder.SampleRate()) * 1e9)
		codec := strings.ToUpper(format)
		if format == "mp4" {
			codec = mp4Codec
		} else if format == "vorbis" {
			codec = "OGG"
		}
		if info, err := f.Stat(); err == nil && t.Length > 0 {
			t.Quality = quality(codec, int(float64(info.Size())*.008/t.Length.Seconds()), decoder.SampleRate())
		}
	}
	return
}
func scan(root string) ([]string, map[string]track, error) {
	var paths []string
	songs := map[string]track{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			if path == root {
				return e
			}
			return nil
		}
		if d.Type().IsRegular() && musicFile(path) {
			track := readTrack(path)
			if publishableTrack(path, track) {
				paths = append(paths, path)
				songs[path] = track
			}
		}
		return nil
	})
	return paths, songs, err
}
func (a *app) refresh() {
	if a.win != nil {
		a.win.Invalidate()
	}
}
