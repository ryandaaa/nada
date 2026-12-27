package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func testMetadataPNG(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := range 12 {
		for x := range 12 {
			im.Set(x, y, color.RGBA{R: 20, G: 130, B: 80, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMetadataSingleSaveReopenReset(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	// An unrelated disposable file stands in for the original. Nada must
	// never write it, even when metadata is edited or artwork changed.
	key := filepath.Join(dir, "original.wav")
	orig := []byte("test fixture")
	if err := os.WriteFile(key, orig, 0600); err != nil {
		t.Fatal(err)
	}
	raw := track{Title: "Existing", Artist: "Artist", Album: "Collection", Genre: "Pop", AlbumArtist: "Original ensemble", Disc: 1, Number: 4, Year: 1999, Length: 123 * time.Second}
	a.paths = []string{key}
	a.songs[key] = raw
	a.applyMetadataOverrides()
	a.openMetadata(key)
	d := &a.metadataDraft
	d.title, d.artist, d.album, d.genre, d.year = "Edited", "", "New album", "Ambient", "2026"
	d.albumArtist, d.disc, d.number = "New ensemble", "2", "17"
	d.art = testMetadataPNG(t)
	if err := a.commitMetadata(); err != nil {
		t.Fatal(err)
	}
	if got := a.songs[key]; got.Title != "Edited" || got.Artist != "" || got.Album != "New album" || got.Genre != "Ambient" || got.Year != 2026 || got.AlbumArtist != "New ensemble" || got.Disc != 2 || got.Number != 17 || got.Length != raw.Length {
		t.Fatalf("saved fields: %+v", got)
	}
	if art, tint := a.metadataArt(key); art == nil || tint.A == 0 {
		t.Fatal("edited artwork not available")
	}
	if written, err := os.ReadFile(key); err != nil || !bytes.Equal(written, orig) {
		t.Fatalf("source changed: %v %v", written, err)
	}
	// Fresh app, scanner raw input, persistent local overrides restored.
	b := newApp(dir)
	b.paths = []string{key}
	b.songs[key] = raw
	b.applyMetadataOverrides()
	if b.songs[key].Title != "Edited" || b.songs[key].Artist != "" || b.songs[key].AlbumArtist != "New ensemble" || b.songs[key].Disc != 2 || b.songs[key].Number != 17 {
		t.Fatalf("override did not persist: %+v", b.songs[key])
	}
	if im, _ := b.metadataArt(key); im == nil {
		t.Fatal("artwork did not persist")
	}
	b.openMetadata(key)
	if b.metadataDraft.disc != "2" || b.metadataDraft.number != "17" || b.metadataDraft.albumArtist != "New ensemble" {
		t.Fatal("editor did not prefill local overrides")
	}
	b.metadataDraft.disc, b.metadataDraft.number, b.metadataDraft.albumArtist = "", "", ""
	if err := b.commitMetadata(); err != nil {
		t.Fatal(err)
	}
	if b.songs[key].Disc != 0 || b.songs[key].Number != 0 || b.songs[key].AlbumArtist != "" {
		t.Fatal("single track clears failed")
	}
	b.openMetadata(key)
	b.resetMetadata()
	if b.songs[key] != raw || len(b.MetadataOverrides) != 0 {
		t.Fatalf("reset failed: %+v", b.songs[key])
	}
	if art, _ := b.metadataArt(key); art != nil {
		t.Fatal("reset did not clear override artwork")
	}
}

func TestMetadataBulkAndValidation(t *testing.T) {
	a := newApp(t.TempDir())
	a.page = "Library"
	first, second := "first.wav", "second.wav"
	a.paths = []string{first, second}
	a.songs[first] = track{Title: "First title", Artist: "First artist", Album: "First album", AlbumArtist: "Group A", Disc: 1, Number: 4, Year: 2000}
	a.songs[second] = track{Title: "Second title", Artist: "Second artist", Album: "Second album", AlbumArtist: "Group B", Disc: 2, Number: 9, Year: 2001}
	a.applyMetadataOverrides()
	a.selected = map[string]bool{first: true, second: true}
	a.openMetadata("")
	if len(a.metadataDraft.keys) != 2 {
		t.Fatal("selection missing")
	}
	a.metadataDraft.genre = "Ambient"
	a.metadataDraft.albumArtist = "Compilation"
	a.metadataDraft.disc = "10000"
	a.metadataDraft.number = "123"
	a.metadataDraft.year = "bad year"
	if err := a.commitMetadata(); err == nil || len(a.MetadataOverrides) != 0 {
		t.Fatal("invalid year must not partially apply")
	}
	a.metadataDraft.year = ""
	if err := a.commitMetadata(); err == nil || len(a.MetadataOverrides) != 0 {
		t.Fatal("invalid disc must not partially apply")
	}
	a.metadataDraft.disc = "3"
	if err := a.commitMetadata(); err != nil {
		t.Fatal(err)
	}
	if a.songs[first].Title != "First title" || a.songs[second].Artist != "Second artist" || a.songs[second].Year != 2001 || a.songs[first].Genre != "Ambient" || a.songs[second].Genre != "Ambient" || a.songs[first].AlbumArtist != "Compilation" || a.songs[second].AlbumArtist != "Compilation" || a.songs[first].Disc != 3 || a.songs[second].Disc != 3 || a.songs[first].Number != 4 || a.songs[second].Number != 9 {
		t.Fatalf("bulk edit overwrote unrelated fields: %+v", a.songs)
	}
	if _, _, err := validateMetadataArtwork([]byte("not an image")); err == nil {
		t.Fatal("invalid artwork accepted")
	}
	if _, _, err := validateMetadataArtwork(make([]byte, maxMetadataArtwork+1)); err == nil {
		t.Fatal("oversized artwork accepted")
	}
	a.MetadataOverrides[first] = metadataOverride{Art: "../secret.img"}
	if im, _ := a.metadataArt(first); im != nil {
		t.Fatal("unsafe artwork name accepted")
	}
}

func TestMetadataSaveFailureLeavesSourceAndEditorUnchanged(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	key := "fixture.wav"
	raw := track{Title: "Original"}
	a.paths = []string{key}
	a.songs[key] = raw
	a.applyMetadataOverrides()
	a.openMetadata(key)
	a.metadataDraft.title = "Unsaved"
	// Force state.tmp to be a directory so the atomic write fails even
	// when running tests as a privileged user.
	if err := os.Mkdir(filepath.Join(dir, "state.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.commitMetadata(); err == nil {
		t.Fatal("persistence error hidden")
	}
	if a.panel != "Edit metadata" || a.songs[key] != raw || len(a.MetadataOverrides) != 0 {
		t.Fatalf("save failure changed library or dismissed editor: %+v %s", a.songs[key], a.panel)
	}
}

func TestMetadataEditorNative(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	key := "fixture.wav"
	a.paths = []string{key, "coast.wav", "passage.wav", "horizon.wav", "stone.wav"}
	a.songs[key] = track{Title: "Original", Artist: "Performer", Album: "Record", AlbumArtist: "Performer Ensemble", Disc: 1, Number: 5, Year: 2025, Length: 183 * time.Second}
	a.songs["coast.wav"] = track{Title: "Quiet Coast", Artist: "Fictional Ensemble", Album: "Low Tide", Length: 221 * time.Second}
	a.songs["passage.wav"] = track{Title: "Passage", Artist: "Fictional Ensemble", Album: "Low Tide", Length: 196 * time.Second}
	a.songs["horizon.wav"] = track{Title: "Horizon", Artist: "Field Notes", Album: "Sketches", Length: 246 * time.Second}
	a.songs["stone.wav"] = track{Title: "Stone", Artist: "Field Notes", Album: "Sketches", Length: 205 * time.Second}
	a.applyMetadataOverrides()
	a.page = "Library"
	a.inspectTrack(key)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "Edit metadata")
	tt.Advance(time.Second)
	if a.panel != "Edit metadata" || !tt.HasText("Title") {
		t.Fatalf("editor not open: %s %v", a.panel, tt.Texts())
	}
	if dir := os.Getenv("NADA_METADATA_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "26-Metadata-Light.png"))
	}
	click19(t, tt, "Track title")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Changed title")
	click19(t, tt, "Track album artist")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("New ensemble")
	click19(t, tt, "Disc number")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("2")
	click19(t, tt, "Track number")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("8")
	click19(t, tt, "Save")
	if a.songs[key].Title != "Changed title" || a.songs[key].AlbumArtist != "New ensemble" || a.songs[key].Disc != 2 || a.songs[key].Number != 8 || a.panel != "Track details" {
		t.Fatalf("save did not return to track detail with edited title: %+v %s", a.songs[key], a.panel)
	}
	click19(t, tt, "Edit metadata")
	tt.Advance(time.Second)
	click19(t, tt, "Track title")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Discard this")
	click19(t, tt, "Cancel")
	if a.songs[key].Title != "Changed title" {
		t.Fatal("cancel lost saved value")
	}
	a.Dark = true
	click19(t, tt, "Edit metadata")
	tt.Advance(time.Second)
	if dir := os.Getenv("NADA_METADATA_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "26-Metadata-Dark.png"))
	}
	// The reset control sits inside the scrollable form. Scroll if necessary.
	r, ok := tt.Find("Reset local overrides")
	if !ok {
		tt.Scroll(1410, 770, 0, 520)
		tt.Advance(time.Second)
		r, ok = tt.Find("Reset local overrides")
	}
	if !ok {
		t.Fatalf("reset control missing: %v %v", r, tt.Texts())
	}
	click19(t, tt, "Reset local overrides")
	if a.songs[key].Title != "Original" {
		t.Fatal("native reset failed")
	}
}

func TestMetadataTrackNumberValidation(t *testing.T) {
	a := newApp(t.TempDir())
	k := "number.wav"
	a.paths = []string{k}
	a.songs[k] = track{Title: "Test", Disc: 1, Number: 2}
	a.applyMetadataOverrides()
	a.openMetadata(k)
	for _, v := range []string{"0", "-1", "10000", "1.5", "2/10", "abc"} {
		a.metadataDraft.number = v
		if err := a.commitMetadata(); err == nil || len(a.MetadataOverrides) != 0 || a.songs[k].Number != 2 {
			t.Fatal("bad track number accepted", v)
		}
	}
}
