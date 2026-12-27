package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
)

func (a *app) reload()                   { a.reloadWithCache(false) }
func (a *app) coldReload()               { a.reloadWithCache(true) }
func (a *app) reloadWithCache(cold bool) { a.reloadLibraryRoots(cold, nil) }
func (a *app) reloadLibraryRoots(cold bool, rebind map[string]libraryRootIdentity) {
	a.invalidateHealth()
	// Wait for the scan before deciding whether an open gapless stream is
	// affected; reopening an unverified mountpoint would be unsafe.
	a.cancelCrossfade()
	a.generation++
	a.scanning = true
	a.msg = ""
	if a.watcher == nil {
		a.watcher = newLibraryWatcher(libraryWatchInterval, func(result libraryWatchResult) {
			mygo.RunOnMain(func() { a.applyWatchResult(result) })
		})
	}
	roots := a.activeLibraryRoots()
	var protect []string
	for _, root := range roots {
		if withinRoot(root, a.Last) || slices.ContainsFunc(a.Queue, func(k string) bool { return withinRoot(root, k) }) {
			protect = append(protect, root)
		}
	}
	a.watcher.submit(libraryWatchRequest{root: a.Root, roots: roots, protect: protect, rebind: rebind, generation: a.generation, watch: !a.DisableFolderWatch, cacheDir: a.dir, cold: cold})
}
func (a *app) applyWatchResult(result libraryWatchResult) {
	if result.generation != a.generation || result.root != a.Root ||
		(result.rootStatuses != nil && !slices.Equal(result.roots, a.activeLibraryRoots())) {
		return
	}
	a.scanning = false
	if result.err != nil && result.rootStatuses == nil {
		// Compatibility with a direct single-root error result.
		a.msg = "Music folder unavailable. Existing library retained."
		a.refresh()
		return
	}
	a.cancelCrossfade()
	a.msg = ""
	wasOffline := a.libraryRootUnavailable(a.Last)
	statusChanged := result.rootStatuses != nil && !slices.Equal(a.libraryRootStatuses, result.rootStatuses)
	if result.rootStatuses != nil {
		a.libraryRootStatuses = slices.Clone(result.rootStatuses)
	}
	if a.player != nil && statusChanged {
		if a.libraryRootUnavailable(a.Last) {
			// An already-open stream may finish, but repeat/AB loops must
			// not indefinitely replay a now unavailable source.
			a.player.SetLoop(false)
			a.abLoopState = abLoopState{}
		} else if wasOffline {
			a.player.SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
		}
	}
	if r := a.gaplessActive(); r != nil && slices.ContainsFunc(r.keys, func(k string) bool {
		return a.libraryRootUnavailable(k) || slices.Contains(result.updated, k) || slices.Contains(result.removed, k)
	}) {
		if a.libraryRootUnavailable(a.Last) || slices.Contains(result.removed, a.Last) {
			// Never reopen a retargeted or missing volume. Preserve resume
			// position; a later available-root scan makes it playable again.
			a.syncGapless()
			pos := a.trackPosition()
			a.close()
			a.Position = pos
		} else {
			a.detachGapless()
		}
	}
	if result.changed() || statusChanged {
		a.invalidateHealth()
	}
	a.invalidateWaveformTracks(result.updated, result.removed)
	a.paths = result.paths
	a.songs = result.songs
	a.unsupportedAudio = result.unsupported
	a.scanDiagnostics = result.diagnostics
	a.scanDiagnostics.Items = slices.Clone(result.diagnostics.Items)
	a.scanDiagnostics.UnavailableRoots = slices.Clone(result.diagnostics.UnavailableRoots)
	a.mergeExplicitFiles(result)
	a.applyMetadataOverrides()
	a.mergeTG()
	if _, ok := a.songs[a.Last]; !ok && !strings.HasPrefix(a.Last, "tg:") && !a.libraryRootUnavailable(a.Last) {
		a.close()
		a.Last = ""
		a.tint = ui.Transparent
		a.lyrics = nil
		a.Position = 0
		a.artwork = nil
	}
	if a.Last != "" && a.player == nil && !a.libraryRootUnavailable(a.Last) {
		path := a.Last
		if cached := a.cachedTrackPath(a.Last); cached != "" {
			path = cached
		}
		a.loadArt(path)
	}
	if slices.Contains(result.updated, a.Last) && a.player != nil && !a.libraryRootUnavailable(a.Last) {
		a.loadArt(a.Last)
	}
	if slices.Contains(result.updated, a.detailKey) && !a.libraryRootUnavailable(a.detailKey) {
		a.detailArt = nil
		if a.panel == "Track details" {
			a.inspectTrack(a.detailKey)
		}
	}
	a.Queue = slices.DeleteFunc(a.Queue, func(k string) bool {
		_, ok := a.songs[k]
		return !ok && !strings.HasPrefix(k, "tg:") && !a.libraryRootUnavailable(k)
	})
	a.syncShuffleOrder()
	offline := 0
	for _, status := range a.libraryRootStatuses {
		if !status.Available {
			offline++
		}
	}
	if offline > 0 && a.msg == "" {
		a.msg = fmt.Sprintf("%d of %d music folders unavailable. Cached metadata and playback references retained.", offline, len(a.libraryRootStatuses))
	}
	a.save()
	a.refresh()
}
