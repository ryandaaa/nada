package app

import (
	"bytes"
	"encoding/json"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func backupLocalFixture(t *testing.T) (*app, string, string) {
	t.Helper()
	dir := t.TempDir()
	a := newApp(filepath.Join(dir, "config"))
	a.Root = filepath.Join(dir, "Music")
	album := filepath.Join(a.Root, "Collection")
	if e := os.MkdirAll(album, 0700); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(silentWAV19(t, "backup-silence"))
	if e != nil {
		t.Fatal(e)
	}
	k1, k2 := filepath.Join(album, "one.wav"), filepath.Join(album, "two.wav")
	for _, k := range []string{k1, k2} {
		if e := os.WriteFile(k, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	a.paths = []string{k1, k2}
	a.songs[k1] = track{Title: "One", Artist: "Artist", Album: "Collection", Length: 2 * time.Second}
	a.songs[k2] = track{Title: "Two", Artist: "Artist", Album: "Collection", Length: 2 * time.Second}
	a.applyMetadataOverrides()
	return a, k1, k2
}
func backupSourceFixture(t *testing.T) (*app, string, string, nadaBackup, backupReport) {
	t.Helper()
	a, k1, k2 := backupLocalFixture(t)
	// A local artwork override and playlist use the same copied asset.
	art, e := a.storeMetadataArtwork(testMetadataPNG(t))
	if e != nil {
		t.Fatal(e)
	}
	a.Lists = []playlist{{Name: "Evening", Cover: filepath.Join(a.dir, "metadata-art", art), Songs: []string{k1, "tg:private-account-id", k2}, Offset: .3}}
	a.Descriptions = map[string]string{"Evening": "An illustrative local playlist."}
	a.Likes = map[string]bool{k1: true, "tg:private-account-id": true}
	a.paths = append(a.paths, "tg:private-account-id")
	a.songs["tg:private-account-id"] = track{Title: "Private Telegram item"}
	title, artist, albumArtist := "Edited title", "Imported artist", "Compilation"
	disc, number := 2, 17
	a.MetadataOverrides = map[string]metadataOverride{k1: {Title: &title, Artist: &artist, AlbumArtist: &albumArtist, Disc: &disc, Number: &number, Art: art}, "tg:private-account-id": {Title: &title}}
	a.setOriginalTrack(k1, a.originalTrack(k1))
	lyric := []byte("[00:01.00]Synthetic test line\n")
	id := backupAssetName(lyric, ".lrc")
	dir := filepath.Join(a.dir, "lyrics")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, id), lyric, 0600); e != nil {
		t.Fatal(e)
	}
	a.LyricImports = map[string]string{k1: id}
	a.LyricOffsets = map[string]int{k1: 1250}
	// State beyond the selected library data must not be exported.
	a.Recent = []string{"private-listening-history"}
	a.Queue = []string{"private-session-queue"}
	a.Last = "private-session-last"
	b, r, e := a.buildNadaBackup()
	if e != nil {
		t.Fatal(e)
	}
	if r.playlists != 1 || r.likes != 1 || r.edits != 1 || r.lyrics != 1 || r.offsets != 1 || r.assets != 2 || r.skippedRefs < 3 {
		t.Fatalf("export counts wrong: %+v", r)
	}
	return a, k1, k2, b, r
}
func TestBackupPortableRoundTripAndNonDestructiveMerge(t *testing.T) {
	src, srcOne, _, b, _ := backupSourceFixture(t)
	original, e := os.ReadFile(srcOne)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "portable.nadabackup")
	if e := writeNadaBackup(path, b); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, private := range []string{src.Root, src.dir, "private-account-id", "private-listening-history", "private-session-queue", "private-session-last"} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatalf("backup leaked %q", private)
		}
	}
	if !bytes.Contains(raw, []byte("Collection/one.wav")) {
		t.Fatal("portable root-relative reference absent")
	}
	b, e = readNadaBackup(path)
	if e != nil {
		t.Fatal(e)
	}
	dst, one, two := backupLocalFixture(t)
	dst.Lists = []playlist{{Name: "Evening", Songs: []string{two}, Offset: .5}}
	dst.Descriptions = map[string]string{"Evening": "Keep my original playlist."}
	dst.Likes = map[string]bool{two: true}
	localArtist := "Keep current artist"
	localDisc := 3
	dst.MetadataOverrides = map[string]metadataOverride{one: {Artist: &localArtist, Disc: &localDisc}}
	dst.setOriginalTrack(one, dst.originalTrack(one))
	dst.LyricOffsets = map[string]int{one: 500}
	dst.Last = two
	dst.Recent = []string{two}
	dst.Queue = []string{two}
	plan, e := dst.planBackupMerge(b)
	if e != nil {
		t.Fatal(e)
	}
	if plan.report.playlists != 1 || plan.report.conflicts < 2 || plan.report.edits != 1 || plan.report.likes != 1 || plan.report.lyrics != 1 {
		t.Fatalf("preview: %+v", plan.report)
	}
	if len(dst.Lists) != 1 || dst.Likes[one] {
		t.Fatal("planning modified current library")
	}
	if e := dst.commitBackupMerge(plan); e != nil {
		t.Fatal(e)
	}
	if len(dst.Lists) != 2 || dst.Lists[0].Name != "Evening" || dst.Lists[1].Name != "Evening (Imported)" || !slices.Equal(dst.Lists[1].Songs, []string{one, two}) || dst.Descriptions["Evening"] != "Keep my original playlist." || dst.Descriptions["Evening (Imported)"] != "An illustrative local playlist." {
		t.Fatalf("playlist merge: %+v %+v", dst.Lists, dst.Descriptions)
	}
	if !dst.Likes[one] || !dst.Likes[two] || dst.songs[one].Artist != localArtist || dst.songs[one].Title != "Edited title" || dst.songs[one].AlbumArtist != "Compilation" || dst.songs[one].Disc != 3 || dst.songs[one].Number != 17 || dst.LyricOffsets[one] != 500 || dst.Last != two || !slices.Equal(dst.Queue, []string{two}) {
		t.Fatal("merge overwrote existing state")
	}
	if image, _ := dst.metadataArt(one); image == nil {
		t.Fatal("copied custom art not playable")
	}
	if _, e := os.Stat(dst.Lists[1].Cover); e != nil {
		t.Fatal("copied playlist cover missing", e)
	}
	if id := dst.LyricImports[one]; !validLyricName(id) {
		t.Fatal("missing imported lyrics")
	} else {
		if d := readLyricDocument(filepath.Join(dst.dir, "lyrics", id)); !d.Timed || len(d.Lines) != 1 || d.Lines[0].words != "Synthetic test line" {
			t.Fatal("copied lyrics invalid", d)
		}
	}
	if after, e := os.ReadFile(srcOne); e != nil || !bytes.Equal(original, after) {
		t.Fatal("source audio changed")
	}
	if after, e := os.ReadFile(one); e != nil || !bytes.Equal(original, after) {
		t.Fatal("destination audio changed")
	}
	reopened := newApp(dst.dir)
	reopened.Root = dst.Root
	reopened.paths = slices.Clone(dst.paths)
	reopened.songs[one] = dst.originalTrack(one)
	reopened.songs[two] = dst.originalTrack(two)
	reopened.applyMetadataOverrides()
	if reopened.songs[one].Title != "Edited title" || reopened.songs[one].AlbumArtist != "Compilation" || reopened.songs[one].Disc != 3 || reopened.songs[one].Number != 17 || len(reopened.Lists) != 2 || !reopened.Likes[one] {
		t.Fatal("merged state not persisted")
	}
	again, e := reopened.planBackupMerge(b)
	if e != nil {
		t.Fatal(e)
	}
	if again.report.playlists != 0 || again.report.duplicateLists != 1 {
		t.Fatal("repeat backup merge creates duplicate playlists", again.report)
	}
}
func TestBackupRejectsMalformedReferencesAndAssets(t *testing.T) {
	_, _, _, good, _ := backupSourceFixture(t)
	copyBackup := func() nadaBackup {
		data, _ := json.Marshal(good)
		var b nadaBackup
		if e := json.Unmarshal(data, &b); e != nil {
			t.Fatal(e)
		}
		return b
	}
	for _, ref := range []string{"../secret.wav", "/absolute.wav", "C:\\Users\\someone.wav", "file://remote/file.wav", "tg:private", "nested//file.wav", "nested/./file.wav"} {
		b := copyBackup()
		b.Playlists[0].Songs[0] = ref
		if e := validateNadaBackup(b); e == nil {
			t.Fatalf("malicious ref accepted: %s", ref)
		}
	}
	b := copyBackup()
	for id, data := range b.Assets {
		data[0] ^= 1
		b.Assets[id] = data
		break
	}
	if e := validateNadaBackup(b); e == nil {
		t.Fatal("damaged asset accepted")
	}
	b = copyBackup()
	b.Playlists[0].Cover = "../file.png"
	if e := validateNadaBackup(b); e == nil {
		t.Fatal("asset traversal accepted")
	}
	b = copyBackup()
	b.Tracks[0].Metadata.Year = new(int)
	*b.Tracks[0].Metadata.Year = 10000
	if e := validateNadaBackup(b); e == nil {
		t.Fatal("unreasonable metadata accepted")
	}
	path := filepath.Join(t.TempDir(), "unknown.nadabackup")
	if e := os.WriteFile(path, []byte(`{"format":"Nada-library","version":1,"credentials":"bad"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readNadaBackup(path); e == nil {
		t.Fatal("unknown schema accepted")
	}
	if e := os.WriteFile(path, []byte(`{"format":"Nada-library","version":1} {"extra":true}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readNadaBackup(path); e == nil {
		t.Fatal("trailing JSON accepted")
	}
	if e := os.Truncate(path, maxBackupBytes+1); e != nil {
		t.Fatal(e)
	}
	if _, e := readNadaBackup(path); e == nil {
		t.Fatal("oversized backup accepted")
	}
	if e := writeNadaBackup(filepath.Join(t.TempDir(), "not-a-backup.wav"), good); e == nil {
		t.Fatal("non-backup extension accepted")
	}
}
func TestBackupRollbackAndUnavailableTracks(t *testing.T) {
	_, _, _, b, _ := backupSourceFixture(t)
	dst, one, two := backupLocalFixture(t)
	if e := os.Remove(two); e != nil {
		t.Fatal(e)
	}
	p, e := dst.planBackupMerge(b)
	if e != nil {
		t.Fatal(e)
	}
	if p.report.skippedRefs != 1 || !slices.Equal(p.lists[0].Songs, []string{one}) {
		t.Fatal("missing indexed track not skipped")
	}
	if e := os.MkdirAll(filepath.Join(dst.dir, "state.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := dst.commitBackupMerge(p); e == nil {
		t.Fatal("forced settings failure hidden")
	}
	if len(dst.Lists) != 0 || len(dst.Likes) != 0 || len(dst.MetadataOverrides) != 0 || len(dst.LyricImports) != 0 {
		t.Fatal("failed import changed state")
	}
	for id := range p.assets {
		if _, e := os.Stat(localBackupAssetPath(dst.dir, id)); !os.IsNotExist(e) {
			t.Fatalf("failed import left a copied asset: %v", e)
		}
	}
}
func TestBackupAssetCollisionAndSymlinkRefusal(t *testing.T) {
	dir := t.TempDir()
	data := []byte("one")
	p := filepath.Join(dir, "assets", "file")
	wrote, e := createBackupAsset(p, data)
	if e != nil || !wrote {
		t.Fatal("asset creation failed", e)
	}
	if wrote, e := createBackupAsset(p, data); e != nil || wrote {
		t.Fatal("same content should be reused", e)
	}
	if _, e := createBackupAsset(p, []byte("two")); e == nil {
		t.Fatal("conflicting asset overwritten")
	}
	if got, e := os.ReadFile(p); e != nil || !bytes.Equal(got, data) {
		t.Fatal("existing asset changed")
	}
	target := filepath.Join(dir, "target")
	if e := os.Mkdir(target, 0700); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "link")
	if e := os.Symlink(target, link); e != nil {
		t.Skip("symlink unavailable", e)
	}
	if _, e := createBackupAsset(filepath.Join(link, "new"), data); e == nil {
		t.Fatal("symlink directory accepted")
	}
	if _, e := os.Stat(filepath.Join(target, "new")); !os.IsNotExist(e) {
		t.Fatal("asset traversed symlink", e)
	}
}
func TestBackupPreferencesNative(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	a.nav("Settings")
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		tt := ui.NewTester(a.view, 1520, 960)
		tt.Advance(time.Second)
		click19(t, tt, "Settings Library")
		tt.Advance(time.Second)
		for i := 0; i < 3; i++ {
			r, ok := tt.Find("Export backup")
			if ok && r.Y >= 0 && r.Y+r.H <= 840 {
				break
			}
			tt.Scroll(850, 715, 0, 650)
			tt.Advance(time.Second)
		}
		for _, label := range []string{"Export backup", "Import backup"} {
			r, ok := tt.Find(label)
			if !ok || r.Y < 0 || r.Y+r.H > 850 {
				t.Fatalf("backup controls not visible %s: %v %v; %s", label, r, ok, strings.Join(tt.Texts(), " "))
			}
		}
		if dir := os.Getenv("NADA_BACKUP_SCREEN"); dir != "" {
			mode := "Light"
			if dark {
				mode = "Dark"
			}
			snapshot(t, tt, filepath.Join(dir, "23-Backup-"+mode+".png"))
		}
	}
}

func TestBackupMetadataSequenceValidation(t *testing.T) {
	zero, bad, negative := 0, 10000, -1
	for _, m := range []metadataOverride{{Disc: &bad}, {Number: &bad}, {Disc: &negative}, {Number: &negative}} {
		if validBackupMetadata(m) {
			t.Fatal("invalid sequence accepted", m)
		}
	}
	if !validBackupMetadata(metadataOverride{Disc: &zero, Number: &zero}) {
		t.Fatal("clears not portable")
	}
	oldDisc := 1
	albumArtist := "Compilation"
	old := metadataOverride{Disc: &oldDisc, Number: &zero}
	in := metadataOverride{Disc: &zero, Number: &zero, AlbumArtist: &albumArtist}
	merged, n := mergedBackupMetadata(old, in)
	if n != 1 || *merged.Disc != 1 || *merged.Number != 0 || *merged.AlbumArtist != albumArtist || equalBackupMetadata(old, merged) {
		t.Fatal("sequence merge not conservative", merged, n)
	}
}

func TestBackupSmartPlaylistRoundTrip(t *testing.T) {
	src, one, two := backupLocalFixture(t)
	query := `artist:"Fictional Ensemble" genre:ambient liked:yes`
	src.Lists = []playlist{{Name: "Discover", SmartQuery: query}, {Name: "Saved snapshot", Songs: []string{one, two}}}
	src.Descriptions = map[string]string{"Discover": "A dynamic collection"}
	b, report, err := src.buildNadaBackup()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Playlists) != 2 || b.Playlists[0].SmartQuery != query || len(b.Playlists[0].Songs) != 0 || len(b.Playlists[1].Songs) != 2 || report.smartPlaylists != 1 || report.playlists != 2 || !strings.Contains(report.overview("Export"), "1 smart") || !strings.Contains(report.detail(), "saved rules") {
		t.Fatal("wrong smart export", b.Playlists, report)
	}
	path := filepath.Join(t.TempDir(), "smart.nadabackup")
	if err = writeNadaBackup(path, b); err != nil {
		t.Fatal(err)
	}
	b, err = readNadaBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	dst, _, other := backupLocalFixture(t)
	// Same-name ordinary empty playlist must not be considered a duplicate
	// of a smart rule; same-name smart playlist must never become a snapshot.
	dst.Lists = []playlist{{Name: "Discover"}, {Name: "Saved snapshot", SmartQuery: "liked:no"}}
	plan, err := dst.planBackupMerge(b)
	if err != nil {
		t.Fatal(err)
	}
	if plan.report.playlists != 2 || plan.report.smartPlaylists != 1 || plan.report.renamedLists != 2 || plan.report.duplicateLists != 0 || !strings.Contains(plan.report.detail(), "2 name conflicts") {
		t.Fatal("smart/static conflict preview", plan.report)
	}
	if err = dst.commitBackupMerge(plan); err != nil {
		t.Fatal(err)
	}
	if len(dst.Lists) != 4 || dst.Lists[0].SmartQuery != "" || dst.Lists[1].SmartQuery != "liked:no" || dst.Lists[2].Name != "Discover (Imported)" || dst.Lists[2].SmartQuery != query || len(dst.Lists[2].Songs) != 0 || dst.Lists[3].Name != "Saved snapshot (Imported)" || dst.Lists[3].SmartQuery != "" || len(dst.Lists[3].Songs) != 2 || dst.Lists[3].Songs[1] != other || dst.Descriptions[dst.Lists[2].Name] != "A dynamic collection" {
		t.Fatal("merge converted or altered playlists", dst.Lists)
	}
	reopened := newApp(dst.dir)
	reopened.Root = dst.Root
	reopened.paths = slices.Clone(dst.paths)
	reopened.songs = dst.songs
	if len(reopened.Lists) != 4 || reopened.Lists[2].SmartQuery != query || len(reopened.Lists[2].Songs) != 0 {
		t.Fatal("smart rule did not persist", reopened.Lists)
	}
	again, err := reopened.planBackupMerge(b)
	if err != nil {
		t.Fatal(err)
	}
	if again.report.playlists != 0 || again.report.duplicateLists != 2 || again.report.smartPlaylists != 0 {
		t.Fatal("reimport duplicated smart rule", again.report)
	}
}

