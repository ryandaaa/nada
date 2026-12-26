package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const (
	cueMaxPerTrack         = 16
	cueMaxTracks           = 1024
	cueMaxTotal            = 8192
	cueMaxDurationMS int64 = 24 * 60 * 60 * 1000
	cueMaxLabelBytes       = 128
)

type cueMarker struct {
	ID    int    `json:"id"`
	AtMS  int64  `json:"atMs"`
	Label string `json:"label"`
}
type cueTrackMarkers struct {
	Size       int64       `json:"size"`
	Modified   int64       `json:"modified"`
	DurationMS int64       `json:"durationMs"`
	Markers    []cueMarker `json:"markers"`
}
type cueMarkerState struct {
	cueOpenKey      string
	cueEditingID    int
	cueEditLabel    string
	cueMessage      string
	cueConfirmClear bool
	cueValidation   cueValidationCache
}
type cueValidationCache struct {
	key                        string
	at                         time.Time
	size, modified, durationMS int64
	epoch                      uint64
	message                    string
}

func cloneCueMarkers(in map[string]cueTrackMarkers) map[string]cueTrackMarkers {
	out := maps.Clone(in)
	for key, v := range out {
		v.Markers = slices.Clone(v.Markers)
		out[key] = v
	}
	return out
}
func cueLocalKey(k string) bool {
	return k != "" && len(k) <= 16384 && utf8.ValidString(k) && filepath.IsAbs(k) && !uncPath(k) && !strings.ContainsRune(k, 0) && !strings.HasPrefix(k, "tg:") && musicFile(k)
}
func validCueLabel(label string) bool {
	return label != "" && len(label) <= cueMaxLabelBytes && utf8.ValidString(label) && strings.TrimSpace(label) == label && strings.IndexFunc(label, unicode.IsControl) < 0
}
func cueDefaultLabel(id int) string { return fmt.Sprintf("Marker %d", id) }
func validCueSet(v cueTrackMarkers) bool {
	if v.Size <= 0 || v.DurationMS <= 0 || v.DurationMS > cueMaxDurationMS || len(v.Markers) == 0 || len(v.Markers) > cueMaxPerTrack {
		return false
	}
	seen := map[int]bool{}
	positions := map[int64]bool{}
	last := int64(-1)
	for _, m := range v.Markers {
		if m.ID < 1 || m.ID > cueMaxPerTrack || seen[m.ID] || m.AtMS < 0 || m.AtMS >= v.DurationMS || positions[m.AtMS] || m.AtMS < last || !validCueLabel(m.Label) {
			return false
		}
		seen[m.ID], positions[m.AtMS], last = true, true, m.AtMS
	}
	return true
}
func validCueStore(v map[string]cueTrackMarkers) bool {
	if len(v) > cueMaxTracks {
		return false
	}
	total := 0
	for k, set := range v {
		if !cueLocalKey(k) || !validCueSet(set) {
			return false
		}
		total += len(set.Markers)
		if total > cueMaxTotal {
			return false
		}
	}
	return true
}
func cueDurationValid(d time.Duration) bool {
	return d.Milliseconds() > 0 && d.Milliseconds() <= cueMaxDurationMS
}

// The live player's duration is authoritative. Without a player, never
// accept a time beyond the indexed length unless the caller has no known
// indexed length but obtained an actual decoded waveform duration.
func (a *app) cueBoundDuration(k string, d time.Duration) time.Duration {
	if !cueDurationValid(d) {
		return 0
	}
	if k == a.Last && a.player != nil {
		actual := a.trackDuration()
		if cueDurationValid(actual) {
			return actual
		}
		return 0
	}
	if known := a.songs[k].Length; cueDurationValid(known) && known < d {
		return known
	}
	return d
}

func cueSourceMatches(info os.FileInfo, set cueTrackMarkers) bool {
	return info != nil && info.Mode().IsRegular() && info.Size() == set.Size && info.ModTime().UnixNano() == set.Modified
}

