package main

import (
	"math/rand/v2"
	"slices"
	"strings"
)

const (
	repeatOff = "Off"
	repeatAll = "All"
	repeatOne = "One"
)

// Empty/unknown RepeatMode is a legacy settings file. Preserve the former
// bool's meaning (repeat the current track), not repeat the whole queue.
func (a *app) repeatMode() string {
	switch a.RepeatMode {
	case repeatOff, repeatAll, repeatOne:
		return a.RepeatMode
	default:
		if a.Repeat {
			return repeatOne
		}
		return repeatOff
	}
}

func (a *app) setRepeatMode(mode string) {
	a.clearABLoop()
	if mode != a.repeatMode() {
		a.detachGapless()
	}
	switch mode {
	case repeatOff, repeatAll, repeatOne:
		a.RepeatMode = mode
	default:
		a.RepeatMode = repeatOff
	}
	a.Repeat = a.RepeatMode == repeatOne
}

func (a *app) cycleRepeatMode() {
	switch a.repeatMode() {
	case repeatOff:
		a.setRepeatMode(repeatAll)
	case repeatAll:
		a.setRepeatMode(repeatOne)
	default:
		a.setRepeatMode(repeatOff)
	}
}

// Original queue order and the active shuffled permutation are independent.
// No playback or save occurs in these helpers; the playback controller
// applies the selected key and persists the resulting state.
func uniqueQueueKeys(keys []string) []string {
	seen := make(map[string]bool, len(keys))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func shuffledKeys(keys []string) []string {
	out := slices.Clone(keys)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func (a *app) resetQueue(keys []string, start string) {
	a.invalidateQueueView()
	a.detachGapless()
	a.queueEpoch++
	a.Queue = uniqueQueueKeys(keys)
	if start != "" && !slices.Contains(a.Queue, start) {
		a.Queue = append([]string{start}, a.Queue...)
	}
	a.queueEmpty = false
	a.ShuffleOrder = nil
	if a.Shuffle {
		// Selecting a new collection starts a new shuffle cycle. Anchor
		// the explicitly chosen track first and shuffle every other track.
		others := slices.DeleteFunc(slices.Clone(a.Queue), func(k string) bool { return k == start })
		a.ShuffleOrder = shuffledKeys(others)
		if start != "" {
			a.ShuffleOrder = append([]string{start}, a.ShuffleOrder...)
		}
	}
}

func (a *app) syncShuffleOrder() {
	a.invalidateQueueView()
	base := uniqueQueueKeys(a.Queue)
	if len(base) != len(a.Queue) {
		a.Queue = base
	}
	if !a.Shuffle {
		a.ShuffleOrder = nil
		return
	}
	if len(base) == 0 {
		a.ShuffleOrder = nil
		return
	}
	// Reconcile a legacy or stale saved permutation by keeping every
	// valid member in its previous order and adding missing members.
	baseSet := make(map[string]bool, len(base))
	for _, k := range base {
		baseSet[k] = true
	}
	order := make([]string, 0, len(base))
	present := make(map[string]bool, len(base))
	for _, k := range a.ShuffleOrder {
		if baseSet[k] && !present[k] {
			present[k] = true
			order = append(order, k)
		}
	}
	if len(order) == 0 {
		// Mid-play enabling preserves the previous/current prefix as
		// playback history. Legacy shuffle state is initialized similarly.
		i := slices.Index(base, a.Last)
		a.ShuffleOrder = append(slices.Clone(base[:i+1]), shuffledKeys(base[i+1:])...)
		return
	}
	for _, k := range base {
		if !present[k] {
			order = append(order, k)
		}
	}
	a.ShuffleOrder = order
}

func (a *app) setShuffle(on bool) {
	if a.Shuffle != on {
		a.clearABLoop()
	}
	a.invalidateQueueView()
	if a.Shuffle != on {
		a.detachGapless()
	}
	if a.Shuffle != on {
		a.Shuffle = on
		a.ShuffleOrder = nil
	}
	a.syncShuffleOrder()
}

func (a *app) queueOrder() []string {
	if !a.Shuffle {
		return a.Queue
	}
	// The controller calls sync explicitly on load and external library
	// pruning; all queue mutations below keep both orders consistent.
	// Avoid constructing an O(n) set on every progress-bar redraw.
	if len(a.ShuffleOrder) != len(a.Queue) {
		a.syncShuffleOrder()
	}
	return a.ShuffleOrder
}

func (a *app) queueTrackAvailable(key string) bool {
	_, ok := a.songs[key]
	return key != "" && ok && !a.libraryRootUnavailable(key)
}

// Return a candidate, not an advanced cursor: Last changes only once
// playback succeeds. Manual Next/Previous bypass repeat-one. Explicit
// queue-clear prevents any automatic or forward navigation until another
// collection is played, a new track is queued, or Clear is undone.
func (a *app) nextQueueKey(delta int, automatic bool) (string, bool) {
	if delta == 0 || a.queueEmpty && (automatic || delta > 0) {
		return "", false
	}
	if automatic && delta > 0 && a.repeatMode() == repeatOne && a.queueTrackAvailable(a.Last) {
		return a.Last, true
	}
	order := a.queueOrder()
	current := slices.Index(order, a.Last)
	if len(order) == 0 {
		return "", false
	}
	if delta > 0 {
		for _, k := range order[current+1:] {
			if a.queueTrackAvailable(k) {
				return k, true
			}
		}
		if current < 0 || a.queueEmpty || a.repeatMode() != repeatAll {
			return "", false
		}
		if a.Shuffle {
			// Begin a new randomized cycle at the boundary. Put the old
			// final track at the end so it cannot repeat immediately when
			// at least one other track is available. Last remains valid
			// until the controller commits the selected candidate.
			others := slices.DeleteFunc(slices.Clone(order), func(k string) bool { return k == a.Last })
			a.invalidateQueueView()
			a.ShuffleOrder = append(shuffledKeys(others), a.Last)
			order = a.ShuffleOrder
			current = len(order) - 1
		}
		for _, k := range order[:current+1] {
			if a.queueTrackAvailable(k) {
				return k, true
			}
		}
		return "", false
	}
	if current < 0 {
		return "", false // no previous track if playback has no cursor
	}
	for i := current - 1; i >= 0; i-- {
		if a.queueTrackAvailable(order[i]) {
			return order[i], true
		}
	}
	if a.queueEmpty || a.repeatMode() != repeatAll {
		return "", false
	}
	for i := len(order) - 1; i >= current; i-- {
		if a.queueTrackAvailable(order[i]) {
			return order[i], true
		}
	}
	return "", false
}

// Only actual upcoming entries in the current cycle. Repeat-all may begin
// another cycle later; previously played tracks are not reorderable rows.
func (a *app) upcomingKeys() []string {
	if a.queueEmpty {
		return nil
	}
	order := a.queueOrder()
	i := slices.Index(order, a.Last)
	out := make([]string, 0, len(order)-i-1)
	for _, k := range order[i+1:] {
		if a.queueTrackAvailable(k) {
			out = append(out, k)
		}
	}
	return out
}

func moveQueueNext(order []string, current, key string) []string {
	order = slices.DeleteFunc(slices.Clone(order), func(k string) bool { return k == key })
	i := slices.Index(order, current)
	return slices.Insert(order, i+1, key)
}

func moveQueueEnd(order []string, key string) []string {
	order = slices.DeleteFunc(slices.Clone(order), func(k string) bool { return k == key })
	return append(order, key)
}

func (a *app) enqueueNext(key string) bool {
	a.invalidateQueueView()
	a.detachGapless()
	if !a.queueTrackAvailable(key) || key == a.Last {
		return false
	}
	if a.Shuffle {
		a.syncShuffleOrder()
		a.ShuffleOrder = moveQueueNext(a.ShuffleOrder, a.Last, key)
	}
	a.Queue = moveQueueNext(a.Queue, a.Last, key)
	a.queueEmpty = false
	return true
}

func (a *app) enqueueAppend(key string) bool {
	a.invalidateQueueView()
	a.detachGapless()
	if !a.queueTrackAvailable(key) || key == a.Last {
		return false
	}
	order := a.queueOrder()
	index := slices.Index(order, key)
	if index >= 0 && index > slices.Index(order, a.Last) && !a.queueEmpty {
		return false // already queued in the future
	}
	// Requeue a previously played track only when explicitly requested.
	if a.Shuffle {
		a.ShuffleOrder = moveQueueEnd(order, key)
	}
	a.Queue = moveQueueEnd(a.Queue, key)
	a.queueEmpty = false
	return true
}

func movedQueueReference(order []string, from, to int) []string {
	result := slices.Clone(order)
	key := result[from]
	if from < to {
		copy(result[from:to], result[from+1:to+1])
	} else {
		copy(result[to+1:from+1], result[to:from])
	}
	result[to] = key
	return result
}

func (a *app) reorderUpcoming(from, to string) bool {
	a.invalidateQueueView()
	a.detachGapless()
	if a.queueEmpty || from == to || !a.queueTrackAvailable(from) || !a.queueTrackAvailable(to) {
		return false
	}
	order := a.queueOrder()
	current := slices.Index(order, a.Last)
	i, j := slices.Index(order, from), slices.Index(order, to)
	if i <= current || j <= current || i < 0 || j < 0 {
		return false
	}
	reordered := movedQueueReference(order, i, j)
	if a.Shuffle {
		// Manual reordering in shuffle changes the active permutation,
		// not the underlying original collection order.
		a.ShuffleOrder = reordered
	} else {
		a.Queue = reordered
	}
	return true
}

// Undo tokens are local to the current queue identity (epoch). They store
// only the removed keys and their prior relative order; restoring never
// replaces the queue with a stale snapshot or duplicates later additions.
type queueClearUndo struct {
	epoch              uint64
	original, shuffled []string
	removed            []string
	wasCleared         bool
	clearing, valid    bool
}

func (a *app) queueUndoToken(keys []string, clearing bool) queueClearUndo {
	return queueClearUndo{
		epoch: a.queueEpoch, original: slices.Clone(a.Queue),
		shuffled: slices.Clone(a.ShuffleOrder), removed: slices.Clone(keys),
		wasCleared: a.queueEmpty, clearing: clearing, valid: true,
	}
}

func (a *app) deleteQueuedKeys(keys []string) {
	a.invalidateQueueView()
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	remove := func(k string) bool { return set[k] }
	a.Queue = slices.DeleteFunc(slices.Clone(a.Queue), remove)
	a.ShuffleOrder = slices.DeleteFunc(slices.Clone(a.ShuffleOrder), remove)
}

func (a *app) clearPlaybackQueue() queueClearUndo {
	a.invalidateQueueView()
	a.detachGapless()
	if a.queueEmpty {
		return queueClearUndo{}
	}
	order := a.queueOrder()
	current := slices.Index(order, a.Last)
	token := a.queueUndoToken(order[current+1:], true)
	a.deleteQueuedKeys(token.removed)
	a.queueEmpty = true
	return token
}

func (a *app) removeQueueReference(key string) (queueClearUndo, bool) {
	a.invalidateQueueView()
	a.detachGapless()
	if key == "" || key == a.Last {
		return queueClearUndo{}, false
	}
	order := a.queueOrder()
	if !slices.Contains(order, key) {
		return queueClearUndo{}, false
	}
	token := a.queueUndoToken([]string{key}, false)
	a.deleteQueuedKeys(token.removed)
	return token, true
}

// Restore missing keys immediately before the next surviving prior anchor,
// or append if no such anchor remains. Current keys are never moved. New
// explicit additions/reorders therefore survive Undo unchanged. The grouping
// pass is linear rather than a quadratic series of insertion searches.
func mergeQueueUndo(current, oldOrder, restore []string) []string {
	existing := make(map[string]bool, len(current))
	for _, k := range current {
		existing[k] = true
	}
	pending := make(map[string]bool, len(restore))
	for _, k := range restore {
		if !existing[k] {
			pending[k] = true
		}
	}
	groups := map[string][]string{}
	anchor := ""
	for i := len(oldOrder) - 1; i >= 0; i-- {
		k := oldOrder[i]
		switch {
		case existing[k]:
			anchor = k
		case pending[k]:
			groups[anchor] = append(groups[anchor], k)
			delete(pending, k)
		}
	}
	out := make([]string, 0, len(current)+len(restore))
	appendGroup := func(anchor string) {
		group := groups[anchor]
		for i := len(group) - 1; i >= 0; i-- {
			out = append(out, group[i])
		}
	}
	for _, k := range current {
		appendGroup(k)
		out = append(out, k)
	}
	appendGroup("")
	for _, k := range restore {
		if pending[k] {
			out = append(out, k)
			delete(pending, k)
		}
	}
	return out
}

func (a *app) undoClearPlaybackQueue(token queueClearUndo) bool {
	a.invalidateQueueView()
	a.detachGapless()
	if !token.valid || token.epoch != a.queueEpoch {
		return false
	}
	var restore []string
	for _, key := range token.removed {
		// Confirmed deleted local files are not revived. Telegram keys
		// can be unresolved during reconnect and are preserved as IDs.
		if a.queueTrackAvailable(key) || strings.HasPrefix(key, "tg:") {
			restore = append(restore, key)
		}
	}
	order := a.queueOrder()
	before := a.Queue
	beforeShuffle := a.ShuffleOrder
	a.Queue = mergeQueueUndo(a.Queue, token.original, restore)
	if a.Shuffle {
		previous := token.shuffled
		if len(previous) == 0 {
			previous = token.original
		}
		a.ShuffleOrder = mergeQueueUndo(order, previous, restore)
	}
	changed := !slices.Equal(before, a.Queue) || !slices.Equal(beforeShuffle, a.ShuffleOrder)
	if token.clearing && a.queueEmpty && !token.wasCleared {
		a.queueEmpty = false
		changed = true
	}
	return changed
}
