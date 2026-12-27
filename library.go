package main

import (
	"fmt"
	"github.com/dhowden/tag"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type track struct {
	AlbumArtist          string
	Disc, Number         int
	Gain                 ReplayGain
	Genre                string
	Year                 int
	Quality              [3]string
	Title, Artist, Album string
	Length               time.Duration
}
type playlist struct {
	SmartQuery  string `json:",omitempty"`
	Name, Cover string
	Songs       []string
	Offset      float64
}
type settings struct {
	CueMarkers map[string]cueTrackMarkers `json:",omitempty"`
	spectrumSettings
	equalizerSettings
	crossfadeSettings
	gaplessSettings
	RepeatMode   string
	ShuffleOrder []string
	playbackSettings
	Descriptions                map[string]string
	MetadataOverrides           map[string]metadataOverride
	DisableFolderWatch          bool
	ReplayGainMode              string
	Stats                       map[string]listenStat
	History                     []listenEvent
	LyricImports                map[string]string
	LyricOffsets                map[string]int
	QueueCleared                bool
	LooseFiles                  []string
	Zoom                        float32
	PanelWidth                  float32
	LastList                    string
	ThemeMode                   string
	CanvasMode                  string
	NoOnlineArt                 bool
	Root                        string
	AdditionalRoots             []string `json:",omitempty"`
	Dark, Slim, Shuffle, Repeat bool
	Volume                      float64
	Likes                       map[string]bool
	Lists                       []playlist
	Recent, Queue               []string
	Last                        string
	Position                    time.Duration
}
type app struct {
	lrclibState
	playlistToolsState
	cueMarkerState
	telegramExportState
	miniPlayerState
	spectrumPlaybackState
	smartPlaylistState
	abLoopState
	appStateWriter
	queueViewCache
	searchEpoch uint64
	statsEpoch  uint64
	libraryHealthState
	artworkLoader
	stateStore stateStore
	audioEQ    *equalizerControl
	crossfadeState
	gapless         *gaplessPlayback
	queueEpoch      uint64
	pendingPlayback *playbackIntent
	uiState
	lyrics       []line
	lyricsTimed  bool
	lyricManual  bool
	lyricMessage string
	tint         ui.Color
	trackKey     visibleTrackKey
	visibleKeys  []string
	cached       bool
	tg           tgState
	source       string
	publish      func()
	mediaSeeked  func(time.Duration)
	immersive    bool
	artwork      ui.ImageSource
	lastSave     time.Time
	settings
	dir, page, query, msg, draft, pick string
	win                                *mygo.Window
	songs                              map[string]track
	paths                              []string
	list                               ui.ListState
	player                             *audio.Player
	file                               *os.File
	playerSource                       os.FileInfo // identity captured from the actual stream descriptor
	playlistCovers                     playlistCoverCache
	generation                         int
	watcher                            *libraryWatcher
	explicitTracks                     map[string]track
	explicitTrackInfo                  map[string]os.FileInfo
	openingFiles                       bool
	pendingOpen                        []string
	pendingOpenPlay                    bool
	scanning                           bool
	unsupportedAudio                   int
	scanDiagnostics                    libraryScanDiagnostics
	libraryRootStatuses                []libraryRootStatus
}

func newApp(dir string) *app {
	a := &app{dir: dir, page: "Home", songs: map[string]track{}}
	a.Volume = .72
	a.NoOnlineArt = true
	a.settings, a.stateStore = loadStateStore(dir, a.settings)
	a.normalizeLibraryRootSettings()
	if a.GaplessEnabled {
		a.CrossfadeSeconds = 0
	}
	if a.stateStore.warning != "" {
		a.msg = a.stateStore.warning
	}

	if a.Likes == nil {
		a.Likes = map[string]bool{}
	}
	a.queueEmpty = a.QueueCleared
	a.syncShuffleOrder()
	return a
}
func (a *app) save() {
	a.prepareFullStateSave()
	if a.dir == "" {
		return
	}
	if w := a.ensureStateWriter(); w != nil {
		a.stateWriterLast, a.stateWriterLastKnown = a.Last, true
		a.noteStateWrite(w.submitFull(a.settings))
		return
	}
	a.saveFullDirect()
}
func (a *app) saveTransport() {
	if a.dir == "" {
		return
	}
	if a.player != nil {
		a.syncGapless()
		a.Position = a.trackPosition()
	}
	if w := a.ensureStateWriter(); w != nil {
		if !a.stateWriterLastKnown || a.stateWriterLast != a.Last {
			// New identities need a full generation before applying
			// relative transport checkpoints.
			cached := a.cached
			a.save()
			a.cached = cached
			return
		}
		a.noteStateWrite(w.submitTransport(a.Last, a.Position, a.Volume))
		return
	}
	if !a.stateStore.transportReady(a.Last) {
		cached := a.cached
		a.save()
		a.cached = cached
		return
	}
	if err := a.stateStore.saveTransport(a.dir, a.Last, a.Position, a.Volume); err != nil {
		a.msg = err.Error()
		a.stateWriteError = a.msg
	} else {
		a.stateWriteError = ""
	}
}
func readTrack(path string) (t track) {
	t.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	f, e := os.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	defer func() { recover() }()
	mp4Codec, err := validateAudioContainer(f)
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
		t.Gain = parseReplayGain(m.Raw())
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
func (a *app) folder() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Add music folder", Directory: true})
	if e != nil {
		a.msg = e.Error()
	} else if len(paths) > 0 {
		if err := a.addLibraryRoot(paths[0]); err != nil {
			a.msg = err.Error()
		}
	}
}
func (a *app) current() *playlist {
	for i := range a.Lists {
		if a.page == "list:"+a.Lists[i].Name {
			return &a.Lists[i]
		}
	}
	return nil
}

type visibleTrackKey struct {
	page, source, query, sort string
	adding, reverse           bool
	statsEpoch                uint64
}

func (a *app) visible() []string {
	key := visibleTrackKey{page: a.page, source: a.source, query: a.query, sort: a.sortBy, adding: a.adding, reverse: a.reverse, statsEpoch: a.statsEpoch}
	if a.cached && key == a.trackKey {
		return a.visibleKeys
	}
	a.visibleKeys = a.filter()
	a.trackKey = key
	a.cached = true
	return a.visibleKeys
}
func (a *app) filter() []string {
	src := a.paths
	p := a.current()
	if p != nil {
		if p.SmartQuery != "" {
			src, _ = a.smartPlaylistMatches(p.SmartQuery)
		} else if !a.adding && len(p.Songs) > 0 {
			src = p.Songs
		}
	} else if strings.HasPrefix(a.page, collectionsPrefix) {
		src = a.collectionTracks(a.page)
	} else if strings.HasPrefix(a.page, "smart:") {
		src = a.smartTracks(a.page)
	} else if a.page == "Queue" {
		src = a.Queue
	} else if a.page == "Home" && a.query != "" {
		src = a.paths
	} else if a.page == "Home" && len(a.Recent) > 0 {
		src = a.Recent
	}
	q := compileLibrarySearch(a.query)
	if q.invalid != "" {
		return nil
	}
	var members map[string]bool
	if p != nil && p.SmartQuery == "" && a.adding && len(p.Songs) > 0 {
		members = make(map[string]bool, len(p.Songs))
		for _, k := range p.Songs {
			members[k] = true
		}
	}
	match := func(keys []string) []string {
		capacity := len(keys)
		if !q.empty() || a.source != "" || a.page == "Liked Songs" || members != nil {
			capacity = min(capacity, 256)
		}
		out := make([]string, 0, capacity)
		for _, k := range keys {
			if members[k] {
				continue
			}
			t, ok := a.songs[k]
			if a.source == "Telegram" && !strings.HasPrefix(k, "tg:") || a.source == "Local" && strings.HasPrefix(k, "tg:") {
				continue
			}
			if !ok || a.page == "Liked Songs" && !a.Likes[k] {
				continue
			}
			if q.matchesAppTrack(a, t, k) {
				out = append(out, k)
			}
		}
		return out
	}
	out := match(src)
	if a.page == "Home" && len(out) == 0 && len(a.Recent) > 0 && len(a.paths) > 0 && q.empty() {
		out = match(a.paths)
	}
	a.sortTracks(out)
	return out
}
func (a *app) nav(page string) {
	a.rememberViewSort(a.page)
	if a.mini {
		a.exitMini()
	}
	if page != telegramCachePage {
		a.cancelTelegramCacheReview()
		a.tg.cacheConfirmKey = ""
	}
	a.smartDraftRule = ""
	a.smartRuleEditing = false
	if page != libraryHealthPage {
		a.cancelHealthScan()
	}
	if a.immersive {
		a.full(false)
	}
	a.tg.input = ""
	if page != "Telegram" {
		a.tg.removeSourceConfirm = 0
		a.clearTelegramSetupDraft()
	}
	a.cached = false
	a.resetPage()
	a.page = page
	a.restoreViewSort(page)
	a.source = ""
	a.query = ""
	a.pick = ""
	a.msg = ""
	a.list = ui.ListState{}
}
func (a *app) like(k string) {
	a.searchEpoch++
	a.collectionsSearchKind = ""
	a.pop = k
	a.popAt = time.Now()
	if a.Likes[k] {
		delete(a.Likes, k)
	} else {
		a.Likes[k] = true
	}
	a.save()
}
func uniqueFront(k string, keys []string) []string {
	return append([]string{k}, slices.DeleteFunc(keys, func(v string) bool { return v == k })...)
}
func (a *app) close() {
	a.cancelMusicBrainz()
	a.cancelLRCLIB()
	a.abLoopState = abLoopState{}
	a.currentSpectrum = nil
	a.syncGapless()
	a.stopGaplessWatch()
	a.gapless = nil
	a.cancelTelegramPlayback()
	a.cancelCrossfade()
	a.stopCrossfadeWatch()
	if a.player != nil {
		a.player.Close()
		a.player = nil
		a.file = nil
	}
	a.playerSource = nil
}
func (a *app) start(k string) bool {
	a.cancelCrossfade()
	if a.libraryRootUnavailable(k) {
		a.pendingPlayback = nil
		a.msg = "Music folder unavailable. Reconnect it before playing this track."
		return false
	}
	if _, ok := a.songs[k]; !ok {
		return false
	}
	ticket, ticketErr := a.libraryPlaybackTicket(k)
	if ticketErr != nil {
		a.pendingPlayback = nil
		a.msg = ticketErr.Error()
		return false
	}
	intent := a.pendingPlayback
	if intent != nil && intent.key != k {
		intent = nil
	}
	a.cancelTelegramPlayback()
	a.pendingPlayback = intent
	path := k
	if j := a.tg.cacheRemove; j != nil && !strings.HasPrefix(k, "tg:") && sameCachePath(k, j.path) {
		a.pendingPlayback = nil
		a.msg = "Wait for the selected local cache removal to finish."
		return false
	}
	if strings.HasPrefix(k, "tg:") {
		var ready bool
		path, ready = a.telegramPlaybackPath(k)
		if !ready {
			accepted := a.tg.want == k
			if !accepted {
				a.pendingPlayback = nil
			}
			return accepted
		}
	}
	run := a.openGaplessPlayback(k, intent)
	var p *audio.Player
	var tap *spectrumTap
	var source os.FileInfo
	var e error
	if run != nil {
		p, tap = run.player, run.tap
		source = run.decoder.SegmentFileInfo(0)
		// All preopened segments were checked around their decoder opens.
		// Check the first again before taking ownership of the new player.
		if e = ticket.verify(); e != nil {
			p.Close()
		}
	} else {
		p, tap, e = openRootCheckedPlayer(ticket, path, a.equalizerControl(), a.spectrumControl(), &source)
	}
	if e != nil {
		a.pendingPlayback = nil
		a.msg = fmt.Sprintf("Could not play %s: %v", filepath.Base(k), e)
		return false
	}
	// Closing the old stream will clear pending remote requests. Preserve
	// the validated intent in a local value, then atomically commit it.
	a.close()
	a.pendingPlayback = nil
	if intent != nil && intent.key == k {
		if intent.replaceQueue {
			a.resetQueue(intent.keys, k)
		}
		duration := p.Duration()
		if run != nil {
			duration = run.decoder.SegmentDuration(0)
		}
		if intent.resume > 0 && intent.resume < duration {
			p.Seek(intent.resume)
		}
	}
	p.SetVolume(a.playVolume(k)).SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
	a.applyPlaybackControls(p)
	a.gapless = run
	a.currentSpectrum = tap
	a.adoptPlayer(k, path, p, source)
	p.Play()
	a.gaplessWatch()
	a.crossfadeWatch()
	a.save()
	return true
}

// Adoption is shared by normal start and actual crossfade promotion. The
// stream owns its file; do not seek, start or change volume here.
func (a *app) adoptPlayer(k, path string, p *audio.Player, source ...os.FileInfo) {
	a.player = p
	a.file = nil
	a.playerSource = nil
	if len(source) > 0 {
		a.playerSource = source[0]
	}
	a.Last = k
	a.eq = 0
	a.lineIndex = -1
	a.loadArt(path)
	a.msg = ""
	a.Recent = uniqueFront(k, a.Recent)
	a.Recent = a.Recent[:min(len(a.Recent), 80)]
	a.bindPlayerEnd(p)
	now := time.Now()
	a.recordStart(k, now)
	a.appendHistory(k, now)
}

func (a *app) bindPlayerEnd(p *audio.Player) {
	p.OnEnd(func() { mygo.RunOnMain(func() { a.handlePlayerEnd(p) }) })
}

func (a *app) handlePlayerEnd(p *audio.Player) {
	if a.player != p || p.Playing() {
		return
	}
	if a.abLoopState.activeFor(p) {
		a.abLoopState = abLoopState{}
		a.msg = "A–B loop stopped before completing the range."
		a.saveTransport()
		a.refresh()
		return
	}
	if r := a.gaplessActive(); r != nil {
		a.stopGaplessWatch()
		a.syncGapless()
		if r.decoder.Failed() {
			pos := a.trackPosition()
			a.close()
			a.Position = pos
			a.msg = "Lossless transition stopped: invalid audio data."
			a.save()
			a.refresh()
			return
		}
		r.finished = true
	}
	if a.crossfadeEnded(p) {
		a.refresh()
		return
	}
	if !a.consumeSleepEnd() {
		if k, ok := a.nextQueueKey(1, true); ok && !a.tg.playbackPending() {
			a.start(k)
		} else {
			a.save()
		}
	}
	a.refresh()
}
func (a *app) play(k string) { a.playCollection(a.visible(), k) }
func (a *app) step(delta int) {
	a.syncGapless()
	a.cancelTelegramPlayback()
	a.cancelCrossfade()
	pos := a.Position
	if a.player != nil {
		pos = a.trackPosition()
	}
	if delta < 0 && pos > 3*time.Second {
		a.seekTo(0)
		return
	}
	if len(a.Queue) == 0 && !a.queueEmpty {
		keys := a.visible()
		if delta > 0 {
			for _, k := range keys {
				if a.queueTrackAvailable(k) {
					a.playCollection(keys, k)
					return
				}
			}
			if len(keys) > 0 {
				a.msg = "No available tracks. Reconnect the music folder."
			}
		}
		return
	}
	if k, ok := a.nextQueueKey(delta, false); ok {
		a.start(k)
	}
}
func (a *app) changeShuffle() {
	a.cancelCrossfade()
	a.setShuffle(!a.Shuffle)
	a.save()
	a.crossfadeWatch()
}
func (a *app) changeRepeat() {
	a.cancelCrossfade()
	a.cycleRepeatMode()
	if a.player != nil {
		a.player.SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
	}
	a.save()
	a.crossfadeWatch()
}
func (a *app) toggle() {
	a.syncGapless()
	a.cancelCrossfade()
	if a.tg.playbackPending() {
		a.cancelTelegramPlayback()
		a.msg = ""
		if a.player == nil || !a.player.Playing() {
			return
		}
	}
	if a.player == nil {
		if a.libraryRootUnavailable(a.Last) {
			a.msg = "Reconnect the music folder before resuming this track."
			return
		}
		if _, ok := a.songs[a.Last]; ok {
			a.resumeSaved(a.Last, a.Position)
		} else {
			a.step(1)
		}
	} else if a.player.Playing() {
		a.player.Pause()
		a.stopGaplessWatch()
		a.stopCrossfadeWatch()
		a.saveTransport()
	} else {
		if r := a.gaplessActive(); r != nil && (r.finished || a.player.Position() >= a.player.Duration()) {
			a.start(a.Last)
			return
		}
		a.player.Play()
		a.gaplessWatch()
		a.crossfadeWatch()
	}
}
func quality(codec string, kbps, hz int) [3]string {
	return [3]string{codec, strconv.Itoa(kbps) + " kbps", strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) + " kHz"}
}