func TestBackupSmartPlaylistValidation(t *testing.T) {
	for _, query := range []string{" ", `""`, "liked:maybe", "year:abc", "source:unknown", strings.Repeat("x", maxLibrarySearchBytes+1), "artist:one\nartist:two"} {
		b := nadaBackup{Format: nadaBackupFormat, Version: nadaBackupVersion, Playlists: []backupPlaylist{{Name: "Invalid", SmartQuery: query}}}
		if validateNadaBackup(b) == nil {
			t.Fatalf("invalid query accepted: %.30q", query)
		}
	}
	b := nadaBackup{Format: nadaBackupFormat, Version: nadaBackupVersion, Playlists: []backupPlaylist{{Name: "Mixed", SmartQuery: "liked:yes", Songs: []string{"Collection/one.wav"}}}}
	if validateNadaBackup(b) == nil {
		t.Fatal("ambiguous mixed rule+tracks accepted")
	}
	src, one, _ := backupLocalFixture(t)
	src.Lists = []playlist{{Name: "Mixed", SmartQuery: "liked:yes", Songs: []string{one}}}
	if _, _, e := src.buildNadaBackup(); e == nil {
		t.Fatal("ambiguous local list exported losing static entries")
	}
	// Rule-only archive can be imported before any folder or tracks exist.
	src.Lists = []playlist{{Name: "Telegram rule", SmartQuery: "source:telegram"}}
	b, r, e := src.buildNadaBackup()
	if e != nil || r.smartPlaylists != 1 || len(b.Playlists[0].Songs) != 0 {
		t.Fatal("rule-only export failed", r, e)
	}
	dst := newApp(t.TempDir())
	plan, e := dst.planBackupMerge(b)
	if e != nil || plan.report.smartPlaylists != 1 || plan.report.skippedRefs != 0 {
		t.Fatal("rule-only import needs indexed library", plan.report, e)
	}
	if e = dst.commitBackupMerge(plan); e != nil || len(dst.Lists) != 1 || dst.Lists[0].SmartQuery != "source:telegram" {
		t.Fatal("rule-only import lost query", e)
	}
}

