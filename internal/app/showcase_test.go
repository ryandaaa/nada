package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Actual native toolkit renders using explicitly fictitious track information
// and already bundled local photographs; not a user library or a mockup.
func TestNadaShowcase(t *testing.T) {
	dir := os.Getenv("NADA_SHOWCASE")
	if dir == "" {
		t.Skip("screenshot export only")
	}
	assets.RegisterFonts()
	a := newApp("")
	a.NoOnlineArt = true
	a.Root = filepath.Join(string(filepath.Separator), "Music")
	demo := []struct {
		name, artist, album, genre, ext string
		seconds                         int
	}{
		{"Daybreak", "Mira Vale", "Stillwater", "Indie", "flac", 243},
		{"Quiet Horizon", "Haven", "Altitude", "Ambient", "wav", 312},
		{"Slow Motion", "Arden", "Sunfade", "Electronic", "mp3", 198},
		{"Northern Lights", "Haven", "Altitude", "Ambient", "flac", 284},
		{"Forest Lines", "Runa", "In Bloom", "Indie", "flac", 215},
		{"Tidal", "Low Coast", "Oceans", "Ambient", "m4a", 253},
		{"Morning Train", "Arden", "Sunfade", "Electronic", "ogg", 221},
		{"Coastline", "Low Coast", "Oceans", "Ambient", "flac", 199},
		{"Bloom", "Runa", "In Bloom", "Indie", "flac", 262},
		{"Night Drive", "Elio North", "After Hours", "Electronic", "mp3", 228},
		{"Cirrus", "Haven", "Altitude", "Ambient", "flac", 214},
		{"Soft Echoes", "Mira Vale", "Stillwater", "Indie", "aiff", 257},
	}
	for _, v := range demo {
		key := filepath.Join(a.Root, v.artist, v.album, v.name+"."+v.ext)
		a.paths = append(a.paths, key)
		kbps := 320
		if v.ext == "flac" {
			kbps = 930
		} else if v.ext == "wav" || v.ext == "aiff" {
			kbps = 1536
		} else if v.ext == "m4a" {
			kbps = 910
		}
		format := strings.ToUpper(v.ext)
		if v.ext == "m4a" {
			format = "ALAC"
		}
		a.songs[key] = track{Title: v.name, Artist: v.artist, Album: v.album, AlbumArtist: v.artist, Genre: v.genre, Length: time.Duration(v.seconds) * time.Second, Quality: quality(format, kbps, 48000)}
	}
	a.Last = a.paths[0]
	a.Queue = append([]string(nil), a.paths...)
	a.Recent = append([]string(nil), a.paths[1:6]...)
	a.Position = 81 * time.Second
	a.Likes[a.paths[1]] = true
	a.Likes[a.paths[3]] = true
	a.Likes[a.Last] = true
	a.Lists = []playlist{
		{Name: "Late night", Cover: "sleeves/1519608487953-e999c86e7455.jpg", Songs: a.paths[:5], Offset: .5},
		{Name: "On the road", Cover: "sleeves/1500530855697-b586d89ba3ee.jpg", Songs: a.paths[2:8], Offset: .5},
		{Name: "Deep focus", Cover: "sleeves/1441974231531-c6227db76b6e.jpg", Songs: a.paths[4:11], Offset: .5},
	}
	a.artwork = screen{app: a}.cover("sleeves/1464822759023-fed622ff2c3b.jpg")
	a.CanvasMode = "Artwork"
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		for _, state := range []struct{ name, page, panel string }{{"Home", "Home", ""}, {"Library", "Library", ""}, {"NowPlaying", "Library", "Now playing"}, {"Playlist", "list:Late night", ""}} {
			a.nav(state.page)
			a.show(state.panel)
			tt := ui.NewTester(a.view, 1520, 960)
			tt.Frame()
			tt.Advance(time.Second)
			snapshot(t, tt, filepath.Join(dir, "Showcase-"+state.name+"-"+mode+".png"))
		}
	}
}