func (a *app) cueFileInfo(k string) (os.FileInfo, error) {
	if !cueLocalKey(k) {
		return nil, errors.New("Markers are available for local tracks only.")
	}
	if _, ok := a.songs[k]; !ok {
		return nil, errors.New("This track is no longer indexed.")
	}
	if a.libraryRootUnavailable(k) {
		return nil, errors.New("Music folder offline. Saved markers are retained.")
	}
	info, err := os.Lstat(k)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, errors.New("Local audio is unavailable.")
	}
	// Compare against the immutable identity captured from the actual
	// stream descriptor. A path replaced with the same size and timestamp
	// still differs in file identity. Gapless uses its audible segment,
	// not a decoder's read-ahead or the initial input.
	if k == a.Last && a.player != nil {
		active := a.playerSource
		if run := a.gaplessActive(); run != nil {
			active = run.decoder.SegmentFileInfo(run.index)
		}
		// Compatibility for an explicitly attached raw test player. Normal
		// production streams always set playerSource at adoption.
		if active == nil && a.file != nil && a.gaplessActive() == nil {
			active, _ = a.file.Stat()
		}
		if active == nil {
			return nil, errors.New("Current audio source identity is unavailable. Reopen the track.")
		}
		if !sameWaveFile(info, active) {
			return nil, errors.New("This file changed while playing. Reopen this track before using markers.")
		}
	}
	return info, nil
}
func (a *app) cueCheck(k string, set cueTrackMarkers, hasSet bool, d time.Duration) string {
	d = a.cueBoundDuration(k, d)
	if !cueDurationValid(d) {
		return "A known track duration (up to 24 hours) is required."
	}
	info, err := a.cueFileInfo(k)
	if err != nil {
		return err.Error()
	}
	if hasSet {
		if !validCueSet(set) {
			return "Saved marker data is invalid. Remove it before adding new markers."
		}
		if !cueSourceMatches(info, set) {
			return "The audio file changed. Old markers are retained but cannot seek."
		}
		for _, m := range set.Markers {
			if m.AtMS >= d.Milliseconds() {
				return "The track duration changed. Old markers cannot seek."
			}
		}
	}
	return ""
}

// Header and waveform redraws use one bounded metadata check per second,
// and watcher epoch changes invalidate it. Every explicit mutation/seek
// rechecks the local file independently so cached presentation is not a
// permission to use a changed path.
func (a *app) cueStatus(k string, set cueTrackMarkers, hasSet bool, d time.Duration) string {
	if a.libraryRootUnavailable(k) {
		return "Music folder offline. Saved markers are retained."
	}
	now := time.Now()
	v := a.cueValidation
	if v.key == k && v.size == set.Size && v.modified == set.Modified && v.durationMS == d.Milliseconds() && v.epoch == a.collectionsEpoch && now.Sub(v.at) < time.Second {
		return v.message
	}
	message := a.cueCheck(k, set, hasSet, d)
	a.cueValidation = cueValidationCache{key: k, size: set.Size, modified: set.Modified, durationMS: d.Milliseconds(), epoch: a.collectionsEpoch, at: now, message: message}
	return message
}

