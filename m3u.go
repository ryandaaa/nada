package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

const (
	maxM3UBytes   = 8 << 20
	maxM3ULine    = 64 << 10
	maxM3UEntries = 50000
)

type m3uReport struct {
	total, accepted, duplicates, unsupported, unavailable int
}

func (r m3uReport) summary(verb string) string {
	return fmt.Sprintf("%s %d tracks. Skipped %d duplicates, %d unsupported, %d unavailable.",
		verb, r.accepted, r.duplicates, r.unsupported, r.unavailable)
}

func m3uExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".m3u" || ext == ".m3u8"
}

// M3U is a line-based UTF-8 list. Extended metadata is deliberately not
// imported: Nada's indexed tags and local overrides remain authoritative.
func readM3UReferences(r io.Reader) ([]string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxM3UBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxM3UBytes {
		return nil, errors.New("playlist exceeds 8 MiB")
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(raw) {
		return nil, errors.New("playlist is not valid UTF-8")
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), maxM3ULine)
	var refs []string
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if len(refs) >= maxM3UEntries {
			return nil, fmt.Errorf("playlist exceeds %d entries", maxM3UEntries)
		}
		// Keep filenames containing significant whitespace intact. A
		// trimmed fallback is offered only if the original has no match.
		refs = append(refs, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("could not read playlist: %w", err)
	}
	return refs, nil
}

func uncPath(path string) bool {
	return strings.HasPrefix(path, "//") || strings.HasPrefix(path, "\\\\")
}

func m3uHasScheme(s string) bool {
	head, _, colon := strings.Cut(s, ":")
	if !colon || head == "" {
		return false
	}
	for i, r := range head {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.') {
			continue
		}
		return false
	}
	return true
}

// Classify before any filesystem lookup. Only a local path or a file URI
// with no remote host, userinfo, query or fragment is eligible.
func m3uLocalReference(base, value string) (string, bool) {
	if value == "" || strings.ContainsAny(value, "\x00\r\n") || uncPath(value) {
		return "", false
	}
	if strings.HasPrefix(strings.ToLower(value), "file:") {
		u, err := url.Parse(value)
		if err != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
			u.Host != "" && !strings.EqualFold(u.Host, "localhost") || u.Path == "" {
			return "", false
		}
		value = u.Path
		if runtime.GOOS == "windows" && len(value) > 2 && value[0] == '/' &&
			filepath.VolumeName(filepath.FromSlash(value[1:])) != "" {
			value = value[1:]
		}
		if !filepath.IsAbs(filepath.FromSlash(value)) {
			return "", false
		}
	} else if m3uHasScheme(value) && !(runtime.GOOS == "windows" && filepath.IsAbs(filepath.FromSlash(value))) {
		return "", false
	}
	if uncPath(value) || strings.ContainsAny(value, "\x00\r\n") {
		return "", false
	}
	value = filepath.FromSlash(value)
	if filepath.VolumeName(value) != "" && !filepath.IsAbs(value) {
		return "", false // drive-relative paths on Windows
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(base, value)
	}
	abs, err := filepath.Abs(value)
	if err != nil || uncPath(abs) {
		return "", false
	}
	return filepath.Clean(abs), true
}

// Match paths against the local index before stat; arbitrary external
// paths referenced in a playlist are never opened, stat'ed or fetched.
type m3uLocalIndex map[string]string

func buildM3ULocalIndex(a *app) m3uLocalIndex {
	index := m3uLocalIndex{}
	for _, k := range a.paths {
		if _, exists := a.songs[k]; !exists || a.libraryRootUnavailable(k) || uncPath(k) || m3uHasScheme(k) &&
			!(runtime.GOOS == "windows" && filepath.IsAbs(k)) || !musicFile(k) {
			continue
		}
		abs, err := filepath.Abs(k)
		if err == nil && !uncPath(abs) {
			if _, set := index[filepath.Clean(abs)]; !set {
				index[filepath.Clean(abs)] = k
			}
		}
	}
	return index
}

func m3uTrackAvailable(key string) bool {
	info, err := os.Lstat(key)
	return err == nil && info.Mode().IsRegular()
}

