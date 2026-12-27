package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"nada/internal/assets"
	"nada/internal/localfile"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Each non-nil field replaces the corresponding original library tag.
// Metadata overrides are private local state: Nada never rewrites audio files.
type metadataOverride struct {
	AlbumArtist *string `json:"albumArtist,omitempty"`
	Disc        *int    `json:"disc,omitempty"`
	Number      *int    `json:"number,omitempty"`
	Title       *string `json:"title,omitempty"`
	Artist      *string `json:"artist,omitempty"`
	Album       *string `json:"album,omitempty"`
	Genre       *string `json:"genre,omitempty"`
	Year        *int    `json:"year,omitempty"`
	Art         string  `json:"art,omitempty"` // validated, content-addressed filename in config
}

func (m metadataOverride) apply(t track) track {
	if m.Title != nil {
		t.Title = *m.Title
	}
	if m.Artist != nil {
		t.Artist = *m.Artist
	}
	if m.Album != nil {
		t.Album = *m.Album
	}
	if m.AlbumArtist != nil {
		t.AlbumArtist = *m.AlbumArtist
	}
	if m.Disc != nil {
		t.Disc = *m.Disc
	}
	if m.Number != nil {
		t.Number = *m.Number
	}
	if m.Genre != nil {
		t.Genre = *m.Genre
	}
	if m.Year != nil {
		t.Year = *m.Year
	}
	return t
}

type metadataEditorState struct {
	musicBrainzState
	metadataArtworkMenuOpen bool
	metadataBase            map[string]track // raw source tags, not edited display values
	metadataDraft           metadataDraft
}

type metadataDraft struct {
	keys                                                         []string
	title, artist, album, albumArtist, genre, year, disc, number string
	art                                                          []byte // only until the edit is saved
	preview                                                      ui.ImageSource
	removeArt                                                    bool
	message                                                      string
}

// Call on freshly scanned raw local tracks, before assigning Telegram tracks.
func (a *app) applyMetadataOverrides() {
	a.metadataBase = make(map[string]track, len(a.songs))
	for k, original := range a.songs {
		a.setOriginalTrack(k, original)
	}
	a.cached = false
}

// Also used by the Telegram index whenever it merges a new raw source value.
func (a *app) setOriginalTrack(k string, original track) {
	if a.metadataBase == nil {
		a.metadataBase = map[string]track{}
	}
	a.metadataBase[k] = original
	a.songs[k] = a.MetadataOverrides[k].apply(original)
}

func (a *app) originalTrack(k string) track {
	if original, ok := a.metadataBase[k]; ok {
		return original
	}
	return a.songs[k]
}

func (a *app) openMetadata(k string) {
	a.cancelMusicBrainz()
	a.metadataArtworkMenuOpen = false
	a.mbChosenRelease = ""
	a.mbChosenAlbum = ""
	d := metadataDraft{}
	if k != "" {
		if _, ok := a.songs[k]; ok {
			d.keys = []string{k}
		}
	} else {
		for _, key := range a.visible() {
			if _, ok := a.songs[key]; ok && a.selected[key] {
				d.keys = append(d.keys, key)
			}
		}
	}
	if len(d.keys) == 0 {
		return
	}
	if len(d.keys) == 1 {
		k = d.keys[0]
		t := a.songs[k]
		d.title, d.artist, d.album, d.albumArtist, d.genre = t.Title, t.Artist, t.Album, t.AlbumArtist, t.Genre
		if t.Disc > 0 {
			d.disc = strconv.Itoa(t.Disc)
		}
		if t.Number > 0 {
			d.number = strconv.Itoa(t.Number)
		}
		if t.Year != 0 {
			d.year = strconv.Itoa(t.Year)
		}
		d.preview, _ = a.metadataArt(k)
		if d.preview == nil && a.Last == k {
			d.preview = a.artwork
		}
		if d.preview == nil && a.detailKey == k {
			d.preview = a.detailArt
		}
		if d.preview == nil {
			path := a.cachedTrackPath(k)
			if path == "" {
				path = k
			}
			if !strings.HasPrefix(path, "tg:") {
				scratch := app{}
				d.preview = scratch.albumArt(path)
			}
		}
		if d.preview == nil {
			d.preview = a.sleeve(t, false)
		}
	}
	a.metadataDraft = d
	a.show("Edit metadata")
}

