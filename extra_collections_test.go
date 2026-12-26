package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExtraCollectionsFolderIdentity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Music")
	p := func(v ...string) string { return filepath.Join(append([]string{root}, v...)...) }
	direct := p("root.wav")
	left, right := p("A", "Mixes", "b.wav"), p("B", "Mixes", "b.wav")
	first := p("A", "Mixes", "A.wav")
	outside := filepath.Join(filepath.Dir(root), "Music-not", "x.wav")
	tg := "tg:chat:track"
	url := "https://example.invalid/a.wav"
	unc := "//server/share/a.wav"
	paths := []string{left, direct, first, right, outside, tg, url, unc, left, "missing"}
	songs := map[string]track{}
	for _, k := range paths[:8] {
		songs[k] = track{Title: "Fixture", Genre: "Ambient"}
	}
	groups := buildExtraCollections(root, paths, songs)
	folders := groups[folderCollectionKind]
	if len(folders) != 4 || folders[0].key.Album != "root" || folders[3].key.Album != "outside" {
		t.Fatal("folder groups", folders)
	}
	if folders[1].name != "Mixes" || folders[2].name != "Mixes" || folders[1].artist != "A/Mixes" || folders[2].artist != "B/Mixes" || folders[1].key == folders[2].key {
		t.Fatal("same basename was conflated")
	}
	if !slices.Equal(folders[1].tracks, []string{first, left}) || !slices.Equal(folders[2].tracks, []string{right}) || !slices.Equal(folders[0].tracks, []string{direct}) || !slices.Equal(folders[3].tracks, []string{outside}) {
		t.Fatal("folder order or membership")
	}
	for _, g := range folders {
		if !validExtraCollectionKey(g.key) || strings.Contains(collectionRoute(g.key), root) {
			t.Fatal("invalid/personal folder route", g.key)
		}
	}
	if len(groups[genreCollectionKind]) != 1 || len(groups[genreCollectionKind][0].tracks) != 6 {
		t.Fatal("genre should include Telegram but not remote path entries", groups[genreCollectionKind])
	}
	if k, _, ok := folderCollectionKey(root, p("..", "Outside", "a.wav")); !ok || k.Album != "outside" {
		t.Fatal("root boundary misclassified")
	}
	if k, _, ok := folderCollectionKey(root, url); ok || k.Kind != "" {
		t.Fatal("URL folder accepted")
	}
}

func TestExtraCollectionsSymlinkLogicalPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Music")
	target := t.TempDir()
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "Linked")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlink not available")
	}
	logical := filepath.Join(link, "x.wav")
	physical := filepath.Join(target, "x.wav")
	k, rel, ok := folderCollectionKey(root, logical)
	if !ok || k.Album != "subfolder" || rel != "Linked" {
		t.Fatal("logical symlink path replaced by physical target", k, rel)
	}
	outside, _, ok := folderCollectionKey(root, physical)
	if !ok || outside.Album != "outside" || outside == k {
		t.Fatal("outside target conflated")
	}
	// File need not exist: grouping must not hit disk or follow symlinks.
	groups := buildExtraCollections(root, []string{logical, physical}, map[string]track{logical: {Title: "Logical"}, physical: {Title: "Physical"}})
	if len(groups[folderCollectionKind]) != 2 {
		t.Fatal("unexpected filesystem access")
	}
}

