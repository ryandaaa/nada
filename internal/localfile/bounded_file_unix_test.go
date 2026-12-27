//go:build unix

package localfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBoundedFileFIFO37(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-file")
	if e := unix.Mkfifo(path, 0600); e != nil {
		t.Skip(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := ReadBoundedRegularFile(path, 1000)
		done <- e
	}()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("FIFO accepted")
		}
	case <-time.After(time.Second):
		t.Fatal("regular-only reader blocked on FIFO")
	}
	// Also exercise the race-protection opener directly. O_NONBLOCK means no
	// writer is needed and the handle is immediately identifiable as a FIFO.
	direct := make(chan error, 1)
	go func() {
		root, e := os.OpenRoot(filepath.Dir(path))
		if e != nil {
			direct <- e
			return
		}
		defer root.Close()
		f, e := OpenBoundedRegularFile(root, filepath.Base(path))
		if e == nil {
			defer f.Close()
			info, e := f.Stat()
			if e == nil && info.Mode().IsRegular() {
				direct <- os.ErrInvalid
				return
			}
			direct <- e
			return
		}
		direct <- e
	}()
	select {
	case e := <-direct:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("race-protection opener blocked on substituted FIFO")
	}

}
