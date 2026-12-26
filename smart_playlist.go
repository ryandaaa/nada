package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// A saved rule is a query, not a copied set of track references. Playback
// receives an ordinary snapshot of matching keys so future metadata edits
// cannot unexpectedly change an already-playing queue.
type smartPlaylistState struct {
	smartDraftRule                                      string
	smartRuleEditing                                    bool
	smartCacheRule                                      string
	smartCacheLibrary, smartCacheLikes, smartCacheStats uint64
	smartCachePaths, smartCacheSongs                    int
	smartCacheKeys                                      []string
	smartCacheDuration                                  time.Duration
	smartCacheValid                                     bool
}

func (a *app) smartPlaylistMatches(rule string) ([]string, time.Duration) {
	if a.smartCacheValid && a.smartCacheRule == rule && a.smartCacheLibrary == a.collectionsEpoch && a.smartCacheLikes == a.searchEpoch && a.smartCacheStats == a.statsEpoch && a.smartCachePaths == len(a.paths) && a.smartCacheSongs == len(a.songs) {
		return a.smartCacheKeys, a.smartCacheDuration
	}
	a.smartCacheRule, a.smartCacheLibrary, a.smartCacheLikes, a.smartCacheStats = rule, a.collectionsEpoch, a.searchEpoch, a.statsEpoch
	a.smartCachePaths, a.smartCacheSongs = len(a.paths), len(a.songs)
	a.smartCacheKeys = nil
	a.smartCacheDuration = 0
	a.smartCacheValid = true
	if validateSmartQuery(rule) != nil {
		return nil, 0
	}
	q := compileLibrarySearch(rule)
	seen := make(map[string]bool, len(a.paths))
	for _, k := range a.paths {
		if seen[k] {
			continue
		}
		if v, ok := a.songs[k]; ok && q.matchesWithPlays(v, k, a.Likes[k], a.Stats[k].Plays) {
			a.smartCacheKeys = append(a.smartCacheKeys, k)
			seen[k] = true
			if v.Length > 0 && a.smartCacheDuration <= time.Duration(math.MaxInt64)-v.Length {
				a.smartCacheDuration += v.Length
			}
		}
	}
	return a.smartCacheKeys, a.smartCacheDuration
}
func (a *app) playlistKeys(p *playlist) []string {
	if p == nil {
		return nil
	}
	if p.SmartQuery != "" {
		k, _ := a.smartPlaylistMatches(p.SmartQuery)
		return k
	}
	return p.Songs
}
func (a *app) playSavedPlaylist(p *playlist) bool {
	keys := a.playlistKeys(p)
	for _, k := range keys {
		if a.queueTrackAvailable(k) {
			return a.playCollection(keys, k)
		}
	}
	a.msg = "No matching tracks are available."
	return false
}

func (a *app) openSmartCreation(rule string) {
	a.nav("New smart playlist")
	a.draft = ""
	a.smartDraftRule = strings.TrimSpace(rule)
}
func (a *app) createSmartPlaylist(name, rule string) bool {
	name, rule = strings.TrimSpace(name), strings.TrimSpace(rule)
	if name == "" {
		a.msg = "Enter a playlist name."
		return false
	}
	if err := validateSmartQuery(rule); err != nil {
		a.msg = err.Error()
		return false
	}
	for _, p := range a.Lists {
		if strings.EqualFold(p.Name, name) {
			a.msg = "That playlist already exists."
			return false
		}
	}
	a.Lists = append(a.Lists, playlist{Name: name, SmartQuery: rule, Offset: .5})
	a.draft = ""
	a.save()
	a.nav("list:" + name)
	return true
}
func (a *app) updateSmartRule(p *playlist, rule string) bool {
	if p == nil || p.SmartQuery == "" {
		return false
	}
	rule = strings.TrimSpace(rule)
	if err := validateSmartQuery(rule); err != nil {
		a.msg = err.Error()
		return false
	}
	p.SmartQuery = rule
	p.Songs = nil
	a.smartRuleEditing = false
	a.smartDraftRule = ""
	a.smartCacheValid = false
	a.msg = ""
	a.selected = nil
	a.save()
	return true
}

func (s screen) smartCreatePage() {
	c := s.c
	s.head("New smart playlist")
	s.text("The playlist follows your library and updates when matching tracks change.").TextColor(s.mut).FontSize(13)
	ui.Column(c).MaxWidth(780).Gap(10).Children(func() {
		ui.TextInput(c.Key("smart-name"), &s.draft).Label("Smart playlist name").Placeholder("Playlist name").Font("Onest").TextColor(s.ink).Background(s.soft).Height(44).Radius(12).AutoFocus()
		ui.TextInput(c.Key("smart-query"), &s.smartDraftRule).Label("Smart playlist rule").Placeholder(`genre:ambient liked:yes`).Font("Onest").TextColor(s.ink).Background(s.soft).Height(44).Radius(12).Tooltip(librarySearchHelp)
		s.text(`Examples: format:flac, duration:>=5m, plays:0`).FontSize(12).TextColor(s.mut)
		if s.msg != "" {
			s.text(s.msg).TextColor(s.mut).FontSize(13)
		}
		ui.Row(c).Gap(8).Children(func() {
			s.action("Cancel", func() { s.nav("Search") })
			s.option("Create smart playlist", true, func() { s.createSmartPlaylist(s.draft, s.smartDraftRule) })
		})
	})
}
func (s screen) smartPlaylistRule(p *playlist) {
	c := s.c
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if s.smartRuleEditing {
			ui.TextInput(c.Key("smart-edit-rule"), &s.smartDraftRule).Label("Edit smart playlist rule").Font("Onest").TextColor(s.ink).Background(s.soft).Height(42).Radius(12).Grow(1).AutoFocus().Tooltip(librarySearchHelp).OnSubmit(func() { s.updateSmartRule(p, s.smartDraftRule) })
			s.action("Save rule", func() { s.updateSmartRule(p, s.smartDraftRule) })
			s.button("Close", "", false, func() { s.smartRuleEditing = false; s.msg = "" })
		} else {
			s.text("Rule: " + p.SmartQuery).TextColor(s.mut).FontSize(13).Grow(1).Tooltip(p.SmartQuery)
			s.action("Edit rule", func() { s.smartDraftRule = p.SmartQuery; s.smartRuleEditing = true })
		}
	})
}
func smartTrackCount(n int) string {
	if n == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", n)
}