func TestBackupMultipleRootsAmbiguity(t *testing.T) {
	a, one, two := backupLocalFixture(t)
	otherRoot := filepath.Join(t.TempDir(), "Music")
	an := filepath.Join(otherRoot, "Collection", "one.wav")
	bn := filepath.Join(otherRoot, "Collection", "third.wav")
	if e := os.MkdirAll(filepath.Dir(an), 0700); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(one)
	if e != nil {
		t.Fatal(e)
	}
	for _, k := range []string{an, bn} {
		if e = os.WriteFile(k, raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	a.AdditionalRoots = []string{otherRoot}
	for _, k := range []string{an, bn} {
		a.paths = append(a.paths, k)
		a.songs[k] = track{Title: "Additional fixture"}
	}
	a.Likes = map[string]bool{one: true, an: true, two: true, bn: true}
	a.Lists = []playlist{{Name: "Portable", Songs: []string{one, two, an, bn}}}
	title := "Edited"
	a.MetadataOverrides = map[string]metadataOverride{one: {Title: &title}, an: {Title: &title}, bn: {Title: &title}}
	b, r, e := a.buildNadaBackup()
	if e != nil {
		t.Fatal(e)
	}
	if r.ambiguousRefs != 6 || r.skippedRefs != 6 || r.likes != 2 || r.edits != 1 || !slices.Equal(b.Playlists[0].Songs, []string{"Collection/two.wav", "Collection/third.wav"}) || !strings.Contains(r.detail(), "6 references matched multiple") {
		t.Fatal("ambiguous export", b, r)
	}
	// Import from another source with the same relative path must not pick
	// whichever configured folder happens to occur first.
	b.Likes = append(b.Likes, "Collection/one.wav")
	b.Playlists[0].Songs = append(b.Playlists[0].Songs, "Collection/one.wav")
	b.Tracks = append(b.Tracks, backupTrack{Path: "Collection/one.wav", Metadata: &metadataOverride{Title: &title}})
	a.Likes = map[string]bool{}
	a.MetadataOverrides = nil
	a.Lists = nil
	merge, e := a.planBackupMerge(b)
	if e != nil {
		t.Fatal(e)
	}
	if merge.report.ambiguousRefs != 3 || merge.report.skippedRefs != 3 || merge.likes[one] || merge.likes[an] || merge.metadata[one].Title != nil || merge.metadata[an].Title != nil {
		t.Fatal("import guessed ambiguous ref", merge.report)
	}
	if !merge.likes[two] || !merge.likes[bn] || !slices.Equal(merge.lists[0].Songs, []string{two, bn}) {
		t.Fatal("unique additional-root refs lost", merge.report)
	}
	data, e := json.Marshal(b)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(data, []byte(otherRoot)) || bytes.Contains(data, []byte(a.Root)) {
		t.Fatal("backup leaked root paths")
	}
}

func TestBackupUnavailableRootsRemainConservative(t *testing.T) {
	a, one, two := backupLocalFixture(t)
	// Even if the old textual path is present again, a root marked unavailable
	// by the watcher must not be treated as the same indexed media.
	a.libraryRootStatuses = []libraryRootStatus{{Root: a.Root, Available: false}}
	idx := a.backupIndex()
	if _, ok := idx.ref(one); ok {
		t.Fatal("unavailable source exported")
	}
	if _, ok := idx.resolve("Collection/two.wav"); ok {
		t.Fatal("unavailable target resolved")
	}
	a.libraryRootStatuses = []libraryRootStatus{{Root: a.Root, Available: true}}
	idx = a.backupIndex()
	if k, ok := idx.resolve("Collection/two.wav"); !ok || k != two {
		t.Fatal("available target not resolved", k, ok)
	}
}
