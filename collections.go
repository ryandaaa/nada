package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dhowden/tag"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

const collectionsPrefix = "collection:"

type collectionKey struct {
	Kind, Artist, Album string
}
type musicCollection struct {
	key          collectionKey
	name, artist string
	tracks       []string
}
type collectionsState struct {
	baseCollectionsReady, extraCollectionsReady   bool
	collectionsIndex                              map[collectionKey]*musicCollection
	collectionsByKind                             map[string][]*musicCollection
	collectionsEpoch                              uint64
	collectionsArt                                map[string]ui.ImageSource
	collectionsArtOrder                           []string
	collectionsLoading                            map[string]bool
	collectionsActiveLoads                        int
	collectionsReturnPage, collectionsReturnQuery string
	collectionsSearchKind, collectionsSearchQuery string
	collectionsSearchResults                      []*musicCollection
	collectionsSearchStats                        uint64
}

func init() {
	symbols["Artists"] = svg("M12 12a4 4 0 1 0 0-8a4 4 0 0 0 0 8ZM4 21v-2c0-4 4-6 8-6s8 2 8 6v2")
	symbols["Albums"] = svg("M12 22a10 10 0 1 0 0-20a10 10 0 0 0 0 20ZM12 15a3 3 0 1 0 0-6a3 3 0 0 0 0 6Z")
	symbols["Collections back"] = svg("M15 18l-6-6 6-6")
}

