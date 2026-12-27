package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type line struct {
	at    time.Duration
	words string
}
type lyricDocument struct {
	Lines []line
	Timed bool
}

const maxLyricBytes = 1 << 20

// Parse only local or user-selected text. Metadata is not displayed as
// lyric lines. The file offset and user's separate delay add to timestamps.
func parseLyrics(data []byte, timed bool) lyricDocument {
	if len(data) == 0 || len(data) > maxLyricBytes || !utf8.Valid(data) {
		return lyricDocument{}
	}
	var doc lyricDocument
	var offset time.Duration
	for _, raw := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		row := strings.TrimSpace(raw)
		if !timed {
			if row != "" {
				doc.Lines = append(doc.Lines, line{words: row})
			}
			continue
		}
		var stamps []time.Duration
		for strings.HasPrefix(row, "[") {
			stamp, rest, ok := strings.Cut(row[1:], "]")
			if !ok {
				break
			}
			row = strings.TrimSpace(rest)
			if v, ok := strings.CutPrefix(strings.ToLower(stamp), "offset:"); ok {
				if n, e := strconv.ParseInt(strings.TrimSpace(v), 10, 32); e == nil {
					offset = time.Duration(max(int64(-600000), min(int64(600000), n))) * time.Millisecond
				}
				continue
			}
			mm, ss, ok := strings.Cut(stamp, ":")
			if !ok {
				continue
			}
			m, e := strconv.Atoi(mm)
			sec, err := strconv.ParseFloat(ss, 64)
			if e == nil && err == nil && m >= 0 && m < 10000 && sec >= 0 && sec < 60 {
				stamps = append(stamps, time.Duration(m)*time.Minute+time.Duration(sec*1e9))
			}
		}
		for _, at := range stamps {
			doc.Lines = append(doc.Lines, line{at: at, words: strings.TrimSpace(row)})
		}
	}
	if timed && len(doc.Lines) > 0 {
		doc.Timed = true
		for i := range doc.Lines {
			doc.Lines[i].at = max(0, doc.Lines[i].at+offset)
		}
		sort.SliceStable(doc.Lines, func(i, j int) bool { return doc.Lines[i].at < doc.Lines[j].at })
	}
	return doc
}
func readLyricsFile(path string) ([]byte, error) {
	data, err := readBoundedRegularFile(path, maxLyricBytes)
	if err != nil {
		return nil, fmt.Errorf("Choose a regular LRC or TXT file up to 1 MB: %w", err)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("Lyrics must be UTF-8.")
	}
	return data, nil
}
func readLyricDocument(path string) lyricDocument {
	data, e := readLyricsFile(path)
	if e != nil {
		return lyricDocument{}
	}
	return parseLyrics(data, strings.EqualFold(filepath.Ext(path), ".lrc"))
}
func sidecarLyrics(path string) lyricDocument {
	if path == "" || strings.HasPrefix(path, "tg:") {
		return lyricDocument{}
	}
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	if d := readLyricDocument(stem + ".lrc"); len(d.Lines) > 0 {
		return d
	}
	return readLyricDocument(stem + ".txt")
}
func lyrics(path string) []line { return sidecarLyrics(path).Lines }
func (a *app) loadLyrics(k, path string) {
	if a.lrclibOpen && a.lrclibScope.key != k {
		a.cancelLRCLIB()
	}
	doc := lyricDocument{}
	if name := a.LyricImports[k]; a.dir != "" && validLyricName(name) {
		imported := filepath.Join(a.dir, "lyrics", name)
		if b, e := readLyricsFile(imported); e == nil && fmt.Sprintf("%x%s", sha256.Sum256(b), filepath.Ext(name)) == name {
			doc = parseLyrics(b, filepath.Ext(name) == ".lrc")
		}
	}
	if len(doc.Lines) == 0 && !a.libraryRootUnavailable(k) {
		doc = sidecarLyrics(path)
	}
	a.lyricMessage = ""
	a.lyrics = doc.Lines
	a.lyricsTimed = doc.Timed
	a.lineIndex = -1
	a.lyricList = ui.ListState{}
	a.lyricManual = false
}
func validLyricName(name string) bool {
	ext := filepath.Ext(name)
	return (ext == ".lrc" || ext == ".txt") && len(name) == 64+len(ext) && strings.Trim(name[:64], "0123456789abcdef") == ""
}
func (a *app) lyricSourcePath(k string) string {
	if a.libraryRootUnavailable(k) {
		return ""
	}
	if p := a.cachedTrackPath(k); p != "" {
		return p
	}
	return k
}
func (a *app) importLyrics(k, path string) error {
	if _, ok := a.songs[k]; !ok {
		return errors.New("Choose a track first.")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".lrc" && ext != ".txt" {
		return errors.New("Choose an LRC or TXT file.")
	}
	data, err := readLyricsFile(path)
	if err != nil {
		return err
	}
	return a.importLyricData(k, data, ext)
}

// Both local-file import and explicitly selected online text use the same
// validated local content-addressed storage and state-save transaction.
func (a *app) importLyricData(k string, data []byte, ext string) error {
	if _, ok := a.songs[k]; !ok {
		return errors.New("Choose a track first.")
	}
	if ext != ".lrc" && ext != ".txt" {
		return errors.New("Choose an LRC or TXT file.")
	}
	var err error
	if doc := parseLyrics(data, ext == ".lrc"); len(doc.Lines) == 0 {
		return errors.New("No valid lyrics found in this file.")
	}
	if a.dir == "" {
		return errors.New("Nada’s local settings folder is unavailable.")
	}
	name := fmt.Sprintf("%x%s", sha256.Sum256(data), ext)
	dir := filepath.Join(a.dir, "lyrics")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".lyrics-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		existing, e := readLyricsFile(filepath.Join(dir, name))
		if e != nil || fmt.Sprintf("%x%s", sha256.Sum256(existing), ext) != name {
			return err
		}
	}
	if a.LyricImports == nil {
		a.LyricImports = map[string]string{}
	}
	previous, had := a.LyricImports[k]
	oldMsg := a.msg
	a.LyricImports[k] = name
	a.msg = ""
	a.saveSync()
	if a.msg != "" {
		e := errors.New(a.msg)
		if had {
			a.LyricImports[k] = previous
		} else {
			delete(a.LyricImports, k)
		}
		a.msg = oldMsg
		return e
	}
	a.msg = oldMsg
	if a.Last == k {
		a.loadLyrics(k, a.lyricSourcePath(k))
	}
	return nil
}
func (a *app) chooseLyrics(k string) {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Choose local lyrics", Filters: []mygo.FileFilter{{Name: "Lyrics", Extensions: []string{"lrc", "txt"}}}})
	if e != nil {
		a.lyricMessage = e.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	if e = a.importLyrics(k, paths[0]); e != nil {
		a.lyricMessage = e.Error()
	} else {
		a.lyricMessage = "Lyrics imported"
	}
}
func (a *app) removeLyricsOverride() {
	k := a.Last
	if a.LyricImports[k] == "" {
		return
	}
	previous, oldMsg := a.LyricImports[k], a.msg
	delete(a.LyricImports, k)
	a.msg = ""
	a.saveSync()
	if a.msg != "" {
		a.lyricMessage = a.msg
		a.LyricImports[k] = previous
		a.msg = oldMsg
		return
	}
	a.msg = oldMsg
	a.loadLyrics(k, a.lyricSourcePath(k))
	a.lyricMessage = ""
}
func (a *app) lyricDelay() time.Duration {
	return time.Duration(max(-30000, min(30000, a.LyricOffsets[a.Last]))) * time.Millisecond
}
func (a *app) adjustLyricDelay(ms int, reset bool) {
	if a.Last == "" {
		return
	}
	if a.LyricOffsets == nil {
		a.LyricOffsets = map[string]int{}
	}
	if reset {
		delete(a.LyricOffsets, a.Last)
	} else {
		a.LyricOffsets[a.Last] = max(-30000, min(30000, a.LyricOffsets[a.Last]+ms))
	}
	a.lineIndex = -1
	a.save()
}
func (a *app) activeLyric(pos time.Duration) int {
	if !a.lyricsTimed {
		return -1
	}
	return sort.Search(len(a.lyrics), func(j int) bool { return a.lyrics[j].at+a.lyricDelay() > pos }) - 1
}
func (a *app) lyricPosition(i int) time.Duration {
	if i < 0 || i >= len(a.lyrics) {
		return 0
	}
	return max(0, a.lyrics[i].at+a.lyricDelay())
}
func (a *app) seekTo(pos time.Duration) {
	if a.currentSpectrum != nil {
		a.spectrumSuppressUntil = time.Now().Add(150 * time.Millisecond)
	}
	a.syncGapless()
	a.cancelCrossfade()
	t, ok := a.songs[a.Last]
	if !ok {
		return
	}
	d := t.Length
	if a.player != nil {
		d = a.trackDuration()
	}
	if d > 0 {
		pos = max(0, min(d, pos))
	} else {
		pos = max(0, pos)
	}
	if a.player != nil {
		if a.abLoopState.activeFor(a.player) && !a.abLoopState.contains(a.player, pos) {
			a.clearABLoop()
		}
		if r := a.gaplessActive(); r != nil {
			// Avoid crossing into the next segment on a paused seek to
			// the end of this track; the natural boundary remains intact.
			if r.index+1 < len(r.keys) {
				pos = min(pos, max(0, d-time.Second/time.Duration(r.decoder.SampleRate())))
			}
			r.finished = false
			a.player.Seek(r.decoder.SegmentStart(r.index) + pos)
		} else {
			a.player.Seek(pos)
		}
	} else {
		a.Position = pos
	}
	a.saveTransport()
	if a.player != nil && a.mediaSeeked != nil {
		a.mediaSeeked(a.trackPosition())
	}
}
func (s screen) lines() {
	pos := s.Position
	if s.player != nil {
		pos = s.trackPosition()
	}
	i := s.activeLyric(pos)
	ui.Column(s.c).Gap(12).AlignItems(ui.Center).Children(func() {
		for j := i - 1; j <= i+1; j++ {
			v := ""
			if j >= 0 && j < len(s.lyrics) {
				v = s.lyrics[j].words
			}
			el := s.text(v).FontSize(17).TextColor(s.mut).Height(32)
			if j == i {
				el.Font("Onest Bold").TextColor(s.ink).FontSize(22)
			}
			if j >= 0 && j < len(s.lyrics) {
				el.Cursor(ui.CursorPointer).OnClick(func() { s.seekTo(s.lyricPosition(j)) })
			}
		}
	})
}
func (s screen) lyricView() {
	c := s.c
	if s.Last == "" {
		s.text("Play a track to view its lyrics.").TextColor(s.mut)
		return
	}
	if s.lrclibOpen && s.lrclibScopeValid() {
		s.lrclibView()
		return
	}
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		s.action("Find lyrics", s.openLRCLIB)
		s.action("Import lyrics", func() { s.chooseLyrics(s.Last) })
		if s.LyricImports[s.Last] != "" {
			s.action("Use sidecar", s.removeLyricsOverride)
		}
	})
	if s.lyricMessage != "" {
		s.text(s.lyricMessage).FontSize(12).TextColor(s.mut)
	}
	if len(s.lyrics) == 0 {
		s.text("No local lyrics for this track.").TextColor(s.mut)
		return
	}
	if s.lyricsTimed {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			s.option("Follow", !s.lyricManual, func() { s.lyricManual = !s.lyricManual; s.lineIndex = -1 })
			ui.Spacer(c)
			adjust := func(icon, label string, delta int) {
				b := ui.Row(c.Key(label)).Size(30, 34).Radius(8).Center().Label(label).Tooltip(label).Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.adjustLyricDelay(delta, false) })
				if b.Hovered() {
					b.Background(s.soft)
				}
				b.Children(func() { ui.Icon(c, symbols[icon]).Size(16, 16).TextColor(s.ink) })
			}
			adjust("Remove", "Advance lyrics 0.25 seconds", -250)
			s.text(fmt.Sprintf("%+.2fs", s.lyricDelay().Seconds())).FontSize(13).Label("Reset lyric delay").Tooltip("Reset lyric delay").Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.adjustLyricDelay(0, true) })
			adjust("Add", "Delay lyrics 0.25 seconds", 250)
		})
	}
	at := s.Position
	if s.player != nil {
		at = s.trackPosition()
	}
	i := s.activeLyric(at)
	if !s.lyricManual && i >= 0 && i != s.lineIndex {
		s.lineIndex = i
		s.lyricList.ScrollTo(i, ui.Center)
	}
	ui.List(c.Key("lyric:"+s.Last), &s.lyricList, len(s.lyrics), func(j int) {
		l := s.lyrics[j]
		b := ui.Text(c, l.words).Font("Onest Bold").FontSize(18).Padding(9, 0).TextColor(s.mut)
		if s.lyricsTimed {
			b.Cursor(ui.CursorPointer).Focusable().Label(fmt.Sprintf("Seek lyric %d", j+1)).OnClick(func() { s.seekTo(s.lyricPosition(j)) })
		}
		if j == i {
			b.TextColor(s.ink)
		}
	}).Grow(1).Basis(0).Scrollbars(false)
}
