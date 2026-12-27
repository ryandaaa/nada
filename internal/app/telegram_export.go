package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"nada/internal/media"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio/mp4"
)

const maxTelegramCopyBytes int64 = 512 << 20
const telegramCopyChunk = 256 << 10
const telegramCopyTimeout = 5 * time.Minute
const telegramCopyShutdownWait = 2 * time.Second

var (
	errTelegramCopyCache  = errors.New("The verified cached audio is no longer available.")
	errTelegramCopyFormat = errors.New("The cached file's audio format is unknown or does not match its extension.")
	errTelegramCopyExists = errors.New("A file already exists at that destination. Choose another name.")
	errTelegramCopyFolder = errors.New("This folder cannot create a safe non-overwriting copy. Choose another folder.")
)

type telegramExportSource struct {
	dir, key, path, extension string
	account                   int64
	record                    telegramRecord
	info, cacheInfo           os.FileInfo // handle-derived identities, never lazy pathname FileInfo
}
type telegramExportDestination struct {
	path, parent string
	info         os.FileInfo
}

// The root is held across staging/commit, so temporary-file cleanup
// still targets the selected directory if its path is renamed/replaced.
// Shared guard serializes main-thread commit and worker cancellation.
type telegramExportRoot struct {
	mu   sync.Mutex
	root *os.Root
}
type telegramExportStage struct {
	target telegramExportDestination
	temp   string // random basename, relative to held parent handle
	info   os.FileInfo
	guard  *telegramExportRoot
}
type telegramExportCompletion struct {
	stage telegramExportStage
	err   error
}
type telegramExportJob struct {
	source              telegramExportSource
	client              *tdClient // app-thread identity only; not passed to worker
	ctx                 context.Context
	cancel              context.CancelFunc
	result              chan telegramExportCompletion
	done                chan struct{}
	canceled, completed bool
}
type telegramExportState struct{ telegramExportJob *telegramExportJob }

func telegramExportExtension(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".wav", ".mp3", ".flac", ".ogg", ".opus", ".m4a", ".aac", ".aif", ".aiff", ".aifc":
		return ext
	default:
		return ""
	}
}

// Telegram often provides no codec metadata before playback. If present,
// it must agree with the actual cached extension, never choose a new
// suffix to disguise unknown data. Bytes are checked independently below.
func telegramExportMetadataMatches(ext, format string) bool {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		return true
	}
	switch ext {
	case ".wav":
		return format == "wav" || format == "wave"
	case ".mp3":
		return format == "mp3"
	case ".flac":
		return format == "flac"
	case ".ogg":
		return format == "ogg" || format == "vorbis" || format == "opus"
	case ".opus":
		return format == "opus" || format == "ogg"
	case ".m4a":
		return format == "m4a" || format == "mp4" || format == "alac" || format == "flac" || format == "aac"
	case ".aac":
		return format == "aac"
	case ".aif", ".aiff", ".aifc":
		return format == "aif" || format == "aiff" || format == "aifc"
	default:
		return false
	}
}

