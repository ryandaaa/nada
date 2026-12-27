package app

import (
	"bytes"
	"errors"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedRegularFile37(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "data.txt")
	content := []byte("synthetic UTF-8 fixture")
	if e := os.WriteFile(path, content, 0600); e != nil {
		t.Fatal(e)
	}
	if b, e := localfile.ReadBoundedRegularFile(path, int64(len(content))); e != nil || !bytes.Equal(b, content) {
		t.Fatal(b, e)
	}
	if b, e := localfile.ReadBoundedRegularFile(path, int64(len(content)-1)); !errors.Is(e, localfile.ErrTooLarge) || b != nil {
		t.Fatal("oversized data accepted", len(b), e)
	}
	for _, name := range []string{root, filepath.Join(root, "missing"), "", "//invalid.local/never-access"} {
		if b, e := localfile.ReadBoundedRegularFile(name, 1024); e == nil || b != nil {
			t.Fatal("nonregular path accepted", name, len(b), e)
		}
	}
	wide := filepath.Join(root, "sparse.png")
	f, e := os.Create(wide)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(maxPlaylistCoverFile + 1); e != nil {
		f.Close()
		t.Fatal(e)
	}
	f.Close()
	if b, e := localfile.ReadBoundedRegularFile(wide, maxPlaylistCoverFile); !errors.Is(e, localfile.ErrTooLarge) || b != nil {
		t.Fatal("huge sparse file accepted")
	}
	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(root, "alias.txt")
		if e := os.Symlink(path, link); e != nil {
			t.Skip(e)
		}
		if b, e := localfile.ReadBoundedRegularFile(link, 1024); e == nil || b != nil {
			t.Fatal("final symlink accepted")
		}
	})
}

func TestBoundedRegularFileConcurrentReplacement37(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "cover.png")
	oldPath := filepath.Join(root, "old.png")
	content := []byte("regular fixture")
	if e := os.WriteFile(path, content, 0600); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	data, e := localfile.ReadBoundedRegularFileWith(path, 2048, func(r *os.Root, p string) (*os.File, error) {
		// Same path, size and timestamps, but now a distinct physical file.
		if e := os.Rename(path, oldPath); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, content, 0600); e != nil {
			t.Fatal(e)
		}
		if e := os.Chtimes(path, st.ModTime(), st.ModTime()); e != nil {
			t.Fatal(e)
		}
		return localfile.OpenBoundedRegularFile(r, p)
	})
	if !errors.Is(e, localfile.ErrChanged) || data != nil {
		t.Fatal("same-size replacement passed physical identity", len(data), e)
	}
	data, e = localfile.ReadBoundedRegularFileWith(path, int64(len(content)), func(r *os.Root, p string) (*os.File, error) {
		if e := os.WriteFile(path, append(content, 'x'), 0600); e != nil {
			t.Fatal(e)
		}
		return localfile.OpenBoundedRegularFile(r, p)
	})
	if !errors.Is(e, localfile.ErrTooLarge) || data != nil {
		t.Fatal("file grew beyond initial size", data, e)
	}
}

func TestBoundedLyricsAndMetadataFile37(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lyrics.txt")
	if e := os.WriteFile(path, []byte("Synthetic lyric fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if b, e := readLyricsFile(path); e != nil || string(b) != "Synthetic lyric fixture" {
		t.Fatal(b, e)
	}
	if b, e := readMetadataArtwork(path); e != nil || string(b) != "Synthetic lyric fixture" {
		t.Fatal(b, e)
	}
	if e := os.WriteFile(path, []byte{0xff}, 0600); e != nil {
		t.Fatal(e)
	}
	if b, e := readLyricsFile(path); e == nil || b != nil {
		t.Fatal("invalid UTF-8 accepted")
	}
	for _, reader := range []func(string) ([]byte, error){readLyricsFile, readMetadataArtwork} {
		if b, e := reader(root); e == nil || b != nil {
			t.Fatal("directory accepted")
		}
	}
	link := filepath.Join(root, "alias.txt")
	if e := os.Symlink(path, link); e != nil {
		t.Skip(e)
	}
	for _, reader := range []func(string) ([]byte, error){readLyricsFile, readMetadataArtwork} {
		if b, e := reader(link); e == nil || b != nil {
			t.Fatal("symlink accepted")
		}
	}
}

func TestBoundedRegularFileRootedLinkRace37(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "actual")
	if e := os.Mkdir(real, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(real, "art.png")
	old := filepath.Join(real, "old.png")
	content := []byte("same original file")
	if e := os.WriteFile(path, content, 0600); e != nil {
		t.Fatal(e)
	}
	alias := filepath.Join(dir, "parent-link")
	if e := os.Symlink(real, alias); e != nil {
		t.Skip(e)
	}
	if b, e := localfile.ReadBoundedRegularFile(filepath.Join(alias, "art.png"), 1000); e != nil || !bytes.Equal(b, content) {
		t.Fatal("normal root alias rejected", b, e)
	}
	b, e := localfile.ReadBoundedRegularFileWith(path, 1000, func(r *os.Root, name string) (*os.File, error) {
		if e := os.Rename(path, old); e != nil {
			t.Fatal(e)
		}
		if e := os.Symlink("old.png", path); e != nil {
			t.Skip(e)
		}
		return localfile.OpenBoundedRegularFile(r, name)
	})
	if e == nil || b != nil {
		t.Fatal("substituted final symlink to same inode accepted", b, e)
	}
}