func (a *app) finishMetadata() {
	a.cancelMusicBrainz()
	a.metadataArtworkMenuOpen = false
	a.mbChosenRelease = ""
	a.mbChosenAlbum = ""
	keys := a.metadataDraft.keys
	a.metadataDraft = metadataDraft{}
	if len(keys) == 1 {
		if _, ok := a.songs[keys[0]]; ok {
			a.detailArt = nil
			a.inspectTrack(keys[0])
			return
		}
	}
	a.show("")
}

const maxMetadataArtwork = 12 << 20

func readMetadataArtwork(path string) ([]byte, error) {
	data, err := localfile.ReadBoundedRegularFile(path, maxMetadataArtwork)
	if err != nil {
		return nil, fmt.Errorf("Choose a regular image file up to 12 MB: %w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("Choose a nonempty image file.")
	}
	return data, nil
}
func validateMetadataArtwork(data []byte) (ui.ImageSource, ui.Color, error) {
	if len(data) == 0 || len(data) > maxMetadataArtwork {
		return nil, ui.Transparent, errors.New("Artwork must be at most 12 MB.")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return nil, ui.Transparent, errors.New("Choose a PNG or JPEG up to 4096 × 4096 pixels (16 MP).")
	}
	im, tint := artworkSample(data)
	if im == nil {
		return nil, ui.Transparent, errors.New("This image could not be decoded.")
	}
	return im, tint, nil
}

func (a *app) storeMetadataArtwork(data []byte) (string, error) {
	if _, _, err := validateMetadataArtwork(data); err != nil {
		return "", err
	}
	if a.dir == "" {
		return "", errors.New("Nada's local settings folder is unavailable.")
	}
	name := fmt.Sprintf("%x.img", sha256.Sum256(data))
	dir := filepath.Join(a.dir, "metadata-art")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	// Atomic replace; a file name derived from its content never points to the
	// user's original image or audio file.
	tmp, err := os.CreateTemp(dir, ".art-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		// Windows may refuse replacing an existing file. The same valid bytes
		// from a previous save are safe to reuse.
		if existing, e := readMetadataArtwork(filepath.Join(dir, name)); e == nil && bytes.Equal(existing, data) {
			return name, nil
		}
		return "", err
	}
	return name, nil
}

func (a *app) metadataArt(k string) (ui.ImageSource, ui.Color) {
	name := a.MetadataOverrides[k].Art
	if len(name) != 68 || !strings.HasSuffix(name, ".img") || strings.Trim(name[:64], "0123456789abcdef") != "" || a.dir == "" {
		return nil, ui.Transparent
	}
	data, err := readMetadataArtwork(filepath.Join(a.dir, "metadata-art", name))
	if err != nil || fmt.Sprintf("%x.img", sha256.Sum256(data)) != name {
		return nil, ui.Transparent
	}
	im, tint, err := validateMetadataArtwork(data)
	if err != nil {
		return nil, ui.Transparent
	}
	return im, tint
}

func metadataString(value, original string) *string {
	if value == original {
		return nil
	}
	return &value
}
func metadataYear(value, original int) *int {
	if value == original {
		return nil
	}
	return &value
}
func metadataEmpty(m metadataOverride) bool {
	return m.Title == nil && m.Artist == nil && m.Album == nil && m.Genre == nil && m.Year == nil && m.AlbumArtist == nil && m.Disc == nil && m.Number == nil && m.Art == ""
}

// Save only after validating the entire edit. In bulk mode empty fields are
// unmodified, avoiding accidental replacement of heterogeneous tags.
func (a *app) commitMetadata() error {
	d := a.metadataDraft
	if len(d.keys) == 0 {
		return errors.New("Choose a track first.")
	}
	if a.dir == "" {
		return errors.New("Nada’s local settings folder is unavailable.")
	}
	bulk := len(d.keys) > 1
	title, artist, album, albumArtist, genre, year, disc, number := strings.TrimSpace(d.title), strings.TrimSpace(d.artist), strings.TrimSpace(d.album), strings.TrimSpace(d.albumArtist), strings.TrimSpace(d.genre), strings.TrimSpace(d.year), strings.TrimSpace(d.disc), strings.TrimSpace(d.number)
	if !bulk && title == "" {
		return errors.New("A title is required.")
	}
	for _, v := range []string{title, artist, album, albumArtist, genre} {
		if len(v) > 1024 {
			return errors.New("Each text field must be at most 1024 bytes.")
		}
	}
	y := 0
	if year != "" {
		var err error
		y, err = strconv.Atoi(year)
		if err != nil || y < 1 || y > 9999 {
			return errors.New("Year must be between 1 and 9999, or blank.")
		}
	}
	parseNumber := func(value, label string) (int, error) {
		if value == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 9999 {
			return 0, fmt.Errorf("%s must be between 1 and 9999, or blank.", label)
		}
		return n, nil
	}
	disk, err := parseNumber(disc, "Disc number")
	if err != nil {
		return err
	}
	n := 0
	if !bulk {
		n, err = parseNumber(number, "Track number")
		if err != nil {
			return err
		}
	}
	for _, k := range d.keys {
		if _, ok := a.songs[k]; !ok {
			return errors.New("A selected track is no longer in the library. Reopen the editor.")
		}
	}
	var art string
	if len(d.art) > 0 {
		var err error
		art, err = a.storeMetadataArtwork(d.art)
		if err != nil {
			return err
		}
	}
	next := maps.Clone(a.MetadataOverrides)
	if next == nil {
		next = map[string]metadataOverride{}
	}
	for _, k := range d.keys {
		original := a.originalTrack(k)
		m := next[k]
		if !bulk {
			m.Title = metadataString(title, original.Title)
		}
		if !bulk || artist != "" {
			m.Artist = metadataString(artist, original.Artist)
		}
		if !bulk || album != "" {
			m.Album = metadataString(album, original.Album)
		}
		if !bulk || albumArtist != "" {
			m.AlbumArtist = metadataString(albumArtist, original.AlbumArtist)
		}
		if !bulk || disc != "" {
			m.Disc = metadataYear(disk, original.Disc)
		}
		// Track sequence is intentionally single-track only.
		if !bulk {
			m.Number = metadataYear(n, original.Number)
		}
		if !bulk || genre != "" {
			m.Genre = metadataString(genre, original.Genre)
		}
		if !bulk || year != "" {
			m.Year = metadataYear(y, original.Year)
		}
		if art != "" {
			m.Art = art
		} else if d.removeArt {
			m.Art = ""
		}
		if metadataEmpty(m) {
			delete(next, k)
		} else {
			next[k] = m
		}
	}
	if err := a.persistMetadata(next, d.keys); err != nil {
		return err
	}
	a.invalidateCollections()
	a.finishMetadata()
	return nil
}

// Persist the proposed overrides first. The same source/display map is
// kept unchanged if the atomic settings write fails.
func (a *app) persistMetadata(next map[string]metadataOverride, keys []string) error {
	if a.dir == "" {
		return errors.New("Nada’s local settings folder is unavailable.")
	}
	previous, oldMessage := a.MetadataOverrides, a.msg
	a.MetadataOverrides, a.msg = next, ""
	a.saveSync()
	if a.msg != "" {
		err := errors.New(a.msg)
		a.MetadataOverrides, a.msg = previous, oldMessage
		return err
	}
	a.msg = oldMessage
	a.invalidateHealth()
	for _, k := range keys {
		if _, ok := a.songs[k]; !ok {
			continue
		}
		original := a.originalTrack(k)
		a.setOriginalTrack(k, original)
		a.refreshMetadataArt(k)
	}
	return nil
}

func (a *app) resetMetadata() {
	next := maps.Clone(a.MetadataOverrides)
	for _, k := range a.metadataDraft.keys {
		delete(next, k)
	}
	if err := a.persistMetadata(next, a.metadataDraft.keys); err != nil {
		a.metadataDraft.message = err.Error()
		return
	}
	a.invalidateCollections()
	a.finishMetadata()
}

func (a *app) refreshMetadataArt(k string) {
	if a.detailKey == k {
		a.detailArt = nil
	}
	if a.Last == k {
		path := a.cachedTrackPath(k)
		if path == "" {
			path = k
		}
		a.loadArt(path)
	}
}

func (s screen) pickMetadataArt() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: s.win, Title: "Choose artwork"})
	if err != nil {
		s.metadataDraft.message = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	data, err := readMetadataArtwork(paths[0])
	if err != nil {
		s.metadataDraft.message = err.Error()
		return
	}
	im, _, err := validateMetadataArtwork(data)
	if err != nil {
		s.metadataDraft.message = err.Error()
		return
	}
	d := &s.metadataDraft
	d.art, d.preview, d.removeArt, d.message = data, im, false, ""
}