// This reads only the current authenticated account's exact catalog
// entry, not a generic path from a track or stale cache map. No TDLib
// requests, playback operations, or library mutations occur here.
func (a *app) captureTelegramExport(key string) (telegramExportSource, error) {
	t := &a.tg
	if a.dir == "" || t.client == nil || t.state != "Ready" || t.accountID <= 0 || t.accountID > tgMaxTDID || t.catalog.Account != t.accountID {
		return telegramExportSource{}, errTelegramCopyCache
	}
	r, ok := t.catalog.Records[key]
	if !ok || r.RemoteHTTP || !validTGChat(r.ChatID) || !validTGMessage(r.MessageID) || telegramTrackKey(r.ChatID, r.MessageID) != key || t.catalog.source(r.ChatID) == nil {
		return telegramExportSource{}, errTelegramCopyCache
	}
	path := cachedTGRecordPath(a.dir, r)
	if path == "" {
		return telegramExportSource{}, errTelegramCopyCache
	}
	if r.CacheSize > maxTelegramCopyBytes {
		return telegramExportSource{}, errors.New("Cached audio exceeds the 512 MiB local-copy limit.")
	}
	root, cacheInfo, info, err := openTelegramExportCache(a.dir, r, path)
	if err != nil {
		return telegramExportSource{}, errTelegramCopyCache
	}
	defer root.Close()
	ext := telegramExportExtension(path)
	if ext == "" || !telegramExportMetadataMatches(ext, r.Track.Quality[0]) {
		return telegramExportSource{}, errTelegramCopyFormat
	}
	return telegramExportSource{dir: a.dir, key: key, path: path, extension: ext, account: t.accountID, record: r, info: info, cacheInfo: cacheInfo}, nil
}
func sameTelegramExportSource(a, b telegramExportSource) bool {
	x, y := a.record, b.record
	return a.account == b.account && a.key == b.key && a.path == b.path && a.extension == b.extension &&
		x.ChatID == y.ChatID && x.MessageID == y.MessageID && x.Size == y.Size && x.UniqueID == y.UniqueID &&
		x.CacheRel == y.CacheRel && x.CacheSize == y.CacheSize && x.CacheModified == y.CacheModified &&
		strings.EqualFold(strings.TrimSpace(x.Track.Quality[0]), strings.TrimSpace(y.Track.Quality[0])) &&
		a.info != nil && b.info != nil && os.SameFile(a.info, b.info) &&
		a.cacheInfo != nil && b.cacheInfo != nil && os.SameFile(a.cacheInfo, b.cacheInfo)
}

func telegramCopySafeName(title, ext string) string {
	title = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, title))
	title = strings.TrimRight(title, " .")
	if strings.HasSuffix(strings.ToLower(title), ext) {
		title = title[:len(title)-len(ext)]
	}
	if title == "" || title == "." || title == ".." {
		title = "Telegram audio"
	}
	for len(title) > 180 {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	title = strings.TrimRight(title, " .")
	if title == "" {
		title = "Telegram audio"
	}
	reserved := strings.ToUpper(strings.SplitN(title, ".", 2)[0])
	switch reserved {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		title = "Audio " + title
	}
	return title + ext
}

