package app

import (
	"bytes"
	"encoding/binary"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"image/png"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
)

func TestLibrary(t *testing.T) {
	root := t.TempDir()
	// Navigation/search needs playable rows, not zero-byte placeholders.
	// The codec integration tests separately exercise real MP3 and FLAC.
	for _, name := range []string{"Drift.WAV", "After Hours.wav", "Stillwater.wav"} {
		if err := os.WriteFile(filepath.Join(root, name), silence(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"invalid.mp3", "invalid.flac", "skip.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp("")
	a.Root = root
	a.paths, a.songs, _ = scan(root)
	if len(a.paths) != 3 {
		t.Fatal(a.paths)
	}
	a.query = "dRif"
	if len(a.visible()) != 1 {
		t.Fatal("filter")
	}
	a.query = ""
	assets.RegisterFonts()
	tt := ui.NewTester(a.view, 1160, 760)
	if dir := os.Getenv("NADA_RENDER"); dir != "" {
		f, e := os.Create(filepath.Join(dir, "Library.png"))
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = png.Encode(f, tt.Image()); e != nil {
			t.Fatal(e)
		}
	}
	for _, label := range []string{"Sidebar", "Theme", "Liked Songs"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !a.Slim || !a.Dark || a.page != "Liked Songs" {
		t.Fatal("navigation")
	}
}
func silence() []byte {
	b := make([]byte, 16044)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]uint32{4: 16036, 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 1048578, 40: 16000} {
		binary.LittleEndian.PutUint32(b[i:], v)
	}
	return b
}
func TestDecode(t *testing.T) {
	p, e := audio.OpenStream(bytes.NewReader(silence()))
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if p.Duration().Seconds() != 1 {
		t.Fatal(p.Duration())
	}
}
