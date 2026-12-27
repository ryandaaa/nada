package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func queueFixture22(t *testing.T, keys ...string) *app {
	t.Helper()
	a := newApp(t.TempDir())
	for _, k := range keys {
		a.songs[k] = track{Title: k}
	}
	a.paths = slices.Clone(keys)
	return a
}

func expectQueueKey22(t *testing.T, a *app, delta int, automatic bool, want string) {
	t.Helper()
	before := a.Last
	got, ok := a.nextQueueKey(delta, automatic)
	if got != want || ok != (want != "") || a.Last != before {
		t.Fatalf("delta=%d auto=%v repeat=%s last=%q want=%q got=%q ok=%v; queue=%v shuffle=%v",
			delta, automatic, a.repeatMode(), before, want, got, ok, a.Queue, a.ShuffleOrder)
	}
}

func TestRepeatModesAndBoundaries22(t *testing.T) {
	a := queueFixture22(t, "a", "b", "c")
	a.resetQueue([]string{"a", "missing", "b", "c"}, "a")
	a.Last = "b"
	a.RepeatMode = ""
	a.Repeat = true
	if a.repeatMode() != repeatOne {
		t.Fatal("legacy repeat bool did not retain One")
	}
	expectQueueKey22(t, a, 1, true, "b")
	expectQueueKey22(t, a, 1, false, "c")
	expectQueueKey22(t, a, -1, false, "a")
	a.cycleRepeatMode()
	if a.repeatMode() != repeatOff || a.Repeat {
		t.Fatal("One -> Off")
	}
	a.Last = "c"
	expectQueueKey22(t, a, 1, true, "")
	expectQueueKey22(t, a, 1, false, "")
	expectQueueKey22(t, a, -1, false, "b")
	a.Last = "a"
	expectQueueKey22(t, a, -1, false, "")
	expectQueueKey22(t, a, 1, false, "b")
	a.cycleRepeatMode()
	if a.repeatMode() != repeatAll || a.Repeat {
		t.Fatal("Off -> All")
	}
	expectQueueKey22(t, a, -1, false, "c")
	a.Last = "c"
	expectQueueKey22(t, a, 1, true, "a")
	expectQueueKey22(t, a, 1, false, "a")
	a.cycleRepeatMode()
	if a.repeatMode() != repeatOne || !a.Repeat {
		t.Fatal("All -> One")
	}
	expectQueueKey22(t, a, 1, true, "c")
	expectQueueKey22(t, a, 1, false, "")
	a.Last = ""
	expectQueueKey22(t, a, -1, false, "")
	expectQueueKey22(t, a, 1, false, "a")
	expectQueueKey22(t, a, 0, false, "")
	if !slices.Equal(a.Queue, []string{"a", "missing", "b", "c"}) {
		t.Fatal("no-shuffle preview mutated queue", a.Queue)
	}
}