func collectionText(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func artistForAlbum(t track) string {
	if v := strings.TrimSpace(t.AlbumArtist); v != "" {
		return v
	}
	return strings.TrimSpace(t.Artist)
}
func artistForTrack(t track) string {
	if v := strings.TrimSpace(t.Artist); v != "" {
		return v
	}
	return strings.TrimSpace(t.AlbumArtist)
}
func collectionLabel(v, fallback string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return fallback
}
func collectionRoute(k collectionKey) string {
	b, _ := json.Marshal(k)
	return collectionsPrefix + base64.RawURLEncoding.EncodeToString(b)
}
func collectionFromPage(page string) (collectionKey, bool) {
	var k collectionKey
	id, ok := strings.CutPrefix(page, collectionsPrefix)
	if !ok || len(id) > 16384 {
		return k, false
	}
	b, e := base64.RawURLEncoding.DecodeString(id)
	if e != nil || json.Unmarshal(b, &k) != nil || !isCollectionKind(k.Kind) {
		return collectionKey{}, false
	}
	if k.Kind == "Artists" && k.Album != "" || isExtraCollectionKind(k.Kind) && !validExtraCollectionKey(k) {
		return collectionKey{}, false
	}
	return k, true
}
func collectionParent(page string) string {
	if isCollectionKind(page) {
		return page
	}
	if k, ok := collectionFromPage(page); ok {
		return k.Kind
	}
	return ""
}

func (a *app) invalidateCollections() {
	a.cached = false
	a.collectionsIndex = nil
	a.collectionsByKind = nil
	a.baseCollectionsReady, a.extraCollectionsReady = false, false
	a.collectionsEpoch++
	a.collectionsSearchKind, a.collectionsSearchQuery, a.collectionsSearchResults = "", "", nil
	a.collectionsArt = nil
	a.collectionsArtOrder = nil
	a.collectionsLoading = nil
	// Keep the active-load count until prior goroutines have completed.
}
func compareCollectionInt(a, b int) int {
	// All non-positive values mean missing. Treating two different negative
	// values as "greater" in both directions invalidates a sort comparator.
	if a <= 0 && b <= 0 || a == b {
		return 0
	}
	if a <= 0 {
		return 1
	}
	if b <= 0 {
		return -1
	}
	if a < b {
		return -1
	}
	return 1
}

type collectionSortRecord struct {
	key, album, owner, title string
	disc, number             int
}

func compareCollectionTracks(kind string, t, u collectionSortRecord) int {
	if kind == "Artists" {
		if c := strings.Compare(t.album, u.album); c != 0 {
			return c
		}
		if c := strings.Compare(t.owner, u.owner); c != 0 {
			return c
		}
	}
	if c := compareCollectionInt(t.disc, u.disc); c != 0 {
		return c
	}
	if c := compareCollectionInt(t.number, u.number); c != 0 {
		return c
	}
	if c := strings.Compare(t.title, u.title); c != 0 {
		return c
	}
	return strings.Compare(t.key, u.key)
}

func (a *app) buildCollections() {
	if a.baseCollectionsReady {
		return
	}
	a.baseCollectionsReady = true
	if a.collectionsIndex == nil {
		a.collectionsIndex = map[collectionKey]*musicCollection{}
	}
	if a.collectionsByKind == nil {
		a.collectionsByKind = map[string][]*musicCollection{}
	}
	seen := make(map[string]bool, len(a.paths))
	// Normalize each source tag once and sort integer references to one
	// scratch record per track. The previous comparator repeatedly copied
	// track structs, looked up maps, and allocated lowercase strings.
	rows := make([]collectionSortRecord, 0, len(a.paths))
	members := map[*musicCollection][]int{}
	insert := func(k collectionKey, name, artist string, i int) {
		g := a.collectionsIndex[k]
		if g == nil {
			g = &musicCollection{key: k, name: name, artist: artist}
			a.collectionsIndex[k] = g
			a.collectionsByKind[k.Kind] = append(a.collectionsByKind[k.Kind], g)
		}
		members[g] = append(members[g], i)
	}
	for _, k := range a.paths {
		if seen[k] {
			continue
		}
		seen[k] = true
		t, ok := a.songs[k]
		if !ok {
			continue
		}
		artist := artistForTrack(t)
		owner, album := artistForAlbum(t), strings.TrimSpace(t.Album)
		ownerKey, albumKey := collectionText(owner), collectionText(album)
		artistKey := ownerKey
		if artist != owner {
			artistKey = collectionText(artist)
		}
		i := len(rows)
		rows = append(rows, collectionSortRecord{key: k, album: albumKey, owner: ownerKey, title: collectionText(t.Title), disc: max(1, t.Disc), number: t.Number})
		insert(collectionKey{Kind: "Artists", Artist: artistKey}, collectionLabel(artist, "Unknown artist"), "", i)
		insert(collectionKey{Kind: "Albums", Artist: ownerKey, Album: albumKey}, collectionLabel(album, "Unknown album"), collectionLabel(owner, "Unknown artist"), i)
	}
	for _, kind := range []string{"Artists", "Albums"} {
		groups := a.collectionsByKind[kind]
		for _, g := range groups {
			indices := members[g]
			slices.SortFunc(indices, func(l, r int) int { return compareCollectionTracks(kind, rows[l], rows[r]) })
			g.tracks = make([]string, len(indices))
			for i, j := range indices {
				g.tracks[i] = rows[j].key
			}
		}
		slices.SortFunc(groups, func(l, r *musicCollection) int {
			// A group's normalized display name equals its key field except
			// for the fallback unknown label, which always sorts last anyway.
			lname, rname := l.key.Artist, r.key.Artist
			if kind == "Albums" {
				lname, rname = l.key.Album, r.key.Album
			}
			if (lname == "") != (rname == "") {
				if lname == "" {
					return 1
				}
				return -1
			}
			if c := strings.Compare(lname, rname); c != 0 {
				return c
			}
			if c := strings.Compare(l.key.Artist, r.key.Artist); c != 0 {
				return c
			}
			return strings.Compare(l.key.Album, r.key.Album)
		})
	}
}

func (a *app) ensureCollectionKind(kind string) {
	if !isExtraCollectionKind(kind) {
		a.buildCollections()
		return
	}
	if a.extraCollectionsReady {
		return
	}
	a.extraCollectionsReady = true
	if a.collectionsIndex == nil {
		a.collectionsIndex = map[collectionKey]*musicCollection{}
	}
	if a.collectionsByKind == nil {
		a.collectionsByKind = map[string][]*musicCollection{}
	}
	groups := buildExtraCollectionsRoots(a.activeLibraryRoots(), a.paths, a.songs)
	for kind, items := range groups {
		a.collectionsByKind[kind] = items
		for _, g := range items {
			a.collectionsIndex[g.key] = g
		}
	}
}
func (a *app) collectionTracks(page string) []string {
	key, ok := collectionFromPage(page)
	if !ok {
		return nil
	}
	a.ensureCollectionKind(key.Kind)
	g := a.collectionsIndex[key]
	if g == nil {
		return nil
	}
	return slices.Clone(g.tracks)
}
func (a *app) collectionTitle(page string) string {
	k, ok := collectionFromPage(page)
	if !ok {
		return page
	}
	a.ensureCollectionKind(k.Kind)
	if g := a.collectionsIndex[k]; g != nil {
		return g.name
	}
	return "Collection unavailable"
}
func (a *app) collectionGroups(kind, query string) []*musicCollection {
	a.ensureCollectionKind(kind)
	key := strings.TrimSpace(query)
	if a.collectionsSearchKind == kind && a.collectionsSearchQuery == key && a.collectionsSearchStats == a.statsEpoch {
		return a.collectionsSearchResults
	}
	groups := a.collectionsByKind[kind]
	q := compileLibrarySearch(query)
	if q.empty() {
		return groups
	}
	var out []*musicCollection
	if q.invalid == "" {
		plain := true
		for _, term := range q.terms {
			if term.field != searchAny {
				plain = false
				break
			}
		}
		for _, g := range groups {
			match := plain && q.matches(track{Title: g.name, Artist: g.artist, Album: g.name}, "", false)
			if !match {
				for _, k := range g.tracks {
					if t, ok := a.songs[k]; ok && q.matchesWithPlays(t, k, a.Likes[k], a.Stats[k].Plays) {
						match = true
						break
					}
				}
			}
			if match {
				out = append(out, g)
			}
		}
	}
	a.collectionsSearchKind, a.collectionsSearchQuery, a.collectionsSearchResults, a.collectionsSearchStats = kind, key, out, a.statsEpoch
	return out
}
func (a *app) openCollection(g *musicCollection) {
	if isCollectionKind(a.page) {
		a.collectionsReturnPage, a.collectionsReturnQuery = a.page, a.query
	}
	a.nav(collectionRoute(g.key))
}
func (a *app) backToCollections(parent string) {
	query := ""
	if parent == a.collectionsReturnPage {
		query = a.collectionsReturnQuery
	}
	a.nav(parent)
	a.query = query
}

const collectionCoverCacheSize = 48
const collectionCoverWorkers = 2

// A cover request uses a private scratch app. It never touches shared
// settings from a worker or sends any information to a media service.
// Keep cached artwork small, even if an embedded cover is very large.
// Decode is bounded by squareImage's dimension and pixel limits; the final
// thumbnail is at most 320 × 320 (48 entries ≈ 19 MiB of raw pixels).
func collectionThumbnail(data []byte) ui.ImageSource {
	im := squareImage(data)
	if im == nil {
		return nil
	}
	r := im.Bounds()
	side := min(320, r.Dx(), r.Dy())
	if side <= 0 {
		return nil
	}
	if r.Dx() == side && r.Dy() == side {
		return ui.NewBitmap(im)
	}
	scaled := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), im, r, draw.Src, nil)
	return ui.NewBitmap(scaled)
}
func loadCollectionArtwork(path, dir, key string, override metadataOverride) (out ui.ImageSource) {
	defer func() { recover() }()
	name := override.Art
	if len(name) == 68 && strings.HasSuffix(name, ".img") && strings.Trim(name[:64], "0123456789abcdef") == "" && dir != "" {
		if data, e := readMetadataArtwork(filepath.Join(dir, "metadata-art", name)); e == nil && fmt.Sprintf("%x.img", sha256.Sum256(data)) == name {
			if thumb := collectionThumbnail(data); thumb != nil {
				return thumb
			}
		}
	}
	if path == "" || strings.HasPrefix(path, "tg:") {
		return nil
	}
	f, e := os.Open(path)
	if e != nil {
		return nil
	}
	defer f.Close()
	if m, e := tag.ReadFrom(f); e == nil {
		if p := m.Picture(); p != nil && len(p.Data) < 24<<20 {
			return collectionThumbnail(p.Data)
		}
	}
	return nil
}

