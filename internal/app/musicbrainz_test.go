package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"nada/internal/assets"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const testMBRecording = "12345678-1111-4111-8111-123456789abc"
const testMBRelease = "87654321-2222-4222-8222-abcdef123456"

type mbLocalTransport struct {
	base *url.URL
	tr   http.RoundTripper
}

func (t mbLocalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || (r.URL.Host != "musicbrainz.org" && r.URL.Host != "coverartarchive.org") {
		return nil, fmt.Errorf("unexpected origin %s", r.URL.Host)
	}
	cp := r.Clone(r.Context())
	u := *r.URL
	u.Scheme, u.Host = t.base.Scheme, t.base.Host
	cp.URL = &u
	cp.Host = t.base.Host
	return t.tr.RoundTrip(cp)
}
func mbFixtureClient(t *testing.T, h http.HandlerFunc) mbClient {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	return mbClient{transport: mbLocalTransport{base, srv.Client().Transport}}
}
func mbJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func mbCreditJSON(n string) []map[string]any {
	return []map[string]any{{"name": n, "joinphrase": "", "artist": map[string]string{"name": n}}}
}
func mbSearchFixture() any {
	return map[string]any{"recordings": []any{
		map[string]any{"id": testMBRecording, "title": "Synthetic song", "length": 60000, "artist-credit": mbCreditJSON("Fictional ensemble"), "releases": []any{map[string]any{"id": testMBRelease, "title": "Sample album", "date": "2024-03-01", "artist-credit": mbCreditJSON("Album artist")}}},
		map[string]any{"id": "invalid", "title": "invalid"},
	}}
}
func mbReleaseFixture() any {
	return map[string]any{"id": testMBRelease, "title": "Sample album", "date": "2024", "artist-credit": mbCreditJSON("Album artist"), "genres": []any{map[string]any{"name": "Ambient", "count": 3}}, "media": []any{map[string]any{"position": 2, "tracks": []any{map[string]any{"position": 4, "title": "Synthetic song", "artist-credit": mbCreditJSON("Fictional ensemble"), "recording": map[string]any{"id": testMBRecording, "title": "Synthetic song"}}}}}}
}
func mbSyntheticCover(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{70, 140, 175, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestMusicBrainzAPI44(t *testing.T) {
	var count atomic.Int32
	cover := mbSyntheticCover(t)
	client := mbFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Method != "GET" || r.Header.Get("User-Agent") != mbAgent || r.Header.Get("Authorization") != "" {
			t.Error("unexpected headers")
		}
		switch r.URL.Path {
		case "/ws/2/recording":
			want := `recording:"Test \"quote\" & query" AND artist:"Fictional ensemble"`
			if r.URL.Query().Get("query") != want || r.URL.Query().Get("fmt") != "json" {
				t.Error("unexpected query", r.URL.Query())
			}
			mbJSON(w, mbSearchFixture())
		case "/ws/2/release/" + testMBRelease:
			if !strings.Contains(r.URL.Query().Get("inc"), "recordings") {
				t.Error("missing recording lookup")
			}
			mbJSON(w, mbReleaseFixture())
		case "/release/" + testMBRelease + "/front-500":
			w.Header().Set("Content-Type", "image/png")
			w.Write(cover)
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	rows, e := client.search(context.Background(), `Test "quote" & query`, "Fictional ensemble")
	if e != nil || len(rows) != 1 || count.Load() != 1 {
		t.Fatal(rows, e, count.Load())
	}
	r, e := client.lookupRelease(context.Background(), rows[0])
	if e != nil || r.Number != 4 || r.Disc != 2 || r.Year != 2024 || r.AlbumArtist != "Album artist" || r.Genre != "Ambient" || count.Load() != 2 {
		t.Fatal(r, e)
	}
	b, e := client.cover(context.Background(), r.ReleaseID)
	if e != nil || !bytes.Equal(b, cover) || count.Load() != 3 {
		t.Fatal(e, count.Load())
	}
}
func TestMusicBrainzBoundaries44(t *testing.T) {
	c := mbFixtureClient(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "20"); w.WriteHeader(503) })
	_, e := c.search(context.Background(), "synthetic", "")
	f, ok := e.(*mbFailure)
	if !ok || time.Until(f.retryAt) < 19*time.Second {
		t.Fatal(e)
	}
	for _, v := range []string{"https://evil.test", "http://archive.org", "https://archive.org.evil.test", "https://user@archive.org", "https://archive.org:444"} {
		u, _ := url.Parse(v)
		if mbAllowedCoverURL(u) {
			t.Fatal("allowed", v)
		}
	}
	u, _ := url.Parse("https://ia123.us.archive.org/download/test/a.jpg")
	if !mbAllowedCoverURL(u) {
		t.Fatal("valid CAA redirect")
	}
}
func waitMB44(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.mbJob != nil && time.Now().Before(deadline) {
		a.pollMusicBrainz(nil)
		time.Sleep(10 * time.Millisecond)
	}
	if a.mbJob != nil {
		t.Fatal("job timeout")
	}
}
func TestMusicBrainzNativeDraftSave44(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.dir = t.TempDir()
	a.openMetadata("one")
	cover := mbSyntheticCover(t)
	var count atomic.Int32
	a.mbClient = mbFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		switch r.URL.Path {
		case "/ws/2/recording":
			mbJSON(w, mbSearchFixture())
		case "/ws/2/release/" + testMBRelease:
			mbJSON(w, mbReleaseFixture())
		case "/release/" + testMBRelease + "/front-500":
			w.Header().Set("Content-Type", "image/png")
			w.Write(cover)
		default:
			w.WriteHeader(404)
		}
	})
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Advance(time.Second)
	click19(t, tt, "Find metadata")
	if count.Load() != 0 || !a.mbOpen {
		t.Fatal("opening automatically sent data")
	}
	click19(t, tt, "Search MusicBrainz")
	waitMB44(t, a)
	tt.Frame()
	if count.Load() != 1 || len(a.mbRows) != 1 {
		t.Fatal("search", a.mbMessage)
	}
	if d := os.Getenv("NADA_MUSICBRAINZ_SCREEN"); d != "" {
		snapshot(t, tt, filepath.Join(d, "MusicBrainz-Search.png"))
	}
	click19(t, tt, "Use MusicBrainz result 1")
	waitMB44(t, a)
	tt.Frame()
	if count.Load() != 2 || a.mbOpen || a.metadataDraft.title != "Synthetic song" || a.metadataDraft.disc != "2" || a.metadataDraft.number != "4" || a.songs["one"].Title != "one" {
		t.Fatal("draft/actual", a.metadataDraft, a.songs["one"].Title)
	}
	click19(t, tt, "Artwork options")
	click19(t, tt, "Find album cover")
	waitMB44(t, a)
	tt.Frame()
	if !bytes.Equal(a.metadataDraft.art, cover) || count.Load() != 3 {
		t.Fatal("cover draft failed")
	}
	if d := os.Getenv("NADA_MUSICBRAINZ_SCREEN"); d != "" {
		snapshot(t, tt, filepath.Join(d, "MusicBrainz-Review.png"))
	}
	click19(t, tt, "Save")
	if a.songs["one"].Title != "Synthetic song" || a.songs["one"].AlbumArtist != "Album artist" || a.songs["one"].Number != 4 || !validMetadataArt44(a.MetadataOverrides["one"].Art) {
		t.Fatal("not stored", a.songs["one"], a.MetadataOverrides["one"])
	}
	b := newApp(a.dir)
	b.songs = map[string]track{"one": a.originalTrack("one")}
	b.applyMetadataOverrides()
	if b.songs["one"].Title != "Synthetic song" || b.MetadataOverrides["one"].Art == "" {
		t.Fatal("not restored")
	}
}
func validMetadataArt44(name string) bool { return len(name) == 68 && strings.HasSuffix(name, ".img") }
func TestMusicBrainzStaleEditor44(t *testing.T) {
	a := fixture(1)
	a.openMetadata("one")
	a.mbClient = mbFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		mbJSON(w, mbSearchFixture())
	})
	a.openMusicBrainz()
	a.startMB("search", mbCandidate{})
	a.finishMetadata()
	a.openMetadata("two")
	waitMB44(t, a)
	if len(a.mbRows) != 0 || a.metadataDraft.title != "two" || a.mbOpen {
		t.Fatal("stale response touched different edit")
	}
}
