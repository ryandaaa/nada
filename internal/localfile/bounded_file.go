package localfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrTooLarge   = errors.New("file exceeds the size limit")
	ErrNotRegular = errors.New("not a regular local file")
	ErrChanged    = errors.New("file changed while reading")
)

// Read only bounded, regular file content. Normal ancestor aliases (e.g.
// macOS's /var) are permitted; hold the selected parent directory throughout
// to avoid path retargeting and obtain handle-derived FileInfo on Windows.
// No data is read unless before/handle/current signatures all agree and all
// are regular. A final symlink is rejected on either path check. OpenRoot
// confines any racing symlink resolution to the parent; Unix additionally
// opens nonblocking so a FIFO substituted before open cannot hang the UI.
// This is not a full defense against adversarial mutation of the same inode.
func ReadBoundedRegularFile(path string, limit int64) ([]byte, error) {
	return ReadBoundedRegularFileWith(path, limit, OpenBoundedRegularFile)
}

func ReadBoundedRegularFileWith(path string, limit int64, open func(*os.Root, string) (*os.File, error)) ([]byte, error) {
	if path == "" || os.IsPathSeparator(path[len(path)-1]) || limit < 0 || limit > 64<<20 || IsUNC(filepath.ToSlash(path)) {
		return nil, ErrNotRegular
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(abs)
	if IsUNC(filepath.ToSlash(abs)) || base == "." || base == ".." || !filepath.IsLocal(base) {
		return nil, ErrNotRegular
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
		return nil, ErrNotRegular
	}
	if before.Size() > limit {
		return nil, ErrTooLarge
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
		return nil, ErrNotRegular
	}
	if opened.Size() > limit {
		return nil, ErrTooLarge
	}
	// Root.OpenFile may internally resolve an intra-root final link. Check
	// both file identity and the final name again BEFORE reading any bytes.
	// A substituted link to the same original inode is still rejected.
	current, err := root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !SameTrackFile(before, opened) || !SameTrackFile(opened, current) {
		return nil, ErrChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	if int64(len(data)) != opened.Size() {
		return nil, ErrChanged
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !SameTrackFile(opened, after) {
		return nil, ErrChanged
	}
	current, err = root.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !SameTrackFile(opened, current) {
		return nil, ErrChanged
	}
	return data, nil
}