func telegramExportTarget(src telegramExportSource, destination string) (telegramExportDestination, error) {
	if destination == "" || strings.ContainsRune(destination, 0) || !utf8.ValidString(destination) {
		return telegramExportDestination{}, errors.New("Choose a valid destination.")
	}
	path, err := filepath.Abs(destination)
	if err != nil {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	ext := filepath.Ext(path)
	if ext == "" {
		path += src.extension
	} else if strings.ToLower(ext) != src.extension {
		return telegramExportDestination{}, fmt.Errorf("Use %s; Nada copies bytes without converting audio.", src.extension)
	}
	name := filepath.Base(path)
	if name == "" || name == "." || name == ".." {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return telegramExportDestination{}, errors.New("Choose a filename without control characters.")
		}
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	config, err := filepath.EvalSymlinks(src.dir)
	if err != nil {
		return telegramExportDestination{}, errTelegramCopyCache
	}
	config, err = filepath.Abs(config)
	if err != nil || withinRoot(config, parent) {
		return telegramExportDestination{}, errors.New("Choose a folder outside Nada's configuration and cache.")
	}
	root, st, err := openTelegramExportDirectory(parent)
	if err != nil {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	defer root.Close()
	path = filepath.Join(parent, name)
	if _, err := root.Lstat(name); err == nil {
		return telegramExportDestination{}, errTelegramCopyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return telegramExportDestination{}, errTelegramCopyFolder
	}
	return telegramExportDestination{path: path, parent: parent, info: st}, nil
}

// Sniff only a bounded header, including an optional ID3 offset. Export
// preserves the original suffix and bytes; it never converts, labels an
// executable as audio, or substitutes an inferred extension for unknown.
func telegramCopyHeaderMatches(f *os.File, ext string, size int64, format string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	format = strings.ToLower(strings.TrimSpace(format))
	var h [64]byte
	n, _ := f.ReadAt(h[:], 0)
	b := h[:n]
	if len(b) >= 10 && string(b[:3]) == "ID3" && (ext == ".mp3" || ext == ".flac" || ext == ".aac") {
		var skip int64
		for _, v := range b[6:10] {
			if v&0x80 != 0 {
				return false
			}
			skip = skip<<7 | int64(v)
		}
		offset := 10 + skip
		if b[5]&0x10 != 0 && b[3] == 4 {
			offset += 10
		}
		if offset < 10 || offset >= size {
			return false
		}
		n, _ = f.ReadAt(h[:], offset)
		b = h[:n]
	}
	switch ext {
	case ".wav":
		return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE"
	case ".flac":
		return len(b) >= 4 && string(b[:4]) == "fLaC"
	case ".mp3":
		return len(b) >= 4 && b[0] == 0xff && b[1]&0xe0 == 0xe0 && b[1]&0x06 == 0x02 && b[1]&0x18 != 0x08 && b[2]&0xf0 != 0xf0 && b[2]&0x0c != 0x0c
	case ".aac":
		return len(b) >= 7 && b[0] == 0xff && b[1]&0xf6 == 0xf0
	case ".ogg", ".opus":
		if len(b) < 28 || string(b[:4]) != "OggS" || b[4] != 0 {
			return false
		}
		// Locate the first complete packet after the Ogg segment table.
		segments := int(b[26])
		if segments == 0 {
			return false
		}
		offset := int64(27 + segments)
		var codec [8]byte
		if _, err := f.ReadAt(codec[:], offset); err != nil {
			return false
		}
		if ext == ".opus" || format == "opus" {
			return string(codec[:]) == "OpusHead"
		}
		if format == "vorbis" {
			return string(codec[:7]) == "\x01vorbis"
		}
		return string(codec[:]) == "OpusHead" || string(codec[:7]) == "\x01vorbis" || string(codec[:5]) == "\x7fFLAC"
	case ".m4a":
		if len(b) < 12 || string(b[4:8]) != "ftyp" || media.CheckMP4HeaderBounds(f, size) != nil {
			return false
		}
		t, err := mp4.ReadTrack(f, size)
		if err != nil || t.Fragmented {
			return false
		}
		switch format {
		case "alac":
			return t.Codec == "alac"
		case "flac":
			return t.Codec == "fLaC"
		case "aac":
			return t.Codec == "mp4a"
		default:
			return t.Codec == "alac" || t.Codec == "fLaC" || t.Codec == "mp4a" || t.Codec == "Opus"
		}
	case ".aif", ".aiff":
		return len(b) >= 12 && string(b[:4]) == "FORM" && string(b[8:12]) == "AIFF"
	case ".aifc":
		return len(b) >= 12 && string(b[:4]) == "FORM" && string(b[8:12]) == "AIFC"
	default:
		return false
	}
}

// os.Lstat commonly returns a lazy pathname FileInfo on Windows: its
// file ID is looked up only at the first SameFile call, possibly after a
// replacement. Root.Stat/Lstat instead obtains identity from an opened
// handle immediately, and avoids reopening a live path with share=0.
func openTelegramExportDirectory(path string) (*os.Root, os.FileInfo, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errTelegramCopyFolder
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, errTelegramCopyFolder
	}
	info, err := root.Stat(".")
	if err != nil || !info.IsDir() {
		root.Close()
		return nil, nil, errTelegramCopyFolder
	}
	// A final symlink (even one targeting our held directory) is not a
	// valid replacement for the real selected/cache directory.
	st, err = os.Lstat(path)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		root.Close()
		return nil, nil, errTelegramCopyFolder
	}
	return root, info, nil
}

