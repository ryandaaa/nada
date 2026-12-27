package app

import (
	"context"
	"nada/internal/testutil"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAdditionalCodecLibraryAdmission30(t *testing.T) {
	root := t.TempDir()
	copyTo := func(src, name string) string {
		t.Helper()
		b, e := os.ReadFile(src)
		if e != nil {
			t.Fatal(e)
		}
		p := filepath.Join(root, name)
		if e = os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	aiff := copyTo(testutil.MakeSilentCodec(t, "aiff", "pcm_s24be"), "test.aiff")
	alac := copyTo(testutil.MakeSilentCodec(t, "m4a", "alac"), "lossless.m4a")
	flac := copyTo(testutil.MakeSilentCodec(t, "mp4", "flac", "-strict", "experimental"), "flac-in-mp4.m4a")
	aac := copyTo(testutil.MakeSilentCodec(t, "m4a", "aac"), "unsupported.m4a")
	invalid := filepath.Join(root, "broken.aifc")
	if e := os.WriteFile(invalid, []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	paths, songs, err := scan(root)
	if err != nil || len(paths) != 3 || songs[aiff].Quality[0] != "AIFF" || songs[alac].Quality[0] != "ALAC" || songs[flac].Quality[0] != "FLAC" {
		t.Fatal("incorrect library admission", paths, songs, err)
	}
	if _, ok := songs[aac]; ok {
		t.Fatal("AAC falsely advertised")
	}
	prior, result := updateLibraryIndex(context.Background(), root, nil, false, readTrack)
	if result.err != nil || len(result.paths) != 3 || result.unsupported != 2 || len(prior) != 5 {
		t.Fatal("unsupported files not cached/filtered", result)
	}
	count := 0
	_, again := updateLibraryIndex(context.Background(), root, prior, false, func(path string) track { count++; return readTrack(path) })
	if count != 0 || again.unsupported != 2 || len(again.paths) != 3 {
		t.Fatal("unchanged unsupported files repeatedly decoded", count, again)
	}
	app := newApp("")
	app.paths = paths
	app.songs = songs
	app.query = "format:m4a"
	app.page = "Library"
	if len(app.filter()) != 2 {
		t.Fatal("container search failed", app.filter())
	}
	app.query = "format:alac"
	if len(app.filter()) != 1 || app.filter()[0] != alac {
		t.Fatal("codec search failed", app.filter())
	}
	for _, p := range []string{aiff, alac, flac} {
		if !app.playCollection([]string{p}, p) || app.player == nil || app.trackDuration() < 200*time.Millisecond {
			t.Fatal("real codec player failed", p, app.msg)
		}
		app.toggle()
		app.seekTo(100 * time.Millisecond)
		if !gaplessNear(app.trackPosition(), 100*time.Millisecond) {
			t.Fatal("seek failed", p, app.trackPosition())
		}
		w, e := readWaveform(context.Background(), p)
		if e != nil || w.duration < 200*time.Millisecond || len(w.peaks) == 0 {
			t.Fatal("waveform failed", p, e)
		}
		app.close()
	}
	if _, e := openEQPlayer(aac, nil); e == nil {
		t.Fatal("unsupported AAC decoder admitted")
	}
}