// Called after validating all fields and before publishing a changed marker
// set to the UI. No audio tags/files are ever written. The state writer
// receives the deep-cloned replacement; failure restores the old in-memory
// map, not a partially modified slice.
func (a *app) persistCueMarkers(next map[string]cueTrackMarkers) error {
	if a.dir == "" {
		return errors.New("Nada’s local settings folder is unavailable.")
	}
	if !validCueStore(next) {
		return errors.New("Invalid or too many markers. Up to 16 per track, 8192 total.")
	}
	previous, oldMessage := a.CueMarkers, a.msg
	a.CueMarkers, a.msg = next, ""
	a.saveSync()
	if a.msg != "" {
		err := errors.New(a.msg)
		a.CueMarkers, a.msg = previous, oldMessage
		return err
	}
	a.msg = oldMessage
	a.cueValidation = cueValidationCache{}
	a.refresh()
	return nil
}
func (a *app) addCueMarker(k string, d time.Duration) error {
	a.syncGapless()
	if k != a.Last {
		return errors.New("Markers are added to the current track only.")
	}
	d = a.cueBoundDuration(k, d)
	if !cueDurationValid(d) {
		return errors.New("A known track duration (up to 24 hours) is required.")
	}
	info, err := a.cueFileInfo(k)
	if err != nil {
		return err
	}
	pos := a.Position
	if a.player != nil {
		pos = a.trackPosition()
	}
	ms := pos.Milliseconds()
	if pos < 0 || ms >= d.Milliseconds() {
		return errors.New("Seek before the end of the track to add a marker.")
	}
	set, exists := a.CueMarkers[k]
	if exists {
		if !validCueSet(set) || !cueSourceMatches(info, set) {
			return errors.New("The audio file changed or markers are invalid. Remove old markers first.")
		}
		for _, m := range set.Markers {
			if m.AtMS >= d.Milliseconds() {
				return errors.New("The track duration changed. Remove old markers first.")
			}
			if m.AtMS == ms {
				return errors.New("A marker is already at this position.")
			}
		}
	} else {
		set = cueTrackMarkers{Size: info.Size(), Modified: info.ModTime().UnixNano(), DurationMS: d.Milliseconds()}
	}
	if len(set.Markers) >= cueMaxPerTrack {
		return errors.New("16 markers per track maximum.")
	}
	seen := map[int]bool{}
	for _, m := range set.Markers {
		seen[m.ID] = true
	}
	id := 1
	for seen[id] {
		id++
	}
	set.Markers = slices.Clone(set.Markers)
	set.DurationMS = d.Milliseconds()
	set.Markers = append(set.Markers, cueMarker{ID: id, AtMS: ms, Label: cueDefaultLabel(id)})
	slices.SortFunc(set.Markers, func(a, b cueMarker) int {
		if a.AtMS < b.AtMS {
			return -1
		}
		if a.AtMS > b.AtMS {
			return 1
		}
		return a.ID - b.ID
	})
	next := maps.Clone(a.CueMarkers)
	if next == nil {
		next = map[string]cueTrackMarkers{}
	}
	next[k] = set
	return a.persistCueMarkers(next)
}
func (a *app) renameCueMarker(k string, id int, label string, d time.Duration) error {
	set, ok := a.CueMarkers[k]
	if !ok {
		return errors.New("Marker no longer exists.")
	}
	if reason := a.cueCheck(k, set, true, d); reason != "" {
		return errors.New(reason)
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = cueDefaultLabel(id)
	}
	if !validCueLabel(label) {
		return errors.New("Use a single-line label up to 128 bytes.")
	}
	set.Markers = slices.Clone(set.Markers)
	i := slices.IndexFunc(set.Markers, func(m cueMarker) bool { return m.ID == id })
	if i < 0 {
		return errors.New("Marker no longer exists.")
	}
	if set.Markers[i].Label == label {
		return nil
	}
	set.Markers[i].Label = label
	next := maps.Clone(a.CueMarkers)
	next[k] = set
	return a.persistCueMarkers(next)
}
func (a *app) removeCueMarker(k string, id int) error {
	set, ok := a.CueMarkers[k]
	if !ok {
		return errors.New("Marker no longer exists.")
	}
	if !cueLocalKey(k) || !validCueSet(set) {
		return errors.New("Remove invalid marker data instead.")
	}
	i := slices.IndexFunc(set.Markers, func(m cueMarker) bool { return m.ID == id })
	if i < 0 {
		return errors.New("Marker no longer exists.")
	}
	set.Markers = slices.Clone(set.Markers)
	set.Markers = slices.Delete(set.Markers, i, i+1)
	next := maps.Clone(a.CueMarkers)
	if len(set.Markers) == 0 {
		delete(next, k)
	} else {
		next[k] = set
	}
	return a.persistCueMarkers(next)
}
func (a *app) clearCueMarkers(k string) error {
	if _, ok := a.CueMarkers[k]; !ok {
		return errors.New("No saved markers.")
	}
	next := maps.Clone(a.CueMarkers)
	delete(next, k)
	return a.persistCueMarkers(next)
}
func (a *app) seekCueMarker(k string, id int, d time.Duration) error {
	a.syncGapless()
	if k != a.Last {
		return errors.New("Open this track as the current track before seeking.")
	}
	if a.player != nil {
		d = a.trackDuration()
	}
	set, ok := a.CueMarkers[k]
	if !ok {
		return errors.New("Marker no longer exists.")
	}
	if reason := a.cueCheck(k, set, true, d); reason != "" {
		return errors.New(reason)
	}
	i := slices.IndexFunc(set.Markers, func(m cueMarker) bool { return m.ID == id })
	if i < 0 {
		return errors.New("Marker no longer exists.")
	}
	// Central seek cancels crossfade/loop as appropriate and changes a
	// paused/restored position without invoking Play or changing the queue.
	a.seekTo(time.Duration(set.Markers[i].AtMS) * time.Millisecond)
	a.refresh()
	return nil
}