func (a *app) rememberCollectionArtwork(key string, img ui.ImageSource) {
	if a.collectionsArt == nil {
		a.collectionsArt = map[string]ui.ImageSource{}
	}
	if _, ok := a.collectionsArt[key]; ok {
		return
	}
	if len(a.collectionsArtOrder) >= collectionCoverCacheSize {
		delete(a.collectionsArt, a.collectionsArtOrder[0])
		a.collectionsArtOrder = a.collectionsArtOrder[1:]
	}
	a.collectionsArt[key] = img
	a.collectionsArtOrder = append(a.collectionsArtOrder, key)
}

func (a *app) collectionArtwork(g *musicCollection, allowLoad bool) ui.ImageSource {
	if len(g.tracks) == 0 {
		return nil
	}
	k := g.tracks[0]
	t := a.songs[k]
	// Reuse the live player's actual artwork or already-inspected cover.
	if k == a.Last && a.artwork != nil {
		return a.artwork
	}
	if k == a.detailKey && a.detailArt != nil {
		return a.detailArt
	}
	fallback := a.sleeve(t, false)
	if cover, ok := a.collectionsArt[k]; ok {
		if cover != nil {
			return cover
		}
		return fallback
	}
	// ui.List supplies only visible tile rows. Start no more than two
	// native embedded-art decodes in the background; headless test renders
	// use the six bundled local fallback covers.
	if !allowLoad || a.libraryRootUnavailable(k) || a.win == nil || a.collectionsActiveLoads >= collectionCoverWorkers || a.collectionsLoading[k] {
		return fallback
	}
	path := k
	if v := a.cachedTrackPath(k); v != "" {
		path = v
	}
	override, dir := a.MetadataOverrides[k], a.dir
	if strings.HasPrefix(path, "tg:") && override.Art == "" {
		return fallback
	}
	if a.collectionsLoading == nil {
		a.collectionsLoading = map[string]bool{}
	}
	a.collectionsLoading[k] = true
	a.collectionsActiveLoads++
	epoch := a.collectionsEpoch
	go func() {
		img := loadCollectionArtwork(path, dir, k, override)
		mygo.RunOnMain(func() {
			a.collectionsActiveLoads--
			if a.collectionsEpoch == epoch {
				delete(a.collectionsLoading, k)
				if !a.libraryRootUnavailable(k) {
					a.rememberCollectionArtwork(k, img)
				}
			}
			a.refresh()
		})
	}()
	return fallback
}