func (s screen) metadataEditor() {
	c := s.c
	d := &s.metadataDraft
	if len(d.keys) == 0 {
		s.text("Choose a track to edit.")
		return
	}
	bulk := len(d.keys) > 1
	if s.mbOpen && s.mbScopeValid() {
		s.musicBrainzView()
		return
	}
	ui.Scroll(c.Key("metadata-fields")).Grow(1).Basis(0).Gap(15).Scrollbars(false).Children(func() {
		if bulk {
			s.head(fmt.Sprintf("%d tracks", len(d.keys)))
		}
		if !bulk {
			s.action("Find metadata", s.openMusicBrainz)
		}
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if d.preview != nil {
				ui.Image(c, d.preview).Size(76, 76).Radius(10).Fit(ui.Cover).Label("Artwork preview")
			} else {
				ui.Row(c).Size(76, 76).Radius(10).Background(s.soft).Center().Children(func() { ui.Icon(c, assets.Symbols["Nada"]).Size(26, 26).TextColor(s.mut) })
			}
			ui.Column(c).Grow(1).Basis(0).Gap(5).Children(func() {
				s.metadataArtworkMenu(bulk)
			})
		})
		if bulk {
			ui.Text(c, "Blank fields stay unchanged.").Font("Onest").FontSize(12).TextColor(s.mut)
		}
		field := func(key string, value *string, compact ...bool) {
			col := ui.Column(c.Key("field:" + key)).Gap(5)
			if len(compact) > 0 && compact[0] {
				col.Grow(1).Basis(0)
			}
			col.Children(func() {
				s.text(key).TextColor(s.mut).FontSize(12)
				label := "Track " + strings.ToLower(key)
				if key == "Disc no." {
					label = "Disc number"
				} else if key == "Track no." {
					label = "Track number"
				}
				ui.TextInput(c, value).Label(label).Placeholder(key).Font("Onest").Background(s.soft).TextColor(s.ink).BorderWidth(0).Radius(11).Padding(10, 12).Height(40)
			})
		}
		if !bulk {
			field("Title", &d.title)
		}
		field("Artist", &d.artist)
		field("Album", &d.album)
		field("Album artist", &d.albumArtist)
		field("Genre", &d.genre)
		ui.Row(c).Gap(10).Children(func() {
			field("Year", &d.year, true)
			field("Disc no.", &d.disc, true)
			if !bulk {
				field("Track no.", &d.number, true)
			}
		})
		if !bulk {
			if t, ok := s.songs[d.keys[0]]; ok && t.Quality != [3]string{} {
				ui.Column(c).Gap(5).Children(func() {
					s.text("Audio format").TextColor(s.mut).FontSize(12)
					ui.Row(c).Wrap().Gap(12).Children(func() {
						for _, v := range t.Quality {
							if v != "" {
								s.text(v)
							}
						}
					})
				})
			}
		}
		if d.message != "" {
			ui.Text(c, d.message).Font("Onest").FontSize(13).TextColor(s.ink)
		}
		overridden := false
		for _, k := range d.keys {
			overridden = overridden || !metadataEmpty(s.MetadataOverrides[k])
		}
		if overridden {
			s.action("Reset local overrides", s.resetMetadata)
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.action("Cancel", s.finishMetadata)
		ui.Spacer(c)
		s.option("Save", true, func() {
			if err := s.commitMetadata(); err != nil {
				d.message = err.Error()
			}
		})
	})
}
