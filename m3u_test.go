package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func m3uFixtureApp(t *testing.T, keys ...string) *app {
	t.Helper()
	a := newApp(t.TempDir())
	a.paths = slices.Clone(keys)
	for _, key := range keys {
		a.songs[key] = track{Title: filepath.Base(key)}
	}
	return a
}

func m3uRelative(t *testing.T, base, path string) string {
	t.Helper()
	rel, err := filepath.Rel(base, path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

func m3uLocalURI(path string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func TestImportM3U21(t *testing.T) {
	root := t.TempDir()
	one := watchedFixture(t, root, "music/雨 song.wav")
	two := watchedFixture(t, root, "music/nested/second.wav")
	three := watchedFixture(t, root, "music/#third.wav")
	stale := filepath.Join(root, "music", "removed.wav")
	unindexed := watchedFixture(t, root, "outside/unindexed.wav")
	a := m3uFixtureApp(t, one, two, three, stale, "tg:123")
	a.Lists = []playlist{{Name: "mix"}, {Name: "Mix (2)"}}
	a.Last = one
	a.Queue = []string{one, two}
	lists := filepath.Join(root, "playlists")
	if err := os.Mkdir(lists, 0700); err != nil {
		t.Fatal(err)
	}
	secondRef := m3uRelative(t, lists, two)
	if runtime.GOOS != "windows" {
		// Imported Windows relative separators work when moving a library
		// to Unix with its original relative folder structure intact.
		secondRef = strings.ReplaceAll(secondRef, "/", "\\")
	}
	refs := []string{
		"\ufeff#EXTM3U",
		"#EXTINF:42,Fake provider metadata",
		m3uRelative(t, lists, one),
		secondRef,
		filepath.ToSlash(three),
		m3uLocalURI(one), // duplicate of the relative first entry
		"HTTP://invalid.example/never-fetch.wav",
		"  https://invalid.example/never-fetch.wav  ",
		"file://invalid.example/share/music.wav",
		"//invalid.example/share/music.wav",
		"\\\\invalid.example\\share\\music.wav",
		"tg:123",
		unindexed,
		stale,
		"missing.wav",
		"",
	}
	path := filepath.Join(lists, "Mix.M3U8")
	if err := os.WriteFile(path, []byte(strings.Join(refs, "\r\n")), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := a.importM3UFile(path)
	if err != nil || r != (m3uReport{total: 13, accepted: 3, duplicates: 1, unsupported: 6, unavailable: 3}) {
		t.Fatalf("report=%+v err=%v", r, err)
	}
	if len(a.Lists) != 3 || a.Lists[2].Name != "Mix (3)" || a.page != "list:Mix (3)" ||
		!slices.Equal(a.Lists[2].Songs, []string{one, two, three}) ||
		a.Last != one || !slices.Equal(a.Queue, []string{one, two}) || a.songs[one].Title != filepath.Base(one) || a.player != nil {
		t.Fatalf("import changed metadata/playback/order or failed collision handling: %+v; queue=%v", a.Lists, a.Queue)
	}
	if !strings.Contains(a.msg, "Imported 3 tracks") || !strings.Contains(a.msg, "6 unsupported") {
		t.Fatalf("missing feedback: %q", a.msg)
	}
	reloaded := newApp(a.dir)
	if len(reloaded.Lists) != 3 || reloaded.Lists[2].Name != "Mix (3)" ||
		!slices.Equal(reloaded.Lists[2].Songs, []string{one, two, three}) {
		t.Fatalf("import did not persist: %+v", reloaded.Lists)
	}
}

func TestM3URoundTrip21(t *testing.T) {
	root := t.TempDir()
	one := watchedFixture(t, root, "music/one.wav")
	two := watchedFixture(t, root, "music/#odd name.wav")
	stale := filepath.Join(root, "music", "removed.wav")
	outside := watchedFixture(t, root, "unindexed.wav")
	a := m3uFixtureApp(t, one, two, stale, "tg:123")
	a.songs[one] = track{Title: "First\nnot a path", Artist: "Synthetic fixture"}
	p := playlist{Name: "Order", Songs: []string{two, one, one, "tg:123", outside, stale}}
	target := filepath.Join(root, "music", "Order.m3u8")
	if err := os.WriteFile(target, []byte("old playlist\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := a.exportM3UFile(target, &p)
	if err != nil || r != (m3uReport{total: 6, accepted: 2, duplicates: 1, unsupported: 1, unavailable: 2}) {
		t.Fatalf("export report=%+v err=%v", r, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "#EXTM3U\n") || !strings.Contains(text, "./#odd name.wav\n") ||
		!strings.Contains(text, "./one.wav\n") || strings.Contains(text, root) || strings.Contains(text, "tg:123") ||
		strings.Contains(text, "\nnot a path") || strings.Contains(text, "old playlist") {
		t.Fatalf("wrong export format/metadata: %q", data)
	}
	restored := m3uFixtureApp(t, one, two)
	r, err = restored.importM3UFile(target)
	if err != nil || r.accepted != 2 || len(restored.Lists) != 1 ||
		!slices.Equal(restored.Lists[0].Songs, []string{two, one}) {
		t.Fatalf("roundtrip changed order: report=%+v err=%v lists=%+v", r, err, restored.Lists)
	}
	other := filepath.Join(root, "Other.M3U")
	if r, err := a.exportM3UFile(other, &p); err != nil || r.accepted != 2 {
		t.Fatalf("new destination: %+v %v", r, err)
	}
	data, err = os.ReadFile(other)
	if err != nil || !strings.Contains(string(data), "./music/one.wav") {
		t.Fatalf("different parent relative export: %v %q", err, data)
	}
}

func TestM3URefusesUnsafeDestinations21(t *testing.T) {
	root := t.TempDir()
	one := watchedFixture(t, root, "one.wav")
	a := m3uFixtureApp(t, one)
	p := playlist{Name: "One", Songs: []string{one}}
	before, _ := os.ReadFile(one)
	if _, err := a.exportM3UFile(one, &p); err == nil {
		t.Fatal("export unexpectedly replaced a media destination")
	}
	after, _ := os.ReadFile(one)
	if !bytes.Equal(before, after) {
		t.Fatal("media changed")
	}
	allMissing := playlist{Songs: []string{"tg:1", filepath.Join(root, "unavailable.wav")}}
	target := filepath.Join(root, "empty.m3u8")
	if err := os.WriteFile(target, []byte("Keep this playlist"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := a.exportM3UFile(target, &allMissing)
	if r.accepted != 0 || r.unsupported != 1 || r.unavailable != 1 || err != nil {
		t.Fatalf("wrong all-skipped report: %+v %v", r, err)
	}
	if data, _ := os.ReadFile(target); string(data) != "Keep this playlist" {
		t.Fatal("all-skipped export destroyed existing playlist")
	}
	absent := filepath.Join(root, "absent.m3u")
	if _, err := a.exportM3UFile(absent, &allMissing); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(absent); !os.IsNotExist(err) {
		t.Fatal("all-skipped export created a file")
	}
	link := filepath.Join(root, "alias.m3u")
	if err := os.Symlink(target, link); err == nil {
		if _, err := a.exportM3UFile(link, &p); err == nil {
			t.Fatal("export accepted symlink target")
		}
		if data, _ := os.ReadFile(target); string(data) != "Keep this playlist" {
			t.Fatal("symlink export modified its target")
		}
	}
}

func TestM3UBoundsAndEmptyImport21(t *testing.T) {
	for name, data := range map[string][]byte{
		"invalid UTF-8": {0xff, 0xfe, 0xfd},
		"byte limit":    bytes.Repeat([]byte{'x'}, maxM3UBytes+1),
		"line limit":    bytes.Repeat([]byte{'x'}, maxM3ULine+1),
		"entry limit":   bytes.Repeat([]byte("a.wav\n"), maxM3UEntries+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readM3UReferences(bytes.NewReader(data)); err == nil {
				t.Fatal("unsafe/unbounded input accepted")
			}
		})
	}
	root := t.TempDir()
	a := m3uFixtureApp(t)
	a.Lists = []playlist{{Name: "Existing"}}
	path := filepath.Join(root, "Remote.m3u")
	if err := os.WriteFile(path, []byte("#EXTM3U\nhttps://invalid.example/song.wav\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := a.importM3UFile(path)
	if err != nil || r.unsupported != 1 || r.accepted != 0 || len(a.Lists) != 1 || a.page != "Home" {
		t.Fatalf("all-skipped import mutated library: %+v %v %+v", r, err, a.Lists)
	}
	if err := os.WriteFile(path, []byte{0xff}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.importM3UFile(path); err == nil || len(a.Lists) != 1 {
		t.Fatal("invalid import mutated library")
	}
}

func TestM3UPathClassification21(t *testing.T) {
	root := t.TempDir()
	for _, ref := range []string{
		"http://invalid.example/foo.wav", "https://invalid.example/foo.wav",
		"file://invalid.example/foo.wav", "file://localhost/foo.wav?query=x",
		"file://localhost/foo.wav#frag", "file://me@localhost/foo.wav",
		"file:relative.wav", "file:///tmp/%00foo.wav", "//invalid.example/share/foo.wav",
		"\\\\invalid.example\\foo.wav", "tg:123", "ftp://invalid.example/foo.wav",
		"bad\x00path.wav", "bad\npath.wav",
	} {
		if p, ok := m3uLocalReference(root, ref); ok {
			t.Errorf("unsupported reference accepted: %q -> %q", ref, p)
		}
	}
	path := filepath.Join(root, "nested", "file name.wav")
	for _, ref := range []string{filepath.ToSlash(path), "nested/file name.wav", m3uLocalURI(path)} {
		if p, ok := m3uLocalReference(root, ref); !ok || p != path {
			t.Errorf("local reference failed: %q -> %q (%v)", ref, p, ok)
		}
	}
	filename := safePlaylistFilename(strings.Repeat("🎵", 120))
	if len(filename) > 190 || !strings.HasSuffix(filename, ".m3u8") || !strings.HasPrefix(safePlaylistFilename("CON"), "Playlist ") {
		t.Fatal(fmt.Sprintf("unsafe filename: %q", filename))
	}
}
