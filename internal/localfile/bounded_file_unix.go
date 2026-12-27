//go:build unix

package localfile

import (
	"os"

	"golang.org/x/sys/unix"
)

func OpenBoundedRegularFile(root *os.Root, name string) (*os.File, error) {
	// A FIFO substituted between Lstat and open must not block. Parent
	// confinement and before/after identity checks prevent reading a
	// substituted symlink; Root may resolve symlinks inside the root.
	return root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
}
