package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const maxQueuePlaylistNameRunes = 120
const maxQueuePlaylistTracks = 100000

type queueSaveState struct {
	queueSaveOpen, queueSaveIncludesCurrent bool
	queueSaveKeys                           []string
	queueSaveName, queueSaveMessage         string
}

// Snapshot the current playback order without changing either queue.
// Repeat-all wrapping and the already played prefix are not part of the
// visible remaining queue. A current track outside Queue isn't included.
func (a *app) remainingQueueSnapshot() ([]string, error) {
	if a.queueEmpty || len(a.Queue) == 0 {
		return nil, fmt.Errorf("The queue is empty.")
	}
	order := a.Queue
	if a.Shuffle {
		if len(a.ShuffleOrder) != len(a.Queue) {
			return nil, fmt.Errorf("The queue is updating. Try again.")
		}
		order = a.ShuffleOrder
	}
	i := slices.Index(order, a.Last)
	start := max(0, i)
	out := make([]string, 0, min(len(order)-start, maxQueuePlaylistTracks))
	for _, key := range order[start:] {
		if !a.queueTrackAvailable(key) {
			continue
		}
		if len(out) >= maxQueuePlaylistTracks {
			return nil, fmt.Errorf("The queue is too large to save as one playlist.")
		}
		// Preserve actual occurrences. Normal queue operations currently
		// maintain unique keys, but no extra deduplication is done here.
		out = append(out, key)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("No tracks in the remaining queue.")
	}
	return out, nil
}

func (a *app) queueSaveSuggestedName() string {
	used := make(map[string]bool, len(a.Lists))
	for _, p := range a.Lists {
		used[strings.ToLower(strings.TrimSpace(p.Name))] = true
	}
	if !used["queue"] {
		return "Queue"
	}
	for i := 2; i <= len(a.Lists)+2; i++ {
		n := fmt.Sprintf("Queue %d", i)
		if !used[strings.ToLower(n)] {
			return n
		}
	}
	return "New queue"
}

func (a *app) beginQueueSave() {
	keys, err := a.remainingQueueSnapshot()
	if err != nil {
		a.cancelQueueSave()
		a.queueSaveMessage = err.Error()
		return
	}
	a.queueSaveKeys = keys
	a.queueSaveIncludesCurrent = len(keys) > 0 && keys[0] == a.Last
	a.queueSaveName = a.queueSaveSuggestedName()
	a.queueSaveOpen = true
	a.queueSaveMessage = ""
	a.refresh()
}
func (a *app) cancelQueueSave() {
	a.queueSaveKeys = nil
	a.queueSaveName, a.queueSaveMessage = "", ""
	a.queueSaveOpen = false
	a.queueSaveIncludesCurrent = false
}

func (a *app) createQueuePlaylist(name string) bool {
	if !a.queueSaveOpen || len(a.queueSaveKeys) == 0 || len(a.queueSaveKeys) > maxQueuePlaylistTracks {
		a.queueSaveMessage = "No captured queue to save."
		return false
	}
	// Reject invalid UTF-8 and control characters rather than submitting
	// an ambiguous route/display name. Keep the same case-fold duplicate
	// semantics as existing static and smart playlist creation.
	if !utf8.ValidString(name) || len(name) > maxQueuePlaylistNameRunes*utf8.UTFMax {
		a.queueSaveMessage = "Playlist names must be valid text, at most 120 characters."
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			a.queueSaveMessage = "Playlist names cannot contain control characters."
			return false
		}
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxQueuePlaylistNameRunes {
		a.queueSaveMessage = "Enter a playlist name (1–120 characters)."
		return false
	}
	for _, p := range a.Lists {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			a.queueSaveMessage = "That playlist already exists."
			return false
		}
	}
	// A copy of the captured queue is independent of subsequent queue
	// reordering, playback progression, or smart rule updates.
	a.Lists = append(a.Lists, playlist{Name: name, Songs: slices.Clone(a.queueSaveKeys), Offset: .5})
	// Ordinary playlist creation follows the existing async full-save
	// policy; don't introduce a blocking fsync in the queue drawer.
	a.save()
	if a.writer == nil && a.stateWriteError != "" {
		a.Lists = a.Lists[:len(a.Lists)-1]
		a.queueSaveMessage = a.stateWriteError
		return false
	}
	a.cancelQueueSave()
	a.queueSaveMessage = fmt.Sprintf("Created %q.", name)
	a.refresh()
	return true
}

func (s screen) queuePlaylistForm() {
	c := s.c
	if s.queueSaveOpen {
		ui.Column(c).Gap(7).Padding(0, 4).Children(func() {
			s.text("Save as playlist").Font("Onest Bold").FontSize(14)
			caption := fmt.Sprintf("%d upcoming tracks, in playback order", len(s.queueSaveKeys))
			if s.queueSaveIncludesCurrent {
				caption = fmt.Sprintf("%d tracks (current + upcoming)", len(s.queueSaveKeys))
			}
			s.text(caption).FontSize(12).TextColor(s.mut)
			ui.TextInput(c.Key("queue-playlist-name"), &s.queueSaveName).Label("Queue playlist name").Placeholder("Playlist name").Font("Onest").TextColor(s.ink).Background(s.soft).Height(42).Radius(12).AutoFocus().OnSubmit(func() { s.createQueuePlaylist(s.queueSaveName) })
			if s.queueSaveMessage != "" {
				s.text(s.queueSaveMessage).FontSize(12).TextColor(s.mut)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				s.action("Cancel", s.cancelQueueSave)
				ui.Spacer(c)
				s.option("Create playlist", true, func() { s.createQueuePlaylist(s.queueSaveName) })
			})
		})
	} else if s.queueSaveMessage != "" {
		s.text(s.queueSaveMessage).FontSize(12).TextColor(s.mut)
	}
}
