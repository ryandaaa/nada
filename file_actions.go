package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

func (a *app) trackFile(k string) (string, bool) {
	if _, ok := a.songs[k]; !ok || a.libraryRootUnavailable(k) {
		return "", false
	}
	path := k
	if strings.HasPrefix(k, "tg:") {
		path = a.cachedTrackPath(k)
	}
	if path == "" {
		return "", false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(abs)
	return abs, err == nil && st.Mode().IsRegular()
}
func (s screen) revealTrack(k string) {
	if path, ok := s.trackFile(k); ok {
		mygo.Shell.ShowItemInFolder(path)
	} else {
		s.notify("File is unavailable")
	}
}
func (s screen) copyTrackPath(k string) {
	if path, ok := s.trackFile(k); ok {
		mygo.Clipboard.WriteText(path)
		s.notify("File path copied")
	} else {
		s.notify("File is unavailable")
	}
}
func (s screen) copyTrackTitle(k string) {
	if t, ok := s.songs[k]; ok {
		title := t.Title
		if t.Artist != "" {
			title = t.Artist + " - " + title
		}
		mygo.Clipboard.WriteText(title)
		s.notify("Track name copied")
	}
}
