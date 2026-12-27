package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSearchHintTyping43(t *testing.T) {
	start, next := searchHintAt(0, false)
	if start != defaultSearchHint || next != hintHold {
		t.Fatal(start, next)
	}
	erase := hintHold + 2*hintEraseStep
	if s, d := searchHintAt(erase, false); len(s) != len(defaultSearchHint)-2 || d <= 0 {
		t.Fatal("erase", s, d)
	}
	first := hintHold + time.Duration(len([]rune(defaultSearchHint)))*hintEraseStep
	if s, _ := searchHintAt(first, false); s != "T" {
		t.Fatal("first glyph", s)
	}
	if s, _ := searchHintAt(first+4*hintTypeStep, false); s != "Try a" {
		t.Fatal("typing", s)
	}
	hold := first + time.Duration(len([]rune(searchHints[1])))*hintTypeStep
	if s, d := searchHintAt(hold, false); s != searchHints[1] || d != hintHold {
		t.Fatal("second hold", s, d)
	}
	for i, h := range searchHints {
		s, d := searchHintAt(time.Duration(i)*hintReducedHold+time.Second, true)
		if s != h || d != 3*time.Second {
			t.Fatal("reduced motion", s, d)
		}
	}
	// Every displayed full tip is a query Nada actually understands.
	for _, tip := range searchHints[1:] {
		if q := compileLibrarySearch(strings.TrimPrefix(tip, "Try ")); q.invalid != "" {
			t.Fatal(tip, q.invalid)
		}
	}
}

func TestSearchHintNative43(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Search")
	tt := ui.NewTester(a.view, 1280, 820)
	if a.searchHintSince.IsZero() {
		t.Fatal("hint did not start")
	}
	start := a.searchHintSince
	tt.Advance(hintHold + time.Duration(len([]rune(defaultSearchHint)))*hintEraseStep + time.Duration(len([]rune(searchHints[1])))*hintTypeStep + 100*time.Millisecond)
	if a.query != "" || !a.searchHintSince.Equal(start) {
		t.Fatal("hint changed query or restarted")
	}
	if tt.HasText("Try artist:\"Name\", duration:>=5m or plays:0") {
		t.Fatal("standalone hint not removed")
	}
	if _, ok := tt.Find("Search music"); !ok {
		t.Fatal("search input label lost")
	}
	if dir := os.Getenv("NADA_SEARCH_HINT_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "Search-Typing-Hint.png"))
	}
	tt.Type("one")
	tt.Frame()
	if a.query != "one" || !a.searchHintSince.IsZero() {
		t.Fatal("typing didn't stop hint", a.query, a.searchHintSince)
	}
	tt.Advance(5 * time.Second)
	if a.query != "one" || !a.searchHintSince.IsZero() {
		t.Fatal("hint interfered with input")
	}
	a.nav("Home")
	tt.Frame()
	if !a.searchHintSince.IsZero() {
		t.Fatal("home should not animate")
	}
}
