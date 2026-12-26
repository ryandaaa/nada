package main

import (
	"encoding/json"
	"fmt"
	"github.com/dhowden/tag"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"math/rand/v2"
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
	Name, Cover string
	Songs       []string
	Offset      float64
}
type settings struct {
	playbackSettings
	Descriptions                map[string]string
	MetadataOverrides           map[string]metadataOverride
	DisableFolderWatch          bool
	ReplayGainMode              string
	Stats                       map[string]listenStat
	History                     []listenEvent
	QueueCleared                bool
	Zoom                        float32
	PanelWidth                  float32
	LastList                    string
	ThemeMode                   string
	CanvasMode                  string
	NoOnlineArt                 bool
	Root                        string
	Dark, Slim, Shuffle, Repeat bool
	Volume                      float64
	Likes                       map[string]bool
	Lists                       []playlist
	Recent, Queue               []string
	Last                        string
	Position                    time.Duration
}
type app struct {
	uiState
	lyrics      []line
	tint        ui.Color
	trackKey    string
	visibleKeys []string
	cached      bool
	tg          tgState
	source      string
	publish     func()
	immersive   bool
	artwork     ui.ImageSource
	lastSave    time.Time
	settings
	dir, page, query, msg, draft, pick string
	win                                *mygo.Window
	songs                              map[string]track
	paths                              []string
	list                               ui.ListState
	player                             *audio.Player
	file                               *os.File
	images                             map[string]ui.ImageSource
	generation                         int
	watcher                            *libraryWatcher
	scanning                           bool
}