func cueClock(ms int64) string {
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, (ms/1000)%60, ms%1000)
}
func (a *app) cueTicks(k string, d time.Duration) []cueMarker {
	// Pins are opt-in within expanded waveform, not decoration in every
	// view. An invalid/stale set never paints positions for the new file.
	if a.cueOpenKey != k {
		return nil
	}
	set, ok := a.CueMarkers[k]
	if !ok || a.cueStatus(k, set, true, d) != "" {
		return nil
	}
	return set.Markers
}
func drawCueTicks(p *ui.Painter, r ui.Rect, marks []cueMarker, d time.Duration, ink ui.Color) {
	if d <= 0 || r.W < 2 || r.H < 8 {
		return
	}
	for _, m := range marks {
		x := min(r.X+r.W-1, max(r.X+1, r.X+r.W*float32(float64(time.Duration(m.AtMS)*time.Millisecond)/float64(d))))
		p.Fill(ui.Rect{X: x - 1, Y: r.Y + 2, W: 2, H: 7}, ink, 1)
	}
}

func (a *app) cueUI(k string, run func() error) {
	// A pointer event queued while switching tabs or track must not
	// mutate the old hidden panel or move the newly selected track.
	if !a.waveformExpanded || a.waveTarget().track != k || a.cueOpenKey != k {
		return
	}
	a.cueMessage = ""
	if err := run(); err != nil {
		a.cueMessage = err.Error()
	}
	a.refresh()
}
func (s screen) cueIcon(key, label, symbol string, fn func()) {
	c := s.c
	b := ui.Row(c.Key(key)).Size(30, 30).Radius(7).Center().Label(label).Tooltip(label).Cursor(ui.CursorPointer).Focusable().OnClick(fn)
	if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() { ui.Icon(c, symbols[symbol]).Size(15, 15).TextColor(s.ink) })
}