func (idx m3uLocalIndex) resolve(base, ref string) (key string, supported bool) {
	values := []string{ref}
	if trimmed := strings.TrimSpace(ref); trimmed != ref {
		values = append(values, trimmed)
	}
	// Relative playlists copied from Windows often contain backslash
	// separators. Try the literal path first to preserve Unix filenames.
	if runtime.GOOS != "windows" && strings.Contains(ref, "\\") && !uncPath(strings.TrimSpace(ref)) {
		values = append(values, strings.ReplaceAll(strings.TrimSpace(ref), "\\", "/"))
	}
	for _, value := range values {
		abs, ok := m3uLocalReference(base, value)
		if !ok {
			continue
		}
		supported = true
		if k, ok := idx[abs]; ok {
			return k, true
		}
	}
	// A remote URI padded with whitespace is still an unsupported URI,
	// unless that literal filename actually matched the local index.
	if trimmed := strings.TrimSpace(ref); trimmed != ref {
		if _, ok := m3uLocalReference(base, trimmed); !ok {
			return "", false
		}
	}
	return "", supported
}

func parseM3U(r io.Reader, base string, index m3uLocalIndex) ([]string, m3uReport, error) {
	refs, err := readM3UReferences(r)
	if err != nil {
		return nil, m3uReport{}, err
	}
	report := m3uReport{total: len(refs)}
	seen := map[string]bool{}
	var songs []string
	for _, ref := range refs {
		key, supported := index.resolve(base, ref)
		switch {
		case !supported:
			report.unsupported++
		case key == "":
			report.unavailable++
		case seen[key]:
			report.duplicates++
		case !m3uTrackAvailable(key):
			report.unavailable++
		default:
			seen[key] = true
			songs = append(songs, key)
			report.accepted++
		}
	}
	return songs, report, nil
}

func cleanPlaylistName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name))
	if name == "" {
		name = "Imported playlist"
	}
	runes := []rune(name)
	if len(runes) > 120 {
		name = string(runes[:120])
	}
	return name
}

func uniquePlaylistImportName(path string, existing []playlist) string {
	base := filepath.Base(path)
	base = cleanPlaylistName(strings.TrimSuffix(base, filepath.Ext(base)))
	used := map[string]bool{}
	for _, p := range existing {
		used[strings.ToLower(strings.TrimSpace(p.Name))] = true
	}
	name := base
	for n := 2; used[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s (%d)", base, n)
	}
	return name
}

// The selected local playlist is read in full, with strict bounds, before
// creating anything. An all-skipped playlist leaves state unchanged.
func validM3USelectedPath(path string) bool {
	return m3uExtension(path) && !uncPath(path) && (!m3uHasScheme(path) ||
		runtime.GOOS == "windows" && filepath.IsAbs(path))
}

