package localfile

import (
	"io/fs"
	"os"
	"strings"
)

func SameTrackFile(a, b fs.FileInfo) bool {
	return a != nil && b != nil && a.Size() == b.Size() &&
		a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode() &&
		os.SameFile(a, b)
}

func IsUNC(path string) bool {
	return strings.HasPrefix(path, "//") || strings.HasPrefix(path, "\\\\")
}