func collectionGridDimensions(width float32) (int, float32) {
	cols := min(6, max(1, int((width+16)/190)))
	return cols, min(250, max(80, (width-float32(cols-1)*16)/float32(cols)))
}
func (s screen) collectionGrid() bool {
	if s.extraCollectionList() {
		return true
	}
	if s.page != "Artists" && s.page != "Albums" {
		return false
	}
	c := s.c
	groups := s.collectionGroups(s.page, s.query)
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		s.head(s.page)
		s.text(fmt.Sprintf("%d", len(groups))).TextColor(s.mut).FontSize(13)
		ui.Spacer(c)
	})
	if len(groups) == 0 {
		if len(s.paths) == 0 {
			s.text("No music in your library yet.").TextColor(s.mut)
			s.action("Choose music folder", s.folder)
		} else {
			s.text("No matching collections.").TextColor(s.mut)
		}
		return true
	}
	cols, width := collectionGridDimensions(s.contentW - 64 - 8)
	rowHeight := width + 74
	if s.page == "Albums" {
		rowHeight = width + 94
	}
	rows := (len(groups) + cols - 1) / cols
	s.list.Header = nil
	first, last := s.list.Visible()
	ui.List(c.Key("collections:"+s.page), &s.list, rows, func(row int) {
		ui.Row(c).Height(rowHeight).Gap(16).AlignItems(ui.Start).Children(func() {
			for _, g := range groups[row*cols : min((row+1)*cols, len(groups))] {
				s.collectionTile(g, width, row >= first && row <= last && row-first < collectionCoverCacheSize/cols)
			}
		})
	}).Grow(1).Basis(0)
	return true
}
func (s screen) collectionTile(g *musicCollection, width float32, allowLoad bool) {
	c := s.c
	label := "Artist " + g.name
	if g.key.Kind == "Albums" {
		label = "Album " + g.name + " by " + g.artist
	}
	b := ui.Column(c.Key(collectionRoute(g.key))).Width(width).Gap(7).Focusable().Cursor(ui.CursorPointer).Label(label).OnClick(func() { s.openCollection(g) })
	amount := b.Animate("lift", flag(b.Hovered() || b.FocusVisible()), 155*time.Millisecond)
	b.Children(func() {
		clip := ui.Row(c).Size(width, width).Radius(14).Clip().Background(s.soft).Center()
		clip.Children(func() {
			if img := s.collectionArtwork(g, allowLoad); img != nil {
				ui.Image(c, img).Size(width, width).Fit(ui.Cover).Scale(1+.025*amount, 1+.025*amount)
			} else {
				ui.Icon(c, symbols[g.key.Kind]).Size(38, 38).TextColor(s.mut)
			}
		})
		s.text(g.name).Font("Onest Bold").FontSize(15)
		if g.artist != "" {
			s.text(g.artist).TextColor(s.mut).FontSize(12)
		}
		s.text(countLabel(len(g.tracks))).TextColor(s.mut).FontSize(12)
	})
}

