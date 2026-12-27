package app

import (
	"fmt"
	"nada/internal/assets"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// All rows are synthetic metadata. These benchmarks never create or open
// media files, nor do they access a real person's library or account.
func scaleFixture(n int) *app {
	a := newApp("")
	a.page = "Library"
	a.NoOnlineArt = true
	a.paths = make([]string, 0, n)
	a.songs = make(map[string]track, n)
	a.Stats = make(map[string]listenStat, n)
	now := time.Unix(1600000000, 0)
	for i := 0; i < n; i++ {
		k := filepath.Join("/synthetic-library", fmt.Sprintf("Album-%06d", i/12), fmt.Sprintf("Track-%07d.wav", i))
		a.paths = append(a.paths, k)
		a.songs[k] = track{Title: fmt.Sprintf("Recording %07d", (i*7919)%n), Artist: fmt.Sprintf("Fictional Artist %04d", i%1000), Album: fmt.Sprintf("Fictional Album %05d", i/12), Length: time.Duration(120+i%180) * time.Second, Disc: 1, Number: i%12 + 1}
		a.Stats[k] = listenStat{FirstSeen: now, LastPlayed: now.Add(time.Duration(i) * time.Second), Plays: i % 10}
	}
	a.Queue = append([]string(nil), a.paths...)
	a.Lists = []playlist{{Name: "Synthetic", Songs: append([]string(nil), a.paths[:n/2]...)}}
	return a
}

func scaleSetFilter(a *app) []string {
	// Candidate replacement for the common Add Songs path. Existing filter's
	// source and matching behavior remains unchanged when used for this page.
	p := a.current()
	members := make(map[string]bool, len(p.Songs))
	for _, k := range p.Songs {
		members[k] = true
	}
	q := strings.ToLower(strings.TrimSpace(a.query))
	var out []string
	for _, k := range a.paths {
		if members[k] {
			continue
		}
		t, ok := a.songs[k]
		if ok && (q == "" || strings.Contains(strings.ToLower(t.Title+" "+t.Artist+" "+t.Album), q)) {
			out = append(out, k)
		}
	}
	return out
}
func scaleSetMembership(p *pickerState, pl playlist) (bool, bool) {
	members := make(map[string]bool, len(pl.Songs))
	for _, k := range pl.Songs {
		members[k] = true
	}
	count := 0
	for _, k := range p.targets {
		if members[k] {
			count++
		}
	}
	return count == len(p.targets), count > 0 && count < len(p.targets)
}

func scaleDecoratedSort(a *app) []string {
	type item struct{ key, sort string }
	rows := make([]item, len(a.paths))
	for i, k := range a.paths {
		rows[i] = item{k, strings.ToLower(a.songs[k].Title)}
	}
	slices.SortStableFunc(rows, func(a, b item) int { return strings.Compare(a.sort, b.sort) })
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.key
	}
	return out
}

