package app

import (
	"nada/internal/assets"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestViewSortRecallNative(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(2)
	a.nav("Library")
	tt := ui.NewTester(a.view, 1520, 960)
	click19(t, tt, "Sort by Title")
	click19(t, tt, "Sort by Title")
	if a.sortBy != "Title" || !a.reverse {
		t.Fatal(a.sortBy, a.reverse)
	}
	a.nav("list:Set 0")
	tt.Frame()
	if a.sortBy != "" || a.reverse {
		t.Fatal("library sort leaked to playlist")
	}
	click19(t, tt, "Sort by Artist")
	a.nav("Library")
	tt.Frame()
	if a.sortBy != "Title" || !a.reverse {
		t.Fatal("library sort not recalled")
	}
	a.nav("list:Set 0")
	tt.Frame()
	if a.sortBy != "Artist" || a.reverse {
		t.Fatal("playlist sort not recalled")
	}
	click19(t, tt, "Original order")
	a.nav("Library")
	a.nav("list:Set 0")
	if a.sortBy != "" || a.reverse {
		t.Fatal("original order not recalled")
	}
	for i := range maxViewSorts + 2 {
		a.sortBy = "Duration"
		a.rememberViewSort(string(rune(1000 + i)))
	}
	if len(a.viewSorts) > maxViewSorts || len(a.viewSortOrder) > maxViewSorts {
		t.Fatal("unbounded sort map")
	}
}

func TestDuplicatePlaylistIndependent(t *testing.T) {
	a := newApp(t.TempDir())
	a.Lists = []playlist{{Name: "Evening", Songs: []string{"a", "b"}, Cover: "cover.jpg", Offset: .25}, {Name: "Evening copy", Songs: []string{"c"}}, {Name: "Smart", SmartQuery: "duration:>=5m", Offset: .5}}
	a.Descriptions = map[string]string{"Evening": "Night mixes"}
	a.Queue = []string{"a", "b"}
	a.Last = "a"
	a.Position = time.Second
	if !a.duplicatePlaylist(&a.Lists[0]) {
		t.Fatal(a.msg)
	}
	p := a.current()
	if p == nil || p.Name != "Evening copy 2" || p.Cover != "cover.jpg" || p.Offset != .25 || a.Descriptions[p.Name] != "Night mixes" || !slices.Equal(p.Songs, []string{"a", "b"}) {
		t.Fatal(p, a.Descriptions)
	}
	p.Songs[0] = "different"
	if a.Lists[0].Songs[0] != "a" || !slices.Equal(a.Queue, []string{"a", "b"}) || a.Last != "a" || a.Position != time.Second {
		t.Fatal("duplicate altered original/transport")
	}
	if !a.duplicatePlaylist(&a.Lists[2]) || a.current().SmartQuery != "duration:>=5m" || len(a.current().Songs) != 0 {
		t.Fatal(a.msg, a.current())
	}
	r := newApp(a.dir)
	if len(r.Lists) != 5 || r.Lists[4].SmartQuery != "duration:>=5m" {
		t.Fatal("duplicate not persisted", r.Lists)
	}
	a.stateStore.blocked = true
	n := len(a.Lists)
	if a.duplicatePlaylist(&a.Lists[0]) || len(a.Lists) != n {
		t.Fatal("blocked save modified list")
	}
}