func (s screen) cueMarkers(k string, d time.Duration) {
	if !cueLocalKey(k) {
		return
	}
	set, hasSet := s.CueMarkers[k]
	if !hasSet && (k != s.Last || s.libraryRootUnavailable(k) || !cueDurationValid(d)) {
		return
	}
	c := s.c
	open := s.cueOpenKey == k
	status := ""
	if open {
		status = s.cueStatus(k, set, hasSet, d)
	}
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		row := ui.Row(c.Key("cue-toggle:" + k)).Grow(1).Basis(0).Gap(8).Height(30).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Radius(7).Label("Markers").OnClick(func() {
			s.cueEditingID = 0
			s.cueEditLabel = ""
			s.cueMessage = ""
			s.cueConfirmClear = false
			if s.cueOpenKey == k {
				s.cueOpenKey = ""
			} else {
				s.cueOpenKey = k
			}
		})
		if row.Hovered() {
			row.Background(s.soft)
		}
		row.Children(func() {
			s.text("Markers").Font("Onest Bold").FontSize(13).Grow(1)
			if hasSet && validCueSet(set) {
				s.text(fmt.Sprint(len(set.Markers))).TextColor(s.mut).FontSize(12)
			}
			rotation := float32(0)
			if open {
				rotation = 180
			}
			ui.Icon(c, symbols["Chevron"]).Size(15, 15).TextColor(s.mut).Rotate(rotation)
		})
		if open && status == "" && k == s.Last && len(set.Markers) < cueMaxPerTrack {
			s.cueIcon("cue-add", "Add marker", "Add", func() { s.cueUI(k, func() error { return s.addCueMarker(k, d) }) })
		}
	})
	if !open {
		return
	}
	ui.Column(c.Key("cue-body:" + k)).Gap(7).Children(func() {
		if status != "" {
			ui.Text(c, status).Font("Onest").TextColor(s.mut).FontSize(12)
		}
		if s.cueMessage != "" {
			ui.Text(c, s.cueMessage).Font("Onest").TextColor(s.ink).FontSize(12)
		}
		if status == "" && k == s.Last {
			if len(set.Markers) == 0 {
				s.text("Add at the current position.").TextColor(s.mut).FontSize(12)
			}
			if len(set.Markers) >= cueMaxPerTrack {
				s.text("16 markers maximum").TextColor(s.mut).FontSize(12)
			}
		} else if status == "" && k != s.Last {
			ui.Text(c, "Select this as the current track before seeking to a marker.").Font("Onest").TextColor(s.mut).FontSize(12)
		}
		if hasSet && validCueSet(set) {
			for _, marker := range set.Markers {
				m := marker
				ui.Column(c.Key(fmt.Sprintf("cue-marker:%d", m.ID))).Gap(5).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						body := ui.Column(c.Key("cue-marker-label")).Grow(1).Basis(0).Gap(2).Padding(5, 2).Radius(7)
						if status == "" && k == s.Last {
							body.Label(fmt.Sprintf("Seek marker %d", m.ID)).Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.cueUI(k, func() error { return s.seekCueMarker(k, m.ID, d) }) })
							if body.Hovered() {
								body.Background(s.soft)
							}
						}
						body.Children(func() {
							s.text(m.Label).Font("Onest Bold").FontSize(13)
							s.text(cueClock(m.AtMS)).TextColor(s.mut).FontSize(11)
						})
						if status == "" {
							s.cueIcon("cue-rename", fmt.Sprintf("Rename marker %d", m.ID), "Pencil", func() { s.cueEditingID = m.ID; s.cueEditLabel = m.Label; s.cueMessage = "" })
						}
						s.cueIcon("cue-remove", fmt.Sprintf("Remove marker %d", m.ID), "Remove", func() {
							s.cueUI(k, func() error { return s.removeCueMarker(k, m.ID) })
							if s.cueMessage == "" && s.cueEditingID == m.ID {
								s.cueEditingID = 0
							}
						})
					})
					if status == "" && s.cueEditingID == m.ID {
						apply := func() {
							s.cueUI(k, func() error { return s.renameCueMarker(k, m.ID, s.cueEditLabel, d) })
							if s.cueMessage == "" {
								s.cueEditingID = 0
							}
						}
						ui.TextInput(c.Key("cue-label-edit"), &s.cueEditLabel).Label("Marker label").Placeholder(cueDefaultLabel(m.ID)).Font("Onest").TextColor(s.ink).Background(s.soft).BorderWidth(0).Radius(9).Height(38).Padding(8, 10).AutoFocus().OnSubmit(apply)
						ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
							s.action("Cancel label", func() { s.cueEditingID = 0 })
							ui.Spacer(c)
							s.action("Save label", apply)
						})
					}
				})
			}
		}
		if hasSet && status != "" && (!validCueSet(set) || len(set.Markers) > 1) {
			if !s.cueConfirmClear {
				s.action("Remove saved markers", func() { s.cueConfirmClear = true })
			} else {
				ui.Text(c, "Remove all saved markers for this track?").Font("Onest").TextColor(s.mut).FontSize(12)
				ui.Row(c).Gap(7).Wrap().Children(func() {
					s.action("Cancel removal", func() { s.cueConfirmClear = false })
					s.action("Remove markers", func() {
						s.cueUI(k, func() error { return s.clearCueMarkers(k) })
						if s.cueMessage == "" {
							s.cueConfirmClear = false
							s.cueEditingID = 0
						}
					})
				})
			}
		}
	})
}
