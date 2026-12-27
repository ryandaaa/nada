package app

import (
	"fmt"
	"nada/internal/localfile"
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
	infos   map[string]os.FileInfo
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
	result := openedFiles{tracks: map[string]track{}, infos: map[string]os.FileInfo{}}
	unique := uniqueQueueKeys(paths)
	result.skipped = max(0, len(unique)-maxExplicitFiles)
	for _, k := range unique[:min(len(unique), maxExplicitFiles)] {
		st, e := os.Stat(k)
		if e != nil || !st.Mode().IsRegular() || !musicFile(k) {
			result.skipped++
			continue
		}
		t := readTrack(k)
		after, err := os.Stat(k)
		if t.Length <= 0 || err != nil || !localfile.SameTrackFile(st, after) {
			result.skipped++
			continue
		}
		result.keys = append(result.keys, k)
		result.tracks[k] = t
		result.infos[k] = after
	}
	return result
}
func (a *app) forgetExplicitTrack(key string) {
	delete(a.explicitTracks, key)
	delete(a.explicitTrackInfo, key)
}
func (a *app) mergeExplicitFiles(result libraryWatchResult) {
	if len(a.explicitTracks) > 0 && a.explicitTrackInfo == nil {
		a.explicitTrackInfo = map[string]os.FileInfo{}
	}
	for k, t := range a.explicitTracks {
		watched := a.libraryRootForPath(k) != ""
		if watched && a.libraryRootUnavailable(k) {
			// Never stat a retargeted/unavailable configured location.
			continue
		}
		if watched && result.lookupLocal != nil {
			row, scanned := result.lookupLocal(k)
			if scanned && publishableTrack(k, row.track) {
				// Use fresh scan metadata, including for any separately
				// retained loose reference to this file.
				a.explicitTracks[k] = row.track
				a.explicitTrackInfo[k] = row.info
				continue
			}
			info, err := os.Stat(k)
			if err != nil || !info.Mode().IsRegular() || !localfile.SameTrackFile(a.explicitTrackInfo[k], info) ||
				(scanned && (row.info == nil || localfile.SameTrackFile(row.info, info))) {
				// Known rejected version, missing file, or stale explicit
				// metadata. Never reinsert it as a playable library row.
				a.forgetExplicitTrack(k)
				continue
			}
			// The file currently matches a successful explicit decoder
			// open, not the rejected version observed by the watcher (or
			// it was created after the walk). Preserve this newer valid
			// selection until the next complete scan catches up.
		} else if stat, err := os.Stat(k); err != nil || !stat.Mode().IsRegular() {
			a.forgetExplicitTrack(k)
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
	if len(result.keys) > 0 {
		a.invalidateHealth()
	}
	if a.explicitTracks == nil {
		a.explicitTracks = map[string]track{}
	}
	if a.explicitTrackInfo == nil {
		a.explicitTrackInfo = map[string]os.FileInfo{}
	}
	for _, k := range result.keys {
		t := result.tracks[k]
		a.explicitTracks[k] = t
		a.explicitTrackInfo[k] = result.infos[k]
		if !slices.Contains(a.paths, k) {
			a.paths = append(a.paths, k)
		}
		a.setOriginalTrack(k, t)
		if a.libraryRootForPath(k) == "" && !slices.Contains(a.LooseFiles, k) && len(a.LooseFiles) < maxExplicitFiles {
			a.LooseFiles = append(a.LooseFiles, k)
		}
	}
	a.rememberLibrary(time.Now())
	a.invalidateCollections()
	a.save()
	if play && len(result.keys) > 0 {
		a.playCollection(result.keys, result.keys[0])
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
		a.coldReload()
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
					a.playCollection(present, present[0])
				}
			}
			a.coldReload()
			a.drainOpenFiles()
		})
	}()
}
func (a *app) chooseAudioFiles() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Open audio files", Multiple: true, Filters: []mygo.FileFilter{{Name: "Audio", Extensions: []string{"mp3", "flac", "ogg", "wav", "aif", "aiff", "aifc", "m4a"}}}})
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

// Native file drops import explicitly selected audio without interrupting
// current playback. Dropping a directory never silently changes the
// selected music root.
func (a *app) dropAudioFiles(paths []string, wd string) {
	files, folder := resolveAudioArgs(paths, wd)
	if len(files) == 0 {
		if folder != "" {
			a.msg = "Choose a music folder from Library settings."
		} else {
			a.msg = "No supported audio files in this drop."
		}
		a.refresh()
		return
	}
	a.openFiles(files, false)
	a.notice = "Importing dropped audio"
	a.until = time.Now().Add(2200 * time.Millisecond)
	a.refresh()
}
