package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

var (
	errBoundedFileTooLarge   = errors.New("file exceeds the size limit")
	errBoundedFileNotRegular = errors.New("not a regular local file")
	errBoundedFileChanged    = errors.New("file changed while reading")
)

// Read only bounded, regular file content. Normal ancestor aliases (e.g.
// macOS's /var) are permitted; hold the selected parent directory throughout
// to avoid path retargeting and obtain handle-derived FileInfo on Windows.
// No data is read unless before/handle/current signatures all agree and all
// are regular. A final symlink is rejected on either path check. OpenRoot
// confines any racing symlink resolution to the parent; Unix additionally
// opens nonblocking so a FIFO substituted before open cannot hang the UI.
// This is not a full defense against adversarial mutation of the same inode.
func readBoundedRegularFile(path string, limit int64) ([]byte, error) {
	return readBoundedRegularFileWith(path, limit, openBoundedRegularFile)
}

func readBoundedRegularFileWith(path string, limit int64, open func(*os.Root, string) (*os.File, error)) ([]byte, error) {
	if path == "" || os.IsPathSeparator(path[len(path)-1]) || limit < 0 || limit > 64<<20 || uncPath(filepath.ToSlash(path)) {
		return nil, errBoundedFileNotRegular
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(abs)
	if uncPath(filepath.ToSlash(abs)) || base == "." || base == ".." || !filepath.IsLocal(base) {
		return nil, errBoundedFileNotRegular
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	before, err := root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 0 {
		return nil, errBoundedFileNotRegular
	}
	if before.Size() > limit {
		return nil, errBoundedFileTooLarge
	}
	file, err := open(root, base)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() {
		return nil, errBoundedFileNotRegular
	}
	if opened.Size() > limit {
		return nil, errBoundedFileTooLarge
	}
	// Root.OpenFile may internally resolve an intra-root final link. Check
	// both file identity and the final name again BEFORE reading any bytes.
	// A substituted link to the same original inode is still rejected.
	current, err := root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !sameTrackFile(before, opened) || !sameTrackFile(opened, current) {
		return nil, errBoundedFileChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errBoundedFileTooLarge
	}
	if int64(len(data)) != opened.Size() {
		return nil, errBoundedFileChanged
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !sameTrackFile(opened, after) {
		return nil, errBoundedFileChanged
	}
	current, err = root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !sameTrackFile(opened, current) {
		return nil, errBoundedFileChanged
	}
	return data, nil
}
