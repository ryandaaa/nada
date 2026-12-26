package main

import (
	"slices"
	"time"
)

// A collection change is committed only after a new decoder opens. A failed
// file or canceled remote download cannot replace a still-playing queue.
type playbackIntent struct {
	replaceQueue bool
	key          string
	keys         []string
	resume       time.Duration
}

func (a *app) playCollection(keys []string, k string) bool {
	if _, ok := a.songs[k]; !ok {
		return false
	}
	a.cancelTelegramPlayback()
	a.pendingPlayback = &playbackIntent{key: k, keys: slices.Clone(keys), replaceQueue: true}
	accepted := a.start(k)
	if accepted {
		a.show("Now playing")
	}
	return accepted
}
func (a *app) resumeSaved(k string, pos time.Duration) bool {
	a.cancelTelegramPlayback()
	a.pendingPlayback = &playbackIntent{key: k, resume: pos}
	return a.start(k)
}