func (a *app) importM3UFile(path string) (m3uReport, error) {
	if !validM3USelectedPath(path) {
		return m3uReport{}, errors.New("choose a local .m3u or .m3u8 file")
	}
	info, err := os.Stat(path)
	if err != nil {
		return m3uReport{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxM3UBytes {
		return m3uReport{}, errors.New("choose a regular playlist file no larger than 8 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return m3uReport{}, err
	}
	defer f.Close()
	keys, report, err := parseM3U(f, filepath.Dir(path), buildM3ULocalIndex(a))
	if err != nil || len(keys) == 0 {
		return report, err
	}
	name := uniquePlaylistImportName(path, a.Lists)
	a.Lists = append(a.Lists, playlist{Name: name, Songs: keys, Offset: .5})
	a.LastList = name
	a.nav("list:" + name)
	a.msg = report.summary("Imported")
	a.save()
	return report, nil
}

func m3uExtInfo(t track) string {
	name := t.Title
	if t.Artist != "" {
		name = t.Artist + " - " + name
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	runes := []rune(name)
	if len(runes) > 1024 {
		name = string(runes[:1024])
	}
	seconds := int64(-1)
	if t.Length > 0 {
		seconds = int64(t.Length.Seconds())
	}
	return fmt.Sprintf("#EXTINF:%d,%s\n", seconds, name)
}

func exportedM3UPath(base, abs string) (string, bool) {
	line := filepath.ToSlash(abs)
	if rel, err := filepath.Rel(base, abs); err == nil {
		line = filepath.ToSlash(rel)
		if !strings.HasPrefix(line, "../") {
			line = "./" + line
		}
	}
	return line, utf8.ValidString(line) && !strings.ContainsAny(line, "\r\n\x00") && len(line) < maxM3ULine-1
}

func (a *app) buildM3U(path string, p *playlist) ([]byte, m3uReport, error) {
	if p == nil {
		return nil, m3uReport{}, errors.New("no playlist selected")
	}
	keys := a.playlistKeys(p)
	if len(keys) > maxM3UEntries {
		return nil, m3uReport{}, fmt.Errorf("playlist exceeds %d entries", maxM3UEntries)
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, m3uReport{}, err
	}
	report := m3uReport{total: len(keys)}
	idx := buildM3ULocalIndex(a)
	seen := map[string]bool{}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, key := range keys {
		if uncPath(key) || m3uHasScheme(key) && !(runtime.GOOS == "windows" && filepath.IsAbs(key)) {
			report.unsupported++
			continue
		}
		abs, err := filepath.Abs(key)
		if err != nil || !musicFile(key) {
			report.unsupported++
			continue
		}
		k, indexed := idx[filepath.Clean(abs)]
		if !indexed || !m3uTrackAvailable(k) {
			report.unavailable++
			continue
		}
		if seen[k] {
			report.duplicates++
			continue
		}
		line, ok := exportedM3UPath(base, abs)
		if !ok {
			report.unsupported++
			continue
		}
		metadata := m3uExtInfo(a.songs[k])
		if b.Len()+len(metadata)+len(line)+1 > maxM3UBytes {
			return nil, m3uReport{}, errors.New("export would exceed 8 MiB")
		}
		b.WriteString(metadata)
		b.WriteString(line)
		b.WriteByte('\n')
		seen[k] = true
		report.accepted++
	}
	return []byte(b.String()), report, nil
}

// Write only to the path explicitly selected in Save. Existing regular
// files are replaced from a synced sibling temporary file (the native Save
// dialog requests overwrite confirmation). Never follow a destination
// symlink, and never clobber a destination that appeared during export.
func writeM3UFile(path string, data []byte) error {
	existing, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if existing != nil && !existing.Mode().IsRegular() {
		return errors.New("destination is not a regular file")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".nada-m3u-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if existing == nil {
		// A hard link publishes a completely written new file without
		// replacing one another program created after the Save dialog.
		if err := os.Link(tmp, path); err == nil {
			return nil
		}
		// Some filesystems do not support hard links. An exclusive create
		// still refuses to overwrite anything at the selected path.
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		created, _ := out.Stat()
		if _, err = out.Write(data); err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil && created != nil {
			if current, statErr := os.Lstat(path); statErr == nil && os.SameFile(created, current) {
				_ = os.Remove(path)
			}
		}
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(existing, current) ||
		current.Size() != existing.Size() || !current.ModTime().Equal(existing.ModTime()) {
		return errors.New("destination changed during export; try again")
	}
	return os.Rename(tmp, path)
}

func (a *app) exportM3UFile(path string, p *playlist) (m3uReport, error) {
	if !validM3USelectedPath(path) {
		return m3uReport{}, errors.New("choose a local destination ending in .m3u or .m3u8")
	}
	data, report, err := a.buildM3U(path, p)
	if err != nil || report.accepted == 0 {
		return report, err
	}
	return report, writeM3UFile(path, data)
}

func m3uFilters() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: "M3U playlists", Extensions: []string{"m3u", "m3u8"}}}
}

func safePlaylistFilename(name string) string {
	name = strings.TrimRight(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, cleanPlaylistName(name)), " .")
	if name == "" || name == "." || name == ".." {
		name = "Playlist"
	}
	reserved := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	switch reserved {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		name = "Playlist " + name
	}
	for len(name) > 180 {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	return strings.TrimRight(name, " .") + ".m3u8"
}

func (a *app) importM3U() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win, Title: "Import playlist", ButtonLabel: "Import",
		Filters: m3uFilters(),
	})
	if err != nil {
		a.msg = err.Error()
	} else if len(paths) > 0 && paths[0] != "" {
		report, err := a.importM3UFile(paths[0])
		if err != nil {
			a.msg = "Could not import playlist: " + err.Error()
		} else if report.accepted == 0 {
			a.msg = report.summary("Imported")
		}
	}
	a.refresh()
}

func (a *app) exportM3U(p *playlist) {
	if p == nil {
		return
	}
	// Keep the selected playlist stable across the native dialog.
	selected := playlist{Name: p.Name, Songs: append([]string(nil), a.playlistKeys(p)...)}
	home, _ := os.UserHomeDir()
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: "Export playlist", ButtonLabel: "Export",
		DefaultPath: filepath.Join(home, safePlaylistFilename(selected.Name)),
		Filters:     m3uFilters(), CreateDirectories: true,
	})
	if err != nil {
		a.msg = err.Error()
	} else if path != "" {
		report, err := a.exportM3UFile(path, &selected)
		if err != nil {
			a.msg = "Could not export playlist: " + err.Error()
		} else {
			a.msg = report.summary("Exported")
		}
	}
	a.refresh()
}
