package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"nada/internal/localfile"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const folderCollectionKind = "Folders"
const genreCollectionKind = "Genres"

func collectionDigest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func validCollectionDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'f' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// Folder identity is purely lexical: the same logical path used by Nada's
// scanner, not the target of a symlink. Outside-root explicit tracks share a
// separate group rather than exposing an absolute parent directory in routes.
func folderCollectionKey(root, key string) (collectionKey, string, bool) {
	if strings.HasPrefix(key, "tg:") || localfile.IsUNC(key) || !filepath.IsAbs(key) || strings.ContainsRune(key, 0) {
		return collectionKey{}, "", false
	}
	k := collectionKey{Kind: folderCollectionKind, Album: "outside"}
	if root == "" || localfile.IsUNC(root) || !filepath.IsAbs(root) {
		return k, "", true
	}
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(key))
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return k, "", true
	}
	parent := filepath.Dir(relative)
	if parent == "." {
		k.Album = "root"
		return k, "", true
	}
	relativeParent := filepath.ToSlash(parent)
	k.Album = "subfolder"
	k.Artist = collectionDigest(relativeParent)
	return k, relativeParent, true
}

// Choose the deepest configured logical root (overlap is rejected in the
// current settings UI, but legacy state may contain nested roots).
func extraFolderRoot(roots []string, key string) string {
	owner := ""
	for _, root := range roots {
		if root == "" || localfile.IsUNC(root) || !filepath.IsAbs(root) {
			continue
		}
		if rel, e := filepath.Rel(root, key); e == nil && filepath.IsLocal(rel) && rel != "." && len(root) > len(owner) {
			owner = root
		}
	}
	return owner
}

func multiFolderCollectionKey(roots []string, key string) (collectionKey, string, string, bool) {
	owner := extraFolderRoot(roots, key)
	k, rel, ok := folderCollectionKey(owner, key)
	if !ok {
		return k, "", "", false
	}
	if len(roots) > 1 && owner != "" {
		// Include selected logical root in the opaque digest so identical
		// relative paths from distinct roots do not coalesce or leak paths.
		k.Artist = collectionDigest(filepath.Clean(owner) + "\x00" + rel)
		if k.Album == "root" {
			k.Album = "multi-root"
		} else {
			k.Album = "subfolder"
		}
	}
	label := extraRootLabel(roots, owner)
	return k, rel, label, true
}

func extraRootLabel(roots []string, owner string) string {
	if len(roots) <= 1 || owner == "" {
		return ""
	}
	label := filepath.Base(owner)
	// Equal basename roots get deterministic visible ordinal suffixes.
	count, ordinal := 0, 0
	for _, root := range roots {
		if filepath.Base(root) == label {
			count++
			if root == owner {
				ordinal = count
			}
		}
	}
	if count > 1 {
		label += fmt.Sprintf(" (%d)", ordinal)
	}
	return label
}

func genreCollectionKey(genre string) collectionKey {
	normalized := librarySearchFold(strings.TrimSpace(genre))
	k := collectionKey{Kind: genreCollectionKind, Artist: normalized}
	// Route payloads are bounded and cannot carry pathological large/control
	// tags. Digest identity remains distinct from normal literal genres.
	if len(normalized) > 1024 || !utf8.ValidString(normalized) || strings.IndexFunc(normalized, unicode.IsControl) >= 0 {
		k.Artist = collectionDigest(normalized)
		k.Album = "digest"
	}
	return k
}
func validExtraCollectionKey(k collectionKey) bool {
	switch k.Kind {
	case folderCollectionKind:
		switch k.Album {
		case "root", "outside":
			return k.Artist == ""
		case "subfolder", "multi-root":
			return validCollectionDigest(k.Artist)
		}
	case genreCollectionKind:
		if k.Album == "digest" {
			return validCollectionDigest(k.Artist)
		}
		return k.Album == "" && len(k.Artist) <= 1024 && utf8.ValidString(k.Artist) && strings.IndexFunc(k.Artist, unicode.IsControl) < 0 && k.Artist == librarySearchFold(strings.TrimSpace(k.Artist))
	}
	return false
}

type extraCollectionTrack struct {
	key, filename, artist, album, title string
	disc, number                        int
}
type extraCollectionGroup struct {
	g     *musicCollection
	order string
	rows  []int
}

func compareExtraCollectionTracks(kind string, a, b extraCollectionTrack) int {
	if kind == folderCollectionKind {
		if cmp := strings.Compare(a.filename, b.filename); cmp != 0 {
			return cmp
		}
	} else {
		if cmp := strings.Compare(a.artist, b.artist); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.album, b.album); cmp != 0 {
			return cmp
		}
		if cmp := compareCollectionInt(a.disc, b.disc); cmp != 0 {
			return cmp
		}
		if cmp := compareCollectionInt(a.number, b.number); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.title, b.title); cmp != 0 {
			return cmp
		}
	}
	return strings.Compare(a.key, b.key)
}

// The caller owns the returned immutable groups and caches them alongside
// Artists/Albums. This work is linear in indexed tracks before sorting,
// allocates one scratch record per unique track, and performs no I/O.
func buildExtraCollections(root string, paths []string, songs map[string]track) map[string][]*musicCollection {
	var roots []string
	if root != "" {
		roots = []string{root}
	}
	return buildExtraCollectionsRoots(roots, paths, songs)
}