func sameQueueSet22(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func TestShuffleCycleAndPersistence22(t *testing.T) {
	a := queueFixture22(t, "a", "b", "c", "d", "e")
	keys := []string{"a", "b", "c", "d", "e"}
	a.resetQueue(keys, "a")
	a.Last = "b"
	a.setShuffle(true)
	if !slices.Equal(a.ShuffleOrder[:2], []string{"a", "b"}) ||
		!sameQueueSet22(a.ShuffleOrder, keys) || !slices.Equal(a.Queue, keys) {
		t.Fatal("enable shuffle mutated previous/current or original order", a.ShuffleOrder, a.Queue)
	}
	a.resetQueue(keys, "c")
	if a.Last != "b" || len(a.ShuffleOrder) != len(keys) || a.ShuffleOrder[0] != "c" ||
		!sameQueueSet22(a.ShuffleOrder, keys) {
		t.Fatal("new shuffle must anchor requested start without committing playback", a.ShuffleOrder, a.Last)
	}
	a.Last = "c"
	a.setRepeatMode(repeatOff)
	played := []string{a.Last}
	for {
		k, ok := a.nextQueueKey(1, true)
		if !ok {
			break
		}
		if slices.Contains(played, k) {
			t.Fatal("shuffle repeated before cycle ended", played, k)
		}
		played = append(played, k)
		a.Last = k
	}
	if !sameQueueSet22(played, keys) {
		t.Fatal("shuffle cycle missed tracks", played)
	}
	oldLast := a.Last
	a.setRepeatMode(repeatAll)
	played = nil
	for range len(keys) {
		k, ok := a.nextQueueKey(1, true)
		if !ok || len(played) == 0 && k == oldLast || slices.Contains(played, k) {
			t.Fatal("bad wrapped shuffled cycle", played, k, ok, oldLast)
		}
		played = append(played, k)
		a.Last = k
	}
	if !sameQueueSet22(played, keys) || !slices.Equal(a.Queue, keys) {
		t.Fatal("wrapped cycle or original queue changed", played, a.Queue)
	}
	order := slices.Clone(a.ShuffleOrder)
	a.save()
	restored := newApp(a.dir)
	restored.syncShuffleOrder()
	if restored.repeatMode() != repeatAll || !restored.Shuffle || restored.Last != a.Last ||
		!slices.Equal(restored.Queue, keys) || !slices.Equal(restored.ShuffleOrder, order) {
		t.Fatal("restore lost queue/shuffle/repeat/current", restored.Queue, restored.ShuffleOrder, restored.Last)
	}
	restored.setShuffle(false)
	if len(restored.ShuffleOrder) != 0 || !slices.Equal(restored.Queue, keys) {
		t.Fatal("turning shuffle off did not restore original order", restored.Queue, restored.ShuffleOrder)
	}
}

func TestQueueClearUndoAndEdit22(t *testing.T) {
	a := queueFixture22(t, "a", "b", "c", "d", "x", "new")
	a.resetQueue([]string{"a", "b", "c", "d"}, "a")
	a.Last = "b"
	a.setRepeatMode(repeatAll)
	if !slices.Equal(a.upcomingKeys(), []string{"c", "d"}) {
		t.Fatal(a.upcomingKeys())
	}
	token := a.clearPlaybackQueue()
	if !token.valid || !slices.Equal(token.removed, []string{"c", "d"}) ||
		!slices.Equal(a.Queue, []string{"a", "b"}) || !a.queueEmpty || len(a.upcomingKeys()) != 0 {
		t.Fatal("clear removed previous tracks or retained future", token, a.Queue)
	}
	expectQueueKey22(t, a, 1, true, "")
	expectQueueKey22(t, a, 1, false, "")
	expectQueueKey22(t, a, -1, false, "a")
	if !a.enqueueNext("x") || a.queueEmpty || !slices.Equal(a.Queue, []string{"a", "b", "x"}) {
		t.Fatal("explicit enqueue after clear failed", a.Queue)
	}
	if !a.undoClearPlaybackQueue(token) || !slices.Equal(a.Queue, []string{"a", "b", "x", "c", "d"}) {
		t.Fatal("clear undo overwrote later next action", a.Queue)
	}
	if !a.reorderUpcoming("d", "c") || !slices.Equal(a.Queue, []string{"a", "b", "x", "d", "c"}) {
		t.Fatal("future reorder lost previous history", a.Queue)
	}
	if a.reorderUpcoming("a", "d") || a.reorderUpcoming("d", "b") ||
		a.reorderUpcoming("d", "missing") {
		t.Fatal("nonfuture or unavailable key accepted")
	}
	token = a.clearPlaybackQueue()
	a.resetQueue([]string{"new"}, "new")
	if a.undoClearPlaybackQueue(token) || !slices.Equal(a.Queue, []string{"new"}) {
		t.Fatal("stale clear undo contaminated a new collection", a.Queue)
	}
}

func TestShuffleUndoPreservesBothOrders22(t *testing.T) {
	a := queueFixture22(t, "a", "b", "c", "d", "x")
	a.Queue = []string{"a", "b", "c", "d"}
	a.Shuffle = true
	a.ShuffleOrder = []string{"c", "b", "d", "a"}
	a.Last = "b"
	token := a.clearPlaybackQueue()
	if !slices.Equal(a.Queue, []string{"b", "c"}) || !slices.Equal(a.ShuffleOrder, []string{"c", "b"}) {
		t.Fatal("shuffle clear did not retain previous/current", a.Queue, a.ShuffleOrder)
	}
	if !a.undoClearPlaybackQueue(token) || !slices.Equal(a.Queue, []string{"a", "b", "c", "d"}) ||
		!slices.Equal(a.ShuffleOrder, []string{"c", "b", "d", "a"}) || a.queueEmpty {
		t.Fatal("undo did not restore both orders", a.Queue, a.ShuffleOrder)
	}
	token = a.clearPlaybackQueue()
	if !a.enqueueNext("d") || !a.enqueueAppend("x") {
		t.Fatal("explicit enqueue after clear failed")
	}
	if !a.undoClearPlaybackQueue(token) || !slices.Equal(a.Queue, []string{"a", "b", "d", "c", "x"}) ||
		!slices.Equal(a.ShuffleOrder, []string{"c", "b", "d", "x", "a"}) {
		t.Fatal("undo duplicated/reordered later explicit edits", a.Queue, a.ShuffleOrder)
	}
	original := slices.Clone(a.Queue)
	if !a.reorderUpcoming("a", "d") || !slices.Equal(a.ShuffleOrder, []string{"c", "b", "a", "d", "x"}) ||
		!slices.Equal(a.Queue, original) {
		t.Fatal("shuffle reorder incorrectly changed original/history", a.Queue, a.ShuffleOrder)
	}
}

func TestQueueRemovalUndoAndStaleKeys22(t *testing.T) {
	a := queueFixture22(t, "a", "b", "c", "d", "x")
	a.resetQueue([]string{"a", "b", "c", "d"}, "a")
	a.Last = "a"
	if _, ok := a.removeQueueReference("a"); ok {
		t.Fatal("currently playing track removed")
	}
	token, ok := a.removeQueueReference("c")
	if !ok || !slices.Equal(a.Queue, []string{"a", "b", "d"}) {
		t.Fatal("remove queue entry", a.Queue)
	}
	a.enqueueNext("x")
	if !a.undoClearPlaybackQueue(token) || !slices.Equal(a.Queue, []string{"a", "x", "b", "c", "d"}) {
		t.Fatal("individual undo overwrote later next", a.Queue)
	}
	token, ok = a.removeQueueReference("d")
	if !ok {
		t.Fatal("remove d")
	}
	delete(a.songs, "d")
	if a.undoClearPlaybackQueue(token) || slices.Contains(a.Queue, "d") {
		t.Fatal("undo revived vanished local track", a.Queue)
	}
	a.Shuffle = true
	a.ShuffleOrder = []string{"missing", "c", "c", "x"}
	a.syncShuffleOrder()
	if !sameQueueSet22(a.ShuffleOrder, a.Queue) || slices.Contains(a.ShuffleOrder, "missing") ||
		!slices.Equal(a.ShuffleOrder[:2], []string{"c", "x"}) {
		t.Fatal("failed reconciliation of persisted permutation", a.ShuffleOrder, a.Queue)
	}
	if a.enqueueAppend("missing") || a.enqueueNext("missing") {
		t.Fatal("queued unavailable ID")
	}
}

func TestQueueControlsNative22(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.paths = []string{"intro", "current", "next", "final"}
	a.songs = map[string]track{
		"intro":   {Title: "Quiet Morning", Artist: "Local Library", Album: "Daybreak", Length: 180 * time.Second},
		"current": {Title: "Distant Horizon", Artist: "Local Library", Album: "Daybreak", Length: 217 * time.Second},
		"next":    {Title: "Blue Hour", Artist: "Local Library", Album: "Daybreak", Length: 195 * time.Second},
		"final":   {Title: "Last Light", Artist: "Local Library", Album: "Daybreak", Length: 204 * time.Second},
	}
	a.Lists[0].Songs = slices.Clone(a.paths)
	a.resetQueue(a.paths, "intro")
	a.Last = "current"
	a.nav("Library")
	a.show("Queue")
	builder := ui.NewTester(a.view, 1520, 960)
	builder.Advance(time.Second)
	for _, want := range []string{repeatAll, repeatOne, repeatOff} {
		click19(t, builder, "Repeat")
		if a.repeatMode() != want {
			t.Fatalf("repeat click: want %s got %s", want, a.repeatMode())
		}
	}
	if _, ok := builder.Find("Queue Quiet Morning"); ok {
		t.Fatal("already played track appears among future reorderable rows")
	}
	if _, ok := builder.Find("Queue Blue Hour"); !ok {
		t.Fatal("upcoming track absent")
	}
	click19(t, builder, "Repeat") // All
	click19(t, builder, "Repeat") // One
	if dir := os.Getenv("NADA_MILESTONE22"); dir != "" {
		snapshot(t, builder, filepath.Join(dir, "22-Queue-Light.png"))
		a.Dark = true
		builder.Frame()
		snapshot(t, builder, filepath.Join(dir, "22-Queue-Dark.png"))
		a.Dark = false
		builder.Frame()
	}
	click19(t, builder, "Clear")
	if !a.queueEmpty || !slices.Equal(a.Queue, []string{"intro", "current"}) || len(a.upcomingKeys()) != 0 ||
		a.removed.key != "queue-clear" {
		t.Fatal("clear did not preserve playback history/time", a.Queue, a.queueEmpty)
	}
	if dir := os.Getenv("NADA_MILESTONE22"); dir != "" {
		snapshot(t, builder, filepath.Join(dir, "22-Queue-Undo-Light.png"))
	}
	click19(t, builder, "Undo removal")
	if a.queueEmpty || !slices.Equal(a.Queue, a.paths) || a.Last != "current" ||
		!slices.Equal(a.upcomingKeys(), []string{"next", "final"}) {
		t.Fatal("native undo failed", a.Queue, a.Last)
	}
	click19(t, builder, "Repeat") // Off
	a.Last = "final"
	builder.Frame()
	click19(t, builder, "Next")
	if a.Last != "final" || a.player != nil {
		t.Fatal("manual next wrapped with Repeat Off")
	}
}
