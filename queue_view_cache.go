package main

// Only the view needs a retained upcoming list. Core queue operations still
// work on the live order, while repeated native paint frames can reuse the
// same immutable snapshot instead of copying tens of thousands of keys.
type queueViewCache struct {
	queueViewRevision                 uint64
	queueViewAt                       uint64
	queueViewCollections              uint64
	queueViewLast                     string
	queueViewShuffle, queueViewEmpty  bool
	queueViewLen, queueViewShuffleLen int
	queueViewValid                    bool
	queueViewKeys                     []string
}

func (a *app) invalidateQueueView() {
	a.queueViewRevision++
	a.queueViewValid = false
	a.queueViewKeys = nil
}
func (a *app) cachedUpcomingKeys() []string {
	if a.queueViewValid && a.queueViewAt == a.queueViewRevision &&
		a.queueViewCollections == a.collectionsEpoch && a.queueViewLast == a.Last &&
		a.queueViewShuffle == a.Shuffle && a.queueViewEmpty == a.queueEmpty &&
		a.queueViewLen == len(a.Queue) && a.queueViewShuffleLen == len(a.ShuffleOrder) {
		return a.queueViewKeys
	}
	keys := a.upcomingKeys()
	a.queueViewKeys = keys
	a.queueViewAt = a.queueViewRevision
	a.queueViewCollections = a.collectionsEpoch
	a.queueViewLast = a.Last
	a.queueViewShuffle, a.queueViewEmpty = a.Shuffle, a.queueEmpty
	a.queueViewLen, a.queueViewShuffleLen = len(a.Queue), len(a.ShuffleOrder)
	a.queueViewValid = true
	return keys
}