func buildExtraCollectionsRoots(roots []string, paths []string, songs map[string]track) map[string][]*musicCollection {
	result := map[string][]*musicCollection{}
	groups := map[collectionKey]*extraCollectionGroup{}
	kinds := map[string][]*extraCollectionGroup{}
	rows := make([]extraCollectionTrack, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	type membership struct {
		key                   collectionKey
		name, subtitle, order string
	}
	// Bound memoization even for unusual libraries with a distinct parent
	// or genre per track. Common albums require only one path digest.
	folderMemo := map[string]membership{}
	genreMemo := map[string]membership{}
	const memoLimit = 4096
	add := func(k collectionKey, name, subtitle, order string, i int) {
		entry := groups[k]
		if entry == nil {
			entry = &extraCollectionGroup{g: &musicCollection{key: k, name: name, artist: subtitle}, order: order}
			groups[k] = entry
			kinds[k.Kind] = append(kinds[k.Kind], entry)
		} else if k.Kind == genreCollectionKind && name < entry.g.name {
			// Canonically equivalent, differently capitalized tags use a
			// representative independent of scanner iteration order.
			entry.g.name = name
		}
		entry.rows = append(entry.rows, i)
	}
	for _, key := range paths {
		if seen[key] {
			continue
		}
		seen[key] = true
		t, ok := songs[key]
		if !ok {
			continue
		}
		// The application has local and Telegram sources. Never classify a
		// URL/UNC entry from a malformed index as a local folder.
		if localfile.IsUNC(key) || !filepath.IsAbs(key) && m3uHasScheme(key) && !strings.HasPrefix(key, "tg:") {
			continue
		}
		i := len(rows)
		rows = append(rows, extraCollectionTrack{key: key, filename: librarySearchFold(filepath.Base(key)), artist: librarySearchFold(artistForTrack(t)), album: librarySearchFold(strings.TrimSpace(t.Album)), title: librarySearchFold(strings.TrimSpace(t.Title)), disc: max(1, t.Disc), number: t.Number})
		if filepath.IsAbs(key) && !strings.ContainsRune(key, 0) {
			parent := filepath.Dir(key)
			m, exists := folderMemo[parent]
			if !exists {
				if folder, rel, rootLabel, valid := multiFolderCollectionKey(roots, key); valid {
					m.key = folder
					switch folder.Album {
					case "root":
						m.name = "Music folder"
					case "multi-root":
						m.name = rootLabel
						m.subtitle = "Music folder"
						m.order = librarySearchFold(rootLabel)
					case "outside":
						m.name = "Outside music folder"
					default:
						m.name = filepath.Base(filepath.FromSlash(rel))
						m.subtitle = rel
						if rootLabel != "" {
							m.subtitle = rootLabel + "/" + rel
						}
						m.order = librarySearchFold(m.subtitle)
					}
					if len(folderMemo) < memoLimit {
						folderMemo[parent] = m
					}
				}
			}
			if m.key.Kind != "" {
				add(m.key, m.name, m.subtitle, m.order, i)
			}
		}
		genre := strings.TrimSpace(t.Genre)
		m, exists := genreMemo[genre]
		if !exists {
			m.key = genreCollectionKey(genre)
			m.order = librarySearchFold(genre)
			label := collectionLabel(genre, "Unknown genre")
			// Prevent malformed tags making collection rows enormous.
			label = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, label)
			if utf8.RuneCountInString(label) > 256 {
				n := 0
				for pos := range label {
					if n == 256 {
						label = label[:pos] + "…"
						break
					}
					n++
				}
			}
			m.name = label
			if len(genreMemo) < memoLimit {
				genreMemo[genre] = m
			}
		}
		add(m.key, m.name, m.subtitle, m.order, i)
	}
	for kind, list := range kinds {
		slices.SortFunc(list, func(a, b *extraCollectionGroup) int {
			if kind == folderCollectionKind {
				rank := func(k collectionKey) int {
					switch k.Album {
					case "root", "multi-root":
						return 0
					case "outside":
						return 2
					default:
						return 1
					}
				}
				if n := rank(a.g.key) - rank(b.g.key); n != 0 {
					return n
				}
			} else {
				if (a.g.key.Artist == "") != (b.g.key.Artist == "") {
					if a.g.key.Artist == "" {
						return 1
					}
					return -1
				}
			}
			if c := strings.Compare(a.order, b.order); c != 0 {
				return c
			}
			if c := strings.Compare(a.g.key.Artist, b.g.key.Artist); c != 0 {
				return c
			}
			return strings.Compare(a.g.key.Album, b.g.key.Album)
		})
		out := make([]*musicCollection, 0, len(list))
		for _, entry := range list {
			slices.SortFunc(entry.rows, func(l, r int) int { return compareExtraCollectionTracks(kind, rows[l], rows[r]) })
			entry.g.tracks = make([]string, len(entry.rows))
			for j, i := range entry.rows {
				entry.g.tracks[j] = rows[i].key
			}
			out = append(out, entry.g)
		}
		result[kind] = out
	}
	return result
}