// Return rooted, handle-derived identities of the exact cache directory
// and its validated regular file. The existing catalog/relative-path
// checks still apply; root-relative checks also refuse nested symlinks.
// No media contents are read by this metadata probe.
func openTelegramExportCache(dir string, record telegramRecord, path string) (*os.Root, os.FileInfo, os.FileInfo, error) {
	if path == "" || path != cachedTGRecordPath(dir, record) {
		return nil, nil, nil, errTelegramCopyCache
	}
	base, err := filepath.Abs(filepath.Join(dir, "telegram", "cache"))
	if err != nil {
		return nil, nil, nil, errTelegramCopyCache
	}
	root, cacheInfo, err := openTelegramExportDirectory(base)
	if err != nil {
		return nil, nil, nil, errTelegramCopyCache
	}
	fail := func() (*os.Root, os.FileInfo, os.FileInfo, error) {
		root.Close()
		return nil, nil, nil, errTelegramCopyCache
	}
	var info os.FileInfo
	relative := ""
	parts := strings.Split(record.CacheRel, string(filepath.Separator))
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return fail()
		}
		relative = filepath.Join(relative, part)
		info, err = root.Lstat(relative)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return fail()
		}
		if i < len(parts)-1 && !info.IsDir() {
			return fail()
		}
	}
	if info == nil || !info.Mode().IsRegular() || info.Size() != record.CacheSize || info.ModTime().UnixNano() != record.CacheModified ||
		record.Size > 0 && info.Size() != record.Size || cachedTGRecordPath(dir, record) != path {
		return fail()
	}
	return root, cacheInfo, info, nil
}
func telegramExportSourceValid(src telegramExportSource) bool {
	root, cacheInfo, info, err := openTelegramExportCache(src.dir, src.record, src.path)
	if err != nil {
		return false
	}
	defer root.Close()
	return src.info != nil && src.cacheInfo != nil && os.SameFile(cacheInfo, src.cacheInfo) && os.SameFile(info, src.info)
}
func openTelegramExportParent(target telegramExportDestination) (*os.Root, error) {
	root, info, err := openTelegramExportDirectory(target.parent)
	if err != nil {
		return nil, errTelegramCopyFolder
	}
	if target.info == nil || !os.SameFile(info, target.info) {
		root.Close()
		return nil, errTelegramCopyFolder
	}
	return root, nil
}
func telegramExportParentValid(target telegramExportDestination) bool {
	root, err := openTelegramExportParent(target)
	if err != nil {
		return false
	}
	root.Close()
	return true
}

func telegramExportRootMatches(root *os.Root, target telegramExportDestination) bool {
	if root == nil || target.info == nil {
		return false
	}
	st, err := root.Stat(".")
	return err == nil && st.IsDir() && os.SameFile(st, target.info)
}
func syncTelegramExportRoot(root *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func removeTelegramExportRootEntry(root *os.Root, name string, identity os.FileInfo) bool {
	if root == nil || identity == nil || name == "" || filepath.Base(name) != name {
		return false
	}
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, identity) {
		return false
	}
	return root.Remove(name) == nil
}
func removeTelegramExportOwned(stage telegramExportStage) {
	g := stage.guard
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.root == nil {
		return
	}
	// Cleanup the exact attempt-owned inode by its rooted name, not the
	// original path (which could now refer to a different directory).
	if removeTelegramExportRootEntry(g.root, stage.temp, stage.info) {
		_ = syncTelegramExportRoot(g.root)
	}
	_ = g.root.Close()
	g.root = nil
}
func createTelegramExportTemp(root *os.Root) (*os.File, string, error) {
	for range 8 {
		var entropy [16]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			return nil, "", err
		}
		name := ".nada-copy-" + hex.EncodeToString(entropy[:]) + ".part"
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return f, name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("could not reserve private copy file")
}

