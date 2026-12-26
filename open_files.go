package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const maxExplicitFiles = 256

type openedFiles struct {
	keys    []string
	tracks  map[string]track
	skipped int
}

func resolveAudioArgs(args []string, wd string) (files []string, folder string) {
	for _, input := range args[:min(len(args), maxExplicitFiles)] {
		path := input
		if !filepath.IsAbs(path) {
			path = filepath.Join(wd, path)
		}
		abs, e := filepath.Abs(path)
		if e != nil {
			continue
		}
		stat, e := os.Stat(abs)
		if e != nil {
			continue
		}
		if stat.IsDir() && folder == "" {
			folder = abs
			continue
		}
		if stat.Mode().IsRegular() && musicFile(abs) {
			files = append(files, abs)
		}
	}
	return uniqueQueueKeys(files), folder
}
func indexExplicitFiles(paths []string) openedFiles {
	result := openedFiles{tracks: map[string]track{}}
	unique := uniqueQueueKeys(paths)
	result.skipped = max(0, len(unique)-maxExplicitFiles)
	for _, k := range unique[:min(len(unique), maxExplicitFiles)] {
		st, e := os.Stat(k)
		if e != nil || !st.Mode().IsRegular() || !musicFile(k) {
			result.skipped++
			continue
		}
		t := readTrack(k)
		if t.Length <= 0 {
			result.skipped++
			continue
		}
		result.keys = append(result.keys, k)
		result.tracks[k] = t
	}
	return result
}
func (a *app) mergeExplicitFiles() {
	for k, t := range a.explicitTracks {
		if stat, err := os.Stat(k); err != nil || !stat.Mode().IsRegular() {
			delete(a.explicitTracks, k)
			continue
		}
		if _, ok := a.songs[k]; !ok {
			a.paths = append(a.paths, k)
			a.songs[k] = t
		}
	}
}
func withinRoot(root, path string) bool {
	if root == "" {
		return false
	}
	rel, e := filepath.Rel(root, path)
	return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func (a *app) applyOpenedFiles(result openedFiles, play bool) {
	if a.explicitTracks == nil {
		a.explicitTracks = map[string]track{}
	}
	for _, k := range result.keys {
		t := result.tracks[k]
		a.explicitTracks[k] = t
		if !slices.Contains(a.paths, k) {
			a.paths = append(a.paths, k)
		}
		a.setOriginalTrack(k, t)
		if !withinRoot(a.Root, k) && !slices.Contains(a.LooseFiles, k) && len(a.LooseFiles) < maxExplicitFiles {
			a.LooseFiles = append(a.LooseFiles, k)
		}
	}
	a.rememberLibrary(time.Now())
	a.invalidateCollections()
	a.save()
	if play && len(result.keys) > 0 {
		a.cancelCrossfade()
		a.resetQueue(result.keys, result.keys[0])
		a.start(result.keys[0])
		a.show("Now playing")
	}
	if len(result.keys) == 0 {
		a.msg = "No supported audio files could be opened."
	} else if result.skipped > 0 {
		a.msg = fmt.Sprintf("Opened %d tracks; %d skipped.", len(result.keys), result.skipped)
	}
	a.refresh()
}
func (a *app) openFiles(paths []string, play bool) {
	if len(paths) == 0 {
		return
	}
	if a.openingFiles || a.win == nil {
		combined := uniqueQueueKeys(append(a.pendingOpen, paths...))
		a.pendingOpen = slices.Clone(combined[:min(len(combined), maxExplicitFiles)])
		a.pendingOpenPlay = a.pendingOpenPlay || play
		return
	}
	a.openingFiles = true
	a.msg = "Reading selected audio files…"
	a.refresh()
	paths = slices.Clone(paths)
	go func() {
		result := indexExplicitFiles(paths)
		mygo.RunOnMain(func() { a.openingFiles = false; a.msg = ""; a.applyOpenedFiles(result, play); a.drainOpenFiles() })
	}()
}
func (a *app) restoreExplicitThenReload(initial []string) {
	saved := slices.Clone(a.LooseFiles)
	all := uniqueQueueKeys(append(slices.Clone(initial), saved...))
	if len(all) == 0 {
		a.reload()
		a.drainOpenFiles()
		return
	}
	a.openingFiles = true
	a.msg = "Reading selected audio files…"
	go func() {
		result := indexExplicitFiles(all)
		mygo.RunOnMain(func() {
			a.openingFiles = false
			a.msg = ""
			a.applyOpenedFiles(result, false)
			if len(initial) > 0 {
				present := slices.DeleteFunc(slices.Clone(initial), func(k string) bool { _, ok := a.songs[k]; return !ok })
				if len(present) > 0 {
					a.resetQueue(present, present[0])
					a.start(present[0])
					a.show("Now playing")
				}
			}
			a.reload()
			a.drainOpenFiles()
		})
	}()
}
func (a *app) chooseAudioFiles() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Open audio files", Multiple: true, Filters: []mygo.FileFilter{{Name: "Audio", Extensions: []string{"mp3", "flac", "ogg", "wav"}}}})
	if e != nil {
		a.msg = e.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	wd, _ := os.Getwd()
	files, _ := resolveAudioArgs(paths, wd)
	a.openFiles(files, true)
}

func (a *app) drainOpenFiles() {
	if len(a.pendingOpen) == 0 {
		return
	}
	p, play := a.pendingOpen, a.pendingOpenPlay
	a.pendingOpen = nil
	a.pendingOpenPlay = false
	a.openFiles(p, play)
}

func (a *app) cachedTrackPath(k string) string {
	if !strings.HasPrefix(k, "tg:") {
		return ""
	}
	if a.tg.accountID != 0 {
		return a.telegramCachedPath(k)
	}
	if a.tg.client == nil {
		return a.tg.cache[k]
	}
	return ""
}
