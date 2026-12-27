package app

import (
	"github.com/egoist/mygo"
	"strings"
)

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
