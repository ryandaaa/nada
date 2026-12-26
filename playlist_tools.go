package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxViewSorts = 128

type viewSortPreference struct {
	by      string
	reverse bool
}
type playlistToolsState struct {
	viewSorts     map[string]viewSortPreference
	viewSortOrder []string
}

func validSortField(s string) bool {
	return slices.Contains([]string{"Title", "Artist", "Album", "Duration"}, s)
}
func (a *app) rememberViewSort(page string) {
	if page == "" {
		return
	}
	a.viewSortOrder = slices.DeleteFunc(a.viewSortOrder, func(p string) bool { return p == page })
	if !validSortField(a.sortBy) {
		delete(a.viewSorts, page)
		return
	}
	if a.viewSorts == nil {
		a.viewSorts = map[string]viewSortPreference{}
	}
	if len(a.viewSortOrder) >= maxViewSorts {
		delete(a.viewSorts, a.viewSortOrder[0])
		a.viewSortOrder = a.viewSortOrder[1:]
	}
	a.viewSorts[page] = viewSortPreference{a.sortBy, a.reverse}
	a.viewSortOrder = append(a.viewSortOrder, page)
}
func (a *app) restoreViewSort(page string) {
	p := a.viewSorts[page]
	a.sortBy, a.reverse = p.by, p.reverse
	if !validSortField(a.sortBy) {
		a.sortBy = ""
		a.reverse = false
	}
}
func (a *app) forgetViewSort(page string) {
	delete(a.viewSorts, page)
	a.viewSortOrder = slices.DeleteFunc(a.viewSortOrder, func(p string) bool { return p == page })
}
func duplicatePlaylistBase(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return '_'
		}
		return r
	}, name))
	if name == "" {
		name = "Playlist"
	}
	r := []rune(name)
	// Leave space for the suffix and collision counter.
	if len(r) > 105 {
		name = strings.TrimSpace(string(r[:105]))
	}
	return name + " copy"
}
func (a *app) duplicatePlaylist(p *playlist) bool {
	if p == nil || len(p.Songs) > maxQueuePlaylistTracks {
		a.msg = "This playlist is too large to duplicate."
		return false
	}
	if p.SmartQuery != "" && validateSmartQuery(p.SmartQuery) != nil {
		a.msg = "This smart playlist has an invalid rule."
		return false
	}
	if a.stateStore.blocked {
		a.msg = "Recover local settings before changing playlists."
		return false
	}
	base := duplicatePlaylistBase(p.Name)
	used := make(map[string]bool, len(a.Lists))
	for _, list := range a.Lists {
		used[librarySearchFold(strings.TrimSpace(list.Name))] = true
	}
	name := base
	for i := 2; used[librarySearchFold(name)]; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	copyList := *p
	copyList.Name = name
	copyList.Songs = slices.Clone(p.Songs)
	if p.SmartQuery != "" {
		copyList.Songs = nil
	}
	oldLen := len(a.Lists)
	oldDesc := a.Descriptions
	if oldDesc != nil && oldDesc[p.Name] != "" {
		a.Descriptions = make(map[string]string, len(oldDesc)+1)
		for k, v := range oldDesc {
			a.Descriptions[k] = v
		}
		a.Descriptions[name] = oldDesc[p.Name]
	}
	a.Lists = append(a.Lists, copyList)
	a.saveSync()
	if a.stateWriteError != "" {
		a.Lists = a.Lists[:oldLen]
		a.Descriptions = oldDesc
		a.msg = a.stateWriteError
		return false
	}
	a.nav("list:" + name)
	return true
}
