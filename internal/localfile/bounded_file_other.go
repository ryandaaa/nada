//go:build !unix

package localfile

import "os"

func OpenBoundedRegularFile(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