func (s screen) collectionHeading() bool {
	key, ok := collectionFromPage(s.page)
	if !ok {
		return false
	}
	c := s.c
	s.ensureCollectionKind(key.Kind)
	g := s.collectionsIndex[key]
	s.button("Collections back", "Back to "+strings.ToLower(key.Kind), false, func() { s.backToCollections(key.Kind) })
	if g == nil {
		s.head("Collection unavailable")
		return true
	}
	ui.Row(c).Wrap().Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Grow(1).Basis(0).Children(func() {
			if !isExtraCollectionKind(key.Kind) {
				if img := s.collectionArtwork(g, true); img != nil {
					ui.Image(c, img).Size(64, 64).Radius(10).Fit(ui.Cover).Label("Collection artwork")
				}
			}
			ui.Column(c).Grow(1).Basis(0).Gap(5).Children(func() {
				s.head(g.name)
				if g.artist != "" {
					s.text(g.artist).TextColor(s.mut).FontSize(13)
				}
				s.text(countLabel(len(g.tracks))).TextColor(s.mut).FontSize(12)
			})
		})
		if len(s.selected) > 0 {
			s.action(fmt.Sprintf("Add %d to playlist", len(s.selected)), func() { s.openPicker("") })
			s.action("Edit metadata", func() { s.openMetadata("") })
		} else if len(s.visible()) > 0 {
			label := "Play all"
			if s.query != "" {
				label = "Play results"
			}
			s.option(label, true, func() {
				if tracks := s.visible(); len(tracks) > 0 {
					s.play(tracks[0])
				}
			})
		}
	})
	return true
}