func newApp(dir string) *app {
	a := &app{dir: dir, page: "Home", images: map[string]ui.ImageSource{}, songs: map[string]track{}}
	a.Volume = .72
	if dir != "" {
		data, e := os.ReadFile(filepath.Join(dir, "state.json"))
		if e == nil {
			if json.Unmarshal(data, &a.settings) != nil {
				a.msg = "Could not read settings"
				a.dir = ""
			}
		}
	}
	if a.Likes == nil {
		a.Likes = map[string]bool{}
	}
	a.queueEmpty = a.QueueCleared
	return a
}
func (a *app) save() {
	a.cached = false
	a.QueueCleared = a.queueEmpty
	if a.dir == "" {
		return
	}
	if a.player != nil {
		a.Position = a.player.Position()
	}
	data, err := json.MarshalIndent(a.settings, "", "  ")
	if err == nil {
		err = os.MkdirAll(a.dir, 0700)
	}
	tmp := filepath.Join(a.dir, "state.tmp")
	if err == nil {
		err = os.WriteFile(tmp, data, 0600)
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(a.dir, "state.json"))
	}
	if err != nil {
		a.msg = err.Error()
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
	if decoder, _, e := audio.NewDecoder(f); e == nil && decoder.SampleRate() > 0 && decoder.Len() > 0 {
		t.Length = time.Duration(float64(decoder.Len()) / float64(decoder.SampleRate()) * 1e9)
		if info, err := f.Stat(); err == nil && t.Length > 0 {
			t.Quality = quality(strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), ".")), int(float64(info.Size())*.008/t.Length.Seconds()), decoder.SampleRate())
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
		if d.Type().IsRegular() {
			switch strings.ToLower(filepath.Ext(path)) {
			case ".mp3", ".wav", ".ogg", ".flac":
				paths = append(paths, path)
				songs[path] = readTrack(path)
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
func (a *app) reload() {
	a.generation++
	a.scanning = true
	a.msg = ""
	if a.watcher == nil {
		a.watcher = newLibraryWatcher(libraryWatchInterval, func(result libraryWatchResult) {
			mygo.RunOnMain(func() { a.applyWatchResult(result) })
		})
	}
	a.watcher.submit(libraryWatchRequest{root: a.Root, generation: a.generation, watch: !a.DisableFolderWatch})
}
func (a *app) applyWatchResult(result libraryWatchResult) {
	if result.generation != a.generation || result.root != a.Root {
		return
	}
	a.scanning = false
	if result.err != nil {
		a.msg = "Music folder unavailable. Existing library retained."
		a.refresh()
		return
	}
	a.msg = ""
	a.paths = result.paths
	a.songs = result.songs
	a.applyMetadataOverrides()
	a.mergeTG()
	if _, ok := a.songs[a.Last]; !ok && !strings.HasPrefix(a.Last, "tg:") {
		a.close()
		a.Last = ""
		a.tint = ui.Transparent
		a.lyrics = nil
		a.Position = 0
		a.artwork = nil
	}
	if a.Last != "" && a.player == nil {
		path := a.Last
		if cached := a.tg.cache[a.Last]; cached != "" {
			path = cached
		}
		a.loadArt(path)
	}
	if slices.Contains(result.updated, a.Last) && a.player != nil {
		a.loadArt(a.Last)
	}
	if slices.Contains(result.updated, a.detailKey) {
		a.detailArt = nil
		if a.panel == "Track details" {
			a.inspectTrack(a.detailKey)
		}
	}
	a.Queue = slices.DeleteFunc(a.Queue, func(k string) bool { _, ok := a.songs[k]; return !ok && !strings.HasPrefix(k, "tg:") })
	a.save()
	a.refresh()
}
func (a *app) folder() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Music folder", Directory: true})
	if e != nil {
		a.msg = e.Error()
	} else if len(paths) > 0 {
		a.Root = paths[0]
		a.reload()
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
func (a *app) visible() []string {
	key := a.page + "\x00" + a.source + "\x00" + a.query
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
	if p := a.current(); p != nil {
		if !a.adding && len(p.Songs) > 0 {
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
	q := strings.ToLower(strings.TrimSpace(a.query))
	var out []string
	for _, k := range src {
		if p := a.current(); p != nil && a.adding && slices.Contains(p.Songs, k) {
			continue
		}
		t, ok := a.songs[k]
		if a.source == "Telegram" && !strings.HasPrefix(k, "tg:") || a.source == "Local" && strings.HasPrefix(k, "tg:") {
			continue
		}
		if !ok || a.page == "Liked Songs" && !a.Likes[k] {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(t.Title+" "+t.Artist+" "+t.Album), q) {
			out = append(out, k)
		}
	}
	if a.page == "Home" && len(out) == 0 && len(src) > 0 && len(a.paths) > 0 && q == "" {
		out = slices.Clone(a.paths)
	}
	a.sortTracks(out)
	return out
}
func (a *app) nav(page string) {
	if a.immersive {
		a.full(false)
	}
	a.tg.input = ""
	a.cached = false
	a.resetPage()
	a.page = page
	a.source = ""
	a.query = ""
	a.pick = ""
	a.msg = ""
	a.list = ui.ListState{}
}
func (a *app) like(k string) {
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
	if a.player != nil {
		a.player.Close()
		a.player = nil
		a.file = nil
	}
}
func (a *app) start(k string) {
	if _, ok := a.songs[k]; !ok {
		return
	}
	path := k
	a.tg.want = ""
	if id := a.tg.files[k]; id != 0 {
		path = a.tg.cache[k]
		if _, err := os.Stat(path); err != nil {
			a.tg.want = k
			a.msg = "Downloading from Telegram…"
			a.tg.client.request("downloadFile", k, object{"file_id": id, "priority": 16, "synchronous": true})
			return
		}
	}
	f, e := os.Open(path)
	if e != nil {
		a.msg = e.Error()
		return
	}
	p, e := audio.OpenStream(f)
	if e != nil {
		f.Close()
		a.msg = fmt.Sprintf("Could not play %s: %v", filepath.Base(k), e)
		return
	}
	a.close()
	a.player = p
	a.file = f
	a.Last = k
	a.eq = 0
	a.lineIndex = -1
	a.loadArt(path)
	a.msg = ""
	a.Recent = uniqueFront(k, a.Recent)
	a.Recent = a.Recent[:min(len(a.Recent), 80)]
	p.SetVolume(effectiveVolume(a.Volume, a.ReplayGainMode, a.songs[k].Gain)).SetLoop(a.Repeat && !a.sleepAtEnd)
	p.OnEnd(func() {
		mygo.RunOnMain(func() {
			if a.player == p {
				if !a.consumeSleepEnd() && !a.queueEmpty && a.tg.want == "" {
					a.step(1)
				}
				a.refresh()
			}
		})
	})
	a.applyPlaybackControls(p)
	p.Play()
	now := time.Now()
	a.recordStart(k, now)
	a.appendHistory(k, now)
	a.save()
}
func (a *app) play(k string) {
	a.queueEmpty = false
	a.Queue = slices.Clone(a.visible())
	a.start(k)
	a.show("Now playing")
}
func (a *app) step(delta int) {
	if len(a.Queue) > 0 && !slices.ContainsFunc(a.Queue, func(k string) bool { _, ok := a.songs[k]; return ok }) {
		a.Queue = nil
	}
	if len(a.Queue) == 0 {
		a.queueEmpty = false
		a.Queue = slices.Clone(a.visible())
	}
	n := len(a.Queue)
	if n == 0 {
		return
	}
	i := slices.Index(a.Queue, a.Last)
	if a.Shuffle && delta > 0 && n > 1 {
		i = (i + rand.IntN(n-1)) % n
	}
	for range n {
		i = (i + n + delta) % n
		if _, ok := a.songs[a.Queue[i]]; ok {
			a.start(a.Queue[i])
			return
		}
	}
}
func (a *app) toggle() {
	if a.tg.want != "" {
		a.tg.want = ""
		a.msg = ""
		return
	}
	if a.player == nil {
		if _, ok := a.songs[a.Last]; ok {
			pos := a.Position
			a.start(a.Last)
			if a.player != nil && pos < a.player.Duration() {
				a.player.Seek(pos)
				a.save()
			}
		} else {
			a.step(1)
		}
	} else if a.player.Playing() {
		a.player.Pause()
		a.save()
	} else {
		a.player.Play()
	}
}

func quality(codec string, kbps, hz int) [3]string {
	return [3]string{codec, strconv.Itoa(kbps) + " kbps", strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) + " kHz"}
}