func BenchmarkLibraryScale26(b *testing.B) {
	for _, n := range []int{10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := scaleFixture(n)
			b.Run("search-current", func(b *testing.B) {
				a.page = "Library"
				a.query = "Recording"
				a.sortBy = ""
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := a.filter(); len(got) != n {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("title-sort-current", func(b *testing.B) {
				a.page = "Library"
				a.query = ""
				a.sortBy = "Title"
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := a.filter(); len(got) != n {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("title-sort-decorated-candidate", func(b *testing.B) {
				a.page = "Library"
				a.query = ""
				a.sortBy = "Title"
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := scaleDecoratedSort(a); len(got) != n {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("playlist-add-current", func(b *testing.B) {
				a.page = "list:Synthetic"
				a.query = ""
				a.sortBy = ""
				a.adding = true
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := a.filter(); len(got) != n/2 {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("playlist-add-set-candidate", func(b *testing.B) {
				a.page = "list:Synthetic"
				a.query = ""
				a.sortBy = ""
				a.adding = true
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := scaleSetFilter(a); len(got) != n/2 {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("picker-membership-current", func(b *testing.B) {
				p := pickerState{targets: a.paths}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					full, partial := p.membership(a.Lists[0])
					if full || !partial {
						b.Fatal(full, partial)
					}
				}
			})
			b.Run("picker-membership-set-candidate", func(b *testing.B) {
				p := pickerState{targets: a.paths}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					full, partial := scaleSetMembership(&p, a.Lists[0])
					if full || !partial {
						b.Fatal(full, partial)
					}
				}
			})
			b.Run("collections-cold", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					a.invalidateCollections()
					a.buildCollections()
					if len(a.collectionsIndex) == 0 {
						b.Fatal("empty")
					}
				}
			})
			b.Run("collections-search-miss", func(b *testing.B) {
				a.buildCollections()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					a.collectionsSearchQuery = ""
					if res := a.collectionGroups("Albums", "No such recording"); len(res) != 0 {
						b.Fatal(len(res))
					}
				}
			})
			b.Run("queue-upcoming", func(b *testing.B) {
				a.Last = a.paths[0]
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := a.upcomingKeys(); len(got) != n-1 {
						b.Fatal(len(got))
					}
				}
			})
			b.Run("state-transport-save", func(b *testing.B) {
				a.Last = a.paths[0]
				dir := b.TempDir()
				a.Position = 0
				if err := a.stateStore.save(dir, a.settings); err != nil {
					b.Fatal(err)
				}
				a.Position = time.Second
				if err := a.stateStore.save(dir, a.settings); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					a.Position += time.Second
					if err := a.stateStore.save(dir, a.settings); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

func BenchmarkLibraryScaleRender26(b *testing.B) {
	assets.RegisterFonts()
	for _, n := range []int{10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := scaleFixture(n)
			b.Run("virtual-list-initial-frame", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					a.cached = false
					_ = ui.NewTester(a.view, 1280, 820)
				}
			})
			b.Run("virtual-list-cached-frame", func(b *testing.B) {
				tt := ui.NewTester(a.view, 1280, 820)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					tt.SetSize(1281+i%2, 820)
				}
			})
		})
	}
}

func TestLibraryScaleSortParity26(t *testing.T) {
	a := newApp("")
	a.songs = map[string]track{
		"upper":  {Title: "ALPHA", Artist: "Z", Album: "", Length: time.Second},
		"lower":  {Title: "alpha", Artist: "z", Album: "B", Length: time.Second},
		"beta":   {Title: "beta", Artist: "", Album: "a", Length: 0},
		"accent": {Title: "Étoile", Artist: "B", Album: "A", Length: 2 * time.Second},
		"zero":   {},
	}
	keys := []string{"lower", "missing", "upper", "accent", "beta", "zero"}
	for _, field := range []string{"", "Title", "Artist", "Album", "Duration", "unknown"} {
		for _, reverse := range []bool{false, true} {
			a.sortBy, a.reverse = field, reverse
			want := slices.Clone(keys)
			if field != "" {
				slices.SortStableFunc(want, func(k, l string) int {
					x, y := a.songs[k], a.songs[l]
					if reverse {
						x, y = y, x
					}
					switch field {
					case "Artist":
						return strings.Compare(strings.ToLower(x.Artist), strings.ToLower(y.Artist))
					case "Album":
						return strings.Compare(strings.ToLower(x.Album), strings.ToLower(y.Album))
					case "Duration":
						if x.Length < y.Length {
							return -1
						}
						if x.Length > y.Length {
							return 1
						}
						return 0
					default:
						return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
					}
				})
			}
			got := slices.Clone(keys)
			a.sortTracks(got)
			if !slices.Equal(got, want) {
				t.Fatalf("%s/%v got %v want %v", field, reverse, got, want)
			}
		}
	}
}

func TestLibraryScalePickerParity26(t *testing.T) {
	for _, n := range []int{0, 1, 8, 9, 50, 100} {
		targets := make([]string, n)
		for i := range targets {
			targets[i] = fmt.Sprint(i % 15)
		}
		for _, m := range []int{0, 1, 8, 12, 20, 100} {
			songs := make([]string, m)
			for i := range songs {
				songs[i] = fmt.Sprint((i + 3) % 17)
			}
			p := pickerState{targets: targets}
			pl := playlist{Name: "x", Songs: songs}
			matches := 0
			for _, k := range targets {
				if slices.Contains(songs, k) {
					matches++
				}
			}
			full, partial := p.membership(pl)
			if full != (matches == len(targets)) || partial != (matches > 0 && matches < len(targets)) {
				t.Fatalf("n/m %d/%d got %v/%v matches %d", n, m, full, partial, matches)
			}
			p.changes = map[string]bool{"x": true}
			if f, p := p.membership(pl); !f || p {
				t.Fatal("change override not honored")
			}
		}
	}
	a := newApp("")
	a.Lists = []playlist{{Name: "Add", Songs: []string{"b", "b", "a"}}, {Name: "Remove", Songs: []string{"x", "a", "x", "b", "c"}}, {Name: "No change", Songs: []string{"z"}}}
	a.pickerState = pickerState{targets: []string{"x", "a", "x", "d"}, pending: slices.Clone(a.Lists), changes: map[string]bool{"Add": true, "Remove": false}, latest: "Add"}
	a.commitPicker()
	if got := a.Lists[0].Songs; !slices.Equal(got, []string{"b", "b", "a", "x", "d"}) {
		t.Fatalf("append order: %v", got)
	}
	if got := a.Lists[1].Songs; !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("remove order: %v", got)
	}
	if !slices.Equal(a.Lists[2].Songs, []string{"z"}) || a.LastList != "Add" || a.modal || a.targets != nil {
		t.Fatalf("unexpected picker mutation: %+v", a.pickerState)
	}
}

func TestLibraryScaleCollectionParity26(t *testing.T) {
	a := newApp("")
	artists := []string{"", "Zeta", " zeta ", "Unknown artist", "Ärger", "Fictional"}
	albums := []string{"", "Unknown album", "Atlas", " atlas ", "Ω", "Other"}
	titles := []string{"Track", " track ", "", "A", "B", "Étoile"}
	for i := 0; i < 500; i++ {
		key := fmt.Sprintf("path-%04d", i)
		a.paths = append(a.paths, key)
		if i%11 == 0 {
			a.paths = append(a.paths, key)
		}
		if i%17 == 0 {
			continue
		} // stale/missing
		a.songs[key] = track{Artist: artists[i%len(artists)], AlbumArtist: artists[(i/7)%len(artists)], Album: albums[(i/3)%len(albums)], Title: titles[(i*11)%len(titles)], Disc: i%4 - 1, Number: i%13 - 2}
	}
	expected := map[collectionKey]*musicCollection{}
	byKind := map[string][]*musicCollection{}
	seen := map[string]bool{}
	insert := func(k collectionKey, label, artist, key string) {
		g := expected[k]
		if g == nil {
			g = &musicCollection{key: k, name: label, artist: artist}
			expected[k] = g
			byKind[k.Kind] = append(byKind[k.Kind], g)
		}
		g.tracks = append(g.tracks, key)
	}
	for _, key := range a.paths {
		if seen[key] {
			continue
		}
		seen[key] = true
		x, ok := a.songs[key]
		if !ok {
			continue
		}
		artist := artistForTrack(x)
		owner, album := artistForAlbum(x), strings.TrimSpace(x.Album)
		insert(collectionKey{Kind: "Artists", Artist: collectionText(artist)}, collectionLabel(artist, "Unknown artist"), "", key)
		insert(collectionKey{Kind: "Albums", Artist: collectionText(owner), Album: collectionText(album)}, collectionLabel(album, "Unknown album"), collectionLabel(owner, "Unknown artist"), key)
	}
	numberCompare := func(a, b int) int {
		if a <= 0 {
			a = 1 << 30
		}
		if b <= 0 {
			b = 1 << 30
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	}
	for kind, groups := range byKind {
		for _, g := range groups {
			slices.SortFunc(g.tracks, func(k, l string) int {
				x, y := a.songs[k], a.songs[l]
				if kind == "Artists" {
					if n := strings.Compare(collectionText(x.Album), collectionText(y.Album)); n != 0 {
						return n
					}
					if n := strings.Compare(collectionText(artistForAlbum(x)), collectionText(artistForAlbum(y))); n != 0 {
						return n
					}
				}
				if n := numberCompare(max(1, x.Disc), max(1, y.Disc)); n != 0 {
					return n
				}
				if n := numberCompare(x.Number, y.Number); n != 0 {
					return n
				}
				if n := strings.Compare(collectionText(x.Title), collectionText(y.Title)); n != 0 {
					return n
				}
				return strings.Compare(k, l)
			})
		}
		slices.SortFunc(groups, func(l, r *musicCollection) int {
			if kind == "Albums" && (l.key.Album == "") != (r.key.Album == "") {
				if l.key.Album == "" {
					return 1
				}
				return -1
			}
			if kind == "Artists" && (l.key.Artist == "") != (r.key.Artist == "") {
				if l.key.Artist == "" {
					return 1
				}
				return -1
			}
			if n := strings.Compare(collectionText(l.name), collectionText(r.name)); n != 0 {
				return n
			}
			if n := strings.Compare(l.key.Artist, r.key.Artist); n != 0 {
				return n
			}
			return strings.Compare(l.key.Album, r.key.Album)
		})
	}
	a.buildCollections()
	if len(a.collectionsIndex) != len(expected) {
		t.Fatalf("group count %d/%d", len(a.collectionsIndex), len(expected))
	}
	for kind, want := range byKind {
		got := a.collectionsByKind[kind]
		if len(got) != len(want) {
			t.Fatal(kind, len(got), len(want))
		}
		for i, g := range got {
			e := want[i]
			if g.key != e.key || g.name != e.name || g.artist != e.artist || !slices.Equal(g.tracks, e.tracks) {
				t.Fatalf("%s group %d: got %+v want %+v", kind, i, g, e)
			}
		}
	}
}