func TestExtraCollectionsGenreIdentityAndOrder(t *testing.T) {
	paths := []string{"tg:one", "local-one", "local-two", "local-three", "unknown", "literal", "long", "control", "case"}
	songs := map[string]track{
		"tg:one":      {Title: "Two", Artist: "A", Album: "A", Genre: " ÉLECTRONICA ", Disc: 1, Number: 2},
		"local-one":   {Title: "One", Artist: "A", Album: "A", Genre: "e\u0301lectronica", Number: 1},
		"local-two":   {Title: "Other", Artist: "B", Genre: "électronica", Number: 1},
		"local-three": {Title: "Other", Genre: "Rock"},
		"unknown":     {Title: "Unknown"},
		"literal":     {Genre: "Unknown genre"},
		"long":        {Genre: strings.Repeat("x", 3000)},
		"control":     {Genre: "Rock\nLive"},
		"case":        {Genre: "rock"},
	}
	groups := buildExtraCollections("", paths, songs)[genreCollectionKind]
	if len(groups) != 6 {
		t.Fatal("genre count", len(groups))
	}
	by := map[collectionKey]*musicCollection{}
	for _, g := range groups {
		by[g.key] = g
		if !validExtraCollectionKey(g.key) || len(collectionRoute(g.key)) > 16384 {
			t.Fatal("invalid route", g.key)
		}
	}
	key := genreCollectionKey("Électronica")
	if !slices.Equal(by[key].tracks, []string{"local-one", "tg:one", "local-two"}) {
		t.Fatal("genre member order", by[key].tracks)
	}
	if groups[len(groups)-1].key != genreCollectionKey("") || genreCollectionKey("") == genreCollectionKey("Unknown genre") {
		t.Fatal("unknown conflated")
	}
	firstLabel := by[key].name
	slices.Reverse(paths)
	other := buildExtraCollections("", paths, songs)[genreCollectionKind]
	if len(groups) != len(other) {
		t.Fatal("unstable groups")
	}
	for i, g := range other {
		if groups[i].key != g.key || groups[i].name != g.name || !slices.Equal(groups[i].tracks, g.tracks) {
			t.Fatal("unstable grouping", i, g.name, firstLabel)
		}
	}
	for _, bad := range []collectionKey{{Kind: "Folders", Album: "../x"}, {Kind: "Folders", Album: "root", Artist: "secret"}, {Kind: "Folders", Album: "subfolder", Artist: "../path"}, {Kind: "Genres", Artist: "Ambient"}, {Kind: "Genres", Album: "invalid"}} {
		if validExtraCollectionKey(bad) {
			t.Fatal("unsafe route accepted", bad)
		}
	}
}

func TestExtraCollectionsLargeLibrary(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Music")
	paths := make([]string, 50000)
	songs := make(map[string]track, len(paths))
	for i := range paths {
		k := filepath.Join(root, fmt.Sprintf("Artist-%d", i%100), fmt.Sprintf("Album-%d", i%1000), fmt.Sprintf("file-%05d.wav", i))
		paths[i] = k
		songs[k] = track{Title: fmt.Sprintf("Fixture %05d", i), Artist: "Artist", Album: "Album", Genre: fmt.Sprintf("Genre %d", i%10), Number: i%20 + 1}
	}
	start := time.Now()
	groups := buildExtraCollections(root, paths, songs)
	t.Logf("50,000-track grouping took %s", time.Since(start))
	if len(groups[folderCollectionKind]) != 1000 || len(groups[genreCollectionKind]) != 10 {
		t.Fatal("incorrect large library groups")
	}
	for _, kind := range []string{folderCollectionKind, genreCollectionKind} {
		total := 0
		for _, g := range groups[kind] {
			total += len(g.tracks)
		}
		if total != len(paths) {
			t.Fatal(kind, total)
		}
	}
}

func TestExtraCollectionsMultipleRoots(t *testing.T) {
	r1 := filepath.Join(t.TempDir(), "Music")
	r2 := filepath.Join(t.TempDir(), "Music")
	a := filepath.Join(r1, "Mixes", "x.wav")
	b := filepath.Join(r2, "Mixes", "x.wav")
	d1 := filepath.Join(r1, "root.wav")
	d2 := filepath.Join(r2, "root.wav")
	outside := filepath.Join(t.TempDir(), "out.wav")
	paths := []string{b, d2, a, d1, outside}
	songs := map[string]track{}
	for _, k := range paths {
		songs[k] = track{Genre: "Rock"}
	}
	groups := buildExtraCollectionsRoots([]string{r1, r2}, paths, songs)
	folders := groups[folderCollectionKind]
	if len(folders) != 5 || folders[0].name != "Music (1)" || folders[1].name != "Music (2)" || folders[0].key == folders[1].key || folders[2].name != "Mixes" || folders[3].name != "Mixes" || folders[2].artist != "Music (1)/Mixes" || folders[3].artist != "Music (2)/Mixes" || folders[2].key == folders[3].key || folders[4].key.Album != "outside" {
		t.Fatal("multiroot grouping", folders)
	}
	for _, g := range folders {
		if len(g.tracks) != 1 || !validExtraCollectionKey(g.key) || strings.Contains(g.key.Artist, r1) || strings.Contains(g.key.Artist, r2) {
			t.Fatal("bad root-specific route", g.key)
		}
	}
	if len(groups[genreCollectionKind]) != 1 || len(groups[genreCollectionKind][0].tracks) != 5 {
		t.Fatal("genres split by folder unexpectedly")
	}
}