func stageTelegramExport(ctx context.Context, src telegramExportSource, target telegramExportDestination) (stage telegramExportStage, err error) {
	if err = ctx.Err(); err != nil {
		return
	}
	if src.record.CacheSize <= 0 || src.record.CacheSize > maxTelegramCopyBytes || !telegramExportSourceValid(src) {
		return stage, errTelegramCopyCache
	}
	root, err := openTelegramExportParent(target)
	if err != nil {
		return stage, errTelegramCopyFolder
	}
	stage = telegramExportStage{target: target, guard: &telegramExportRoot{root: root}}
	success := false
	defer func() {
		if !success {
			removeTelegramExportOwned(stage)
		}
	}()
	if !telegramExportRootMatches(root, target) || !telegramExportParentValid(target) {
		return stage, errTelegramCopyFolder
	}
	name := filepath.Base(target.path)
	if _, e := root.Lstat(name); e == nil {
		return stage, errTelegramCopyExists
	} else if !errors.Is(e, os.ErrNotExist) {
		return stage, errTelegramCopyFolder
	}
	// Open through a freshly verified cache handle, rather than following
	// a pathname after validation. Recheck both root and file identity
	// against the handle-derived capture, then the actual opened file.
	cacheRoot, cacheInfo, sourceInfo, err := openTelegramExportCache(src.dir, src.record, src.path)
	if err != nil {
		return stage, errTelegramCopyCache
	}
	defer cacheRoot.Close()
	if src.cacheInfo == nil || src.info == nil || !os.SameFile(cacheInfo, src.cacheInfo) || !os.SameFile(sourceInfo, src.info) {
		return stage, errTelegramCopyCache
	}
	f, err := cacheRoot.Open(src.record.CacheRel)
	if err != nil {
		return stage, errTelegramCopyCache
	}
	defer f.Close()
	identity, err := f.Stat()
	if err != nil || !identity.Mode().IsRegular() || !os.SameFile(identity, src.info) || identity.Size() != src.record.CacheSize || identity.ModTime().UnixNano() != src.record.CacheModified {
		return stage, errTelegramCopyCache
	}
	// Do not consume content until the rooted path still identifies
	// this regular file (including intermediate symlink rejection).
	if !telegramExportSourceValid(src) {
		return stage, errTelegramCopyCache
	}
	if !telegramCopyHeaderMatches(f, src.extension, identity.Size(), src.record.Track.Quality[0]) {
		return stage, errTelegramCopyFormat
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return stage, errTelegramCopyCache
	}
	if err = ctx.Err(); err != nil {
		return
	}
	// Check the selected location again before creating anything. Even
	// if its path changes subsequently, this handle cannot target the
	// replacement directory, and cleanup remains anchored to the old one.
	if !telegramExportParentValid(target) {
		return stage, errTelegramCopyFolder
	}
	out, temp, err := createTelegramExportTemp(root)
	if err != nil {
		return stage, errTelegramCopyFolder
	}
	defer out.Close()
	stage.temp = temp
	stage.info, err = out.Stat()
	if err != nil {
		return stage, errTelegramCopyFolder
	}
	buf := make([]byte, telegramCopyChunk)
	remaining := src.record.CacheSize
	for remaining > 0 {
		if err = ctx.Err(); err != nil {
			return
		}
		want := int(min(remaining, int64(len(buf))))
		n, e := io.ReadFull(f, buf[:want])
		if e != nil || n != want {
			return stage, errTelegramCopyCache
		}
		n, e = out.Write(buf[:want])
		if e != nil || n != want {
			return stage, errTelegramCopyFolder
		}
		remaining -= int64(want)
		// A renamed/replaced selected folder invalidates the attempt.
		// Check periodically while copying, not merely before publishing.
		if (src.record.CacheSize-remaining)%(16*telegramCopyChunk) == 0 && !telegramExportParentValid(target) {
			return stage, errTelegramCopyFolder
		}
	}
	var extra [1]byte
	if n, e := f.Read(extra[:]); n != 0 || e != io.EOF {
		return stage, errTelegramCopyCache
	}
	final, err := f.Stat()
	if err != nil || !os.SameFile(final, src.info) || final.Size() != src.record.CacheSize || final.ModTime().UnixNano() != src.record.CacheModified || !telegramExportSourceValid(src) {
		return stage, errTelegramCopyCache
	}
	if err = ctx.Err(); err != nil {
		return
	}
	if !telegramExportParentValid(target) {
		return stage, errTelegramCopyFolder
	}
	if err = out.Sync(); err != nil {
		return stage, errTelegramCopyFolder
	}
	if err = out.Close(); err != nil {
		return stage, errTelegramCopyFolder
	}
	if err = ctx.Err(); err != nil {
		return
	}
	if !telegramExportParentValid(target) {
		return stage, errTelegramCopyFolder
	}
	success = true
	return stage, nil
}

