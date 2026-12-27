package main

import (
	"encoding/json"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTDLib(t *testing.T) {
	if os.Getenv("NADA_TDJSON") == "" {
		t.Skip()
	}
	cl, e := openTD()
	if e != nil {
		t.Fatal(e)
	}
	defer cl.destroy(cl.id)
	cl.request("getAuthorizationState", "test", nil)
	for i := 0; i < 10; i++ {
		v := cl.receive(cl.id, .25)
		if strings.Contains(v, "authorizationStateWaitTdlibParameters") {
			return
		}
	}
	t.Fatal("TDLib did not initialize")
}
func TestIndex(t *testing.T) {
	a := newApp("")
	a.tg.files = map[string]int{}
	a.tg.tracks = map[string]track{}
	var e tdEvent
	if err := json.Unmarshal([]byte(`{"@type":"foundChatMessages","@extra":"99","messages":[{"id":8,"content":{"audio":{"title":"Test","duration":32,"audio":{"id":3}}}}]}`), &e); err != nil {
		t.Fatal(err)
	}
	a.handleTD(e)
	a.handleTD(e)
	if len(a.paths) != 1 || a.songs["tg:99:8"].Length != 32*time.Second {
		t.Fatal(a.paths)
	}
	a.disconnect()
	if len(a.paths) != 0 {
		t.Fatal("stale source")
	}
}
func TestStore(t *testing.T) {
	d := t.TempDir()
	a := newApp(d)
	a.Dark = true
	a.Lists = []playlist{{Name: "Focus", Songs: []string{"track"}}}
	a.like("track")
	a = newApp(d)
	if !a.Dark || !a.Likes["track"] || a.Lists[0].Songs[0] != "track" {
		t.Fatal("settings")
	}
}
func TestFormats(t *testing.T) {
	root := os.Getenv("NADA_TEST_AUDIO")
	if root == "" {
		t.Skip()
	}
	paths, songs, e := scan(root)
	if e != nil || len(paths) != 4 {
		t.Fatal(e, paths)
	}
	for _, path := range paths {
		v := songs[path]
		if v.Length < time.Millisecond*900 {
			t.Error(filepath.Base(path), v)
		}
	}
}
func TestUIJourney(t *testing.T) {
	a := newApp(t.TempDir())
	a.paths = []string{"a", "b"}
	a.songs["a"] = track{Title: "First"}
	a.songs["b"] = track{Title: "Second"}
	tt := ui.NewTester(a.view, 1280, 820)
	click := func(v string) {
		t.Helper()
		if err := tt.Click(v); err != nil {
			t.Fatal(err)
		}
	}
	click("Add")
	if a.page != "New playlist" {
		t.Fatalf("page %s", a.page)
	}
	tt.Type("Focus")
	click("Create")
	if a.current() == nil {
		t.Fatalf("playlist not created: %s / %v", a.draft, tt.Texts())
	}
	click("Library")
	click("Like a")
	if !a.Likes["a"] {
		t.Fatal("like")
	}
	click("Liked Songs")
	if !tt.HasText("First") || tt.HasText("Second") {
		t.Fatal(tt.Texts())
	}
	click("Library")
	click("Manage Telegram")
	if !tt.HasText("Connect Telegram") {
		t.Fatal(tt.Texts())
	}
	click("Close")
	click("Home")
	click("Search")
	tt.Type("second")
	if tt.HasText("First") || !tt.HasText("Second") {
		t.Fatal(tt.Texts())
	}
}
func TestCueOrder(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cue.mp3")
	if e := os.WriteFile(strings.TrimSuffix(p, ".mp3")+".lrc", []byte("[00:03.25]B\n[00:01.00][00:05.00]A"), 0600); e != nil {
		t.Fatal(e)
	}
	l := lyrics(p)
	if len(l) != 3 || l[1].at != 3250*time.Millisecond || l[2].words != "A" {
		t.Fatal(l)
	}
}
func TestPlaybackQueue(t *testing.T) {
	if os.Getenv("NADA_TEST_AUDIO") == "" {
		t.Skip()
	}
	a := newApp("")
	defer a.close()
	a.paths, a.songs, _ = scan(os.Getenv("NADA_TEST_AUDIO"))
	a.Repeat = true
	a.play(a.paths[0])
	if a.player == nil {
		t.Fatal(a.msg)
	}
	for i := range 4 {
		if a.Last != a.paths[i] || !a.player.Playing() {
			t.Fatal(a.Last, a.msg)
		}
		a.toggle()
		if a.player.Playing() {
			t.Fatal("pause")
		}
		a.player.Seek(time.Millisecond * 350)
		if a.player.Position() < 300*time.Millisecond {
			t.Fatal(a.player.Position())
		}
		a.toggle()
		a.step(1)
	}
}