// Commit only on the app thread, after account/cache revalidation. The
// same-directory hardlink publishes a complete file atomically and fails
// for every preexisting destination (including symlinks and aliases).
// Filesystems lacking hardlinks get a safe explicit failure, not a
// clobbering rename or an unguarded fallback.
func commitTelegramExport(ctx context.Context, stage telegramExportStage, expectedSize int64) (warning bool, err error) {
	g := stage.guard
	if g == nil {
		return false, errTelegramCopyFolder
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	root := g.root
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !telegramExportRootMatches(root, stage.target) || !telegramExportParentValid(stage.target) {
		return false, errTelegramCopyFolder
	}
	info, err := root.Lstat(stage.temp)
	if err != nil || !info.Mode().IsRegular() || stage.info == nil || !os.SameFile(info, stage.info) || info.Size() != expectedSize {
		return false, errTelegramCopyFolder
	}
	name := filepath.Base(stage.target.path)
	if err = ctx.Err(); err != nil {
		return false, err
	}
	if err = root.Link(stage.temp, name); err != nil {
		if _, e := root.Lstat(name); e == nil {
			return false, errTelegramCopyExists
		}
		return false, errTelegramCopyFolder
	}
	dest, err := root.Lstat(name)
	if err != nil || !dest.Mode().IsRegular() || !os.SameFile(dest, stage.info) || dest.Size() != expectedSize {
		// A concurrently replaced path cannot safely be deleted.
		return false, errors.New("Destination changed during save. Verify the chosen file.")
	}
	// The link may have succeeded in the original directory just as its
	// pathname changed. Never present that as a save at the selected path.
	// Roll back only our exact newly created link using the rooted handle.
	// Compare the visible selected-path destination through a new root
	// handle, not a lazy Windows pathname identity.
	visibleRoot, pathErr := openTelegramExportParent(stage.target)
	var actual os.FileInfo
	if pathErr == nil {
		actual, pathErr = visibleRoot.Lstat(name)
		visibleRoot.Close()
	}
	if pathErr != nil || actual == nil || !actual.Mode().IsRegular() || !os.SameFile(actual, stage.info) || !telegramExportParentValid(stage.target) {
		if removeTelegramExportRootEntry(root, name, stage.info) {
			_ = syncTelegramExportRoot(root)
		}
		return false, errors.New("Destination folder changed during save. Choose it again.")
	}
	// Link succeeded in the selected directory. A directory sync failure
	// is a durability warning, not permission to remove a complete copy.
	return syncTelegramExportRoot(root) != nil, nil
}

func (a *app) telegramExportNotice(message string) {
	a.msg = message
	a.notice = message
	a.until = time.Now().Add(4 * time.Second)
	a.refresh()
}
func (a *app) beginTelegramExport(src telegramExportSource, client *tdClient, target telegramExportDestination) bool {
	if a.telegramExportJob != nil {
		a.telegramExportNotice("Finish or cancel the current local copy first.")
		return false
	}
	current, err := a.captureTelegramExport(src.key)
	if err != nil || a.tg.client != client || !sameTelegramExportSource(src, current) {
		a.telegramExportNotice(errTelegramCopyCache.Error())
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), telegramCopyTimeout)
	j := &telegramExportJob{source: src, client: client, ctx: ctx, cancel: cancel, result: make(chan telegramExportCompletion, 1), done: make(chan struct{})}
	a.telegramExportJob = j
	a.telegramExportNotice("Saving local copy…")
	go func() {
		defer close(j.done)
		stage, err := stageTelegramExport(ctx, src, target)
		j.result <- telegramExportCompletion{stage: stage, err: err}
		if err != nil {
			return
		}
		defer removeTelegramExportOwned(stage)
		// App thread either commits or cancels. This also cleans staged
		// data when the application closes before consuming the result.
		<-ctx.Done()
	}()
	return true
}
func (a *app) cancelTelegramExport() {
	if j := a.telegramExportJob; j != nil && !j.completed && !j.canceled {
		j.canceled = true
		j.cancel()
		a.telegramExportNotice("Local copy canceled.")
	}
}
func (a *app) cancelTelegramExportIfStale() {
	j := a.telegramExportJob
	if j == nil || j.completed || j.canceled {
		return
	}
	current, err := a.captureTelegramExport(j.source.key)
	if err != nil || a.tg.client != j.client || !sameTelegramExportSource(j.source, current) {
		a.cancelTelegramExport()
	}
}
func (a *app) stopTelegramExport() {
	if j := a.telegramExportJob; j != nil {
		j.cancel()
		timer := time.NewTimer(telegramCopyShutdownWait)
		select {
		case <-j.done:
			timer.Stop()
		case <-timer.C:
			// A stuck filesystem syscall cannot be interrupted portably.
			// No worker ever touches app/UI state; it still cleans only its
			// private part file if the syscall returns before process exit.
		}
		a.telegramExportJob = nil
	}
}
func (a *app) pollTelegramExport() {
	j := a.telegramExportJob
	if j == nil {
		return
	}
	if j.completed {
		select {
		case <-j.done:
			a.telegramExportJob = nil
		default:
		}
		return
	}
	a.cancelTelegramExportIfStale()
	select {
	case result := <-j.result:
		j.completed = true
		defer j.cancel()
		if j.canceled {
			return
		}
		if result.err != nil || j.ctx.Err() != nil {
			message := "Local copy canceled or timed out."
			if result.err != nil && !errors.Is(result.err, context.Canceled) && !errors.Is(result.err, context.DeadlineExceeded) {
				message = result.err.Error()
			}
			a.telegramExportNotice(message)
			return
		}
		current, err := a.captureTelegramExport(j.source.key)
		if err != nil || a.tg.client != j.client || !sameTelegramExportSource(j.source, current) {
			a.telegramExportNotice(errTelegramCopyCache.Error())
			return
		}
		warning, err := commitTelegramExport(j.ctx, result.stage, j.source.record.CacheSize)
		if err != nil {
			a.telegramExportNotice(err.Error())
			return
		}
		if warning {
			a.telegramExportNotice("Local copy saved; disk sync could not be verified.")
			return
		}
		a.telegramExportNotice("Local copy saved.")
	default:
	}
}

func (a *app) saveTelegramLocalCopy(key string) {
	src, err := a.captureTelegramExport(key)
	if err != nil {
		a.telegramExportNotice(err.Error())
		return
	}
	if a.telegramExportJob != nil {
		a.telegramExportNotice("Finish or cancel the current local copy first.")
		return
	}
	if a.win == nil {
		return
	}
	client := a.tg.client
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.win, Type: mygo.MessageInfo, Title: "Save local copy",
		Message: "This file will remain on your computer after Telegram sign-out.",
		Detail:  "Nada copies existing cached audio without downloading or converting it. No playback or import is started. Watched music folders may index the copy.",
		Buttons: []string{"Choose destination", "Cancel"}, DefaultButton: 0, CancelButton: 1,
	})
	if err != nil || r.Button != 0 {
		return
	}
	current, err := a.captureTelegramExport(key)
	if err != nil || a.tg.client != client || !sameTelegramExportSource(src, current) {
		a.telegramExportNotice(errTelegramCopyCache.Error())
		return
	}
	home, _ := os.UserHomeDir()
	title := src.record.Track.Title
	if t, ok := a.songs[key]; ok && t.Title != "" {
		title = t.Title
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: "Save local copy", ButtonLabel: "Save",
		DefaultPath:       filepath.Join(home, telegramCopySafeName(title, src.extension)),
		Filters:           []mygo.FileFilter{{Name: "Original audio (" + src.extension + ")", Extensions: []string{strings.TrimPrefix(src.extension, ".")}}},
		CreateDirectories: true,
	})
	if err != nil {
		a.telegramExportNotice(errTelegramCopyFolder.Error())
		return
	}
	if path == "" {
		return
	}
	target, err := telegramExportTarget(src, path)
	if err != nil {
		a.telegramExportNotice(err.Error())
		return
	}
	a.beginTelegramExport(src, client, target)
}
