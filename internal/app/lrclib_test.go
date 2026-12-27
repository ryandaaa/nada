package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"nada/internal/assets"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Requests are logically addressed to the real fixed HTTPS URL, but
// exclusively delivered to a local synthetic TLS fixture in tests.
type lrclibLocalTransport struct {
	base *url.URL
	tr   http.RoundTripper
}

func (t lrclibLocalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "lrclib.net" {
		return nil, fmt.Errorf("unexpected origin: %s", r.URL.Host)
	}
	copy := r.Clone(r.Context())
	u := *r.URL
	u.Scheme, u.Host = t.base.Scheme, t.base.Host
	copy.URL = &u
	copy.Host = t.base.Host
	return t.tr.RoundTrip(copy)
}

func lrclibFixtureClient(t *testing.T, handler http.HandlerFunc) lrclibClient {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	base, e := url.Parse(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	return lrclibClient{transport: lrclibLocalTransport{base, server.Client().Transport}}
}

func lrclibWriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestLRCLIBSearchSelectionSynthetic(t *testing.T) {
	var paths []string
	var mu sync.Mutex
	client := lrclibFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("User-Agent") != lrclibUserAgent || r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Error("wrong request")
		}
		switch r.URL.Path {
		case "/api/v2/search":
			if r.URL.Query().Get("track_name") != "Test & sample?" || r.URL.Query().Get("artist_name") != "Synthetic / artist" || len(r.URL.Query()) != 2 {
				t.Error("unexpected query", r.URL.Query())
			}
			rows := []lrclibSummary{{ID: 17, Title: "Fixture", Artist: "Synthetic", Duration: 60, Synced: true, Plain: true}, {ID: 17, Title: "duplicate"}, {ID: -1, Title: "invalid"}, {ID: 19, Title: "Instrumental", Instrumental: true}}
			for i := int64(20); i < 70; i++ {
				rows = append(rows, lrclibSummary{ID: i, Title: "Other", Plain: true})
			}
			lrclibWriteJSON(w, rows)
		case "/api/get/17":
			lrclibWriteJSON(w, map[string]any{"id": 17, "syncedLyrics": "[00:01.00]Synthetic marker A\n[00:02.00]Synthetic marker B", "plainLyrics": "Synthetic plain", "lyricsfile": "ignored"})
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(400)
		}
	})
	rows, e := client.search(context.Background(), "Test & sample?", "Synthetic / artist")
	if e != nil || len(rows) != 20 || rows[0].ID != 17 || rows[1].ID != 19 {
		t.Fatal(rows, e)
	}
	mu.Lock()
	n := len(paths)
	mu.Unlock()
	if n != 1 {
		t.Fatal("search requested more than one endpoint")
	}
	data, ext, e := client.download(context.Background(), 17)
	if e != nil || ext != ".lrc" || !strings.Contains(string(data), "Synthetic marker A") {
		t.Fatal(ext, e)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 2 || paths[1] != "/api/get/17" {
		t.Fatal(paths)
	}
}

func TestLRCLIBBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name               string
		code               int
		ctype, body, retry string
		download           bool
		want               string
	}{
		{"oversize", 200, "application/json", strings.Repeat("x", lrclibSearchCap+1), "", false, "too large"},
		{"bad JSON", 200, "application/json", "[{}] trailing", "", false, "invalid"},
		{"non JSON", 200, "text/html", "[]", "", false, "unexpected"},
		{"beta missing", 404, "text/plain", "", "", false, "metadata search"},
		{"redirect", 302, "text/html", "", "", false, "HTTP 302"},
		{"rate", 429, "text/plain", "", "2", false, "rate limit"},
		{"wrong ID", 200, "application/json", `{"id":99,"plainLyrics":"Synthetic"}`, "", true, "different record"},
		{"instrumental", 200, "application/json", `{"id":17,"instrumental":true}`, "", true, "instrumental"},
		{"plain fallback", 200, "application/json", `{"id":17,"syncedLyrics":"bad timestamp","plainLyrics":"Synthetic plain"}`, "", true, ""},
		{"unusable", 200, "application/json", `{"id":17,"syncedLyrics":"[00:01.00]","plainLyrics":"\n"}`, "", true, "no usable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var count atomic.Int32
			client := lrclibFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				w.Header().Set("Content-Type", tc.ctype)
				w.Header().Set("Retry-After", tc.retry)
				w.Header().Set("Location", "https://example.invalid/")
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			})
			var err error
			if tc.download {
				var data []byte
				var ext string
				data, ext, err = client.download(context.Background(), 17)
				if tc.want == "" && (ext != ".txt" || string(data) != "Synthetic plain") {
					t.Fatal(ext, err)
				}
			} else {
				_, err = client.search(context.Background(), "Fixture", "")
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatal(err)
			}
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if count.Load() != 1 {
				t.Fatal("unexpected retry or redirect")
			}
			if tc.name == "rate" {
				failure, ok := err.(*lrclibFailure)
				if !ok || time.Until(failure.retryAt) < time.Second {
					t.Fatal("retry-after ignored", err)
				}
			}
		})
	}
}

func waitLRCLIB(t *testing.T, a *app) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for a.lrclibJob != nil && time.Now().Before(end) {
		a.pollLRCLIB(nil)
		time.Sleep(5 * time.Millisecond)
	}
	if a.lrclibJob != nil {
		t.Fatal("worker did not complete")
	}
}

func TestLRCLIBCancelAndRateGate(t *testing.T) {
	a := fixture(2)
	a.dir = t.TempDir()
	a.show("Lyrics")
	var count atomic.Int32
	started, canceled := make(chan struct{}), make(chan struct{})
	a.lrclibClient = lrclibFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := count.Add(1)
		if n == 1 {
			close(started)
			<-r.Context().Done()
			close(canceled)
			return
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(429)
	})
	a.openLRCLIB()
	a.startLRCLIB(0)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request not started")
	}
	a.show("")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("request not cancelled")
	}
	waitLRCLIB(t, a)
	if a.lrclibOpen || len(a.lrclibRows) > 0 || len(a.LyricImports) > 0 {
		t.Fatal("cancel accepted stale result")
	}
	a.show("Lyrics")
	a.openLRCLIB()
	a.startLRCLIB(0)
	waitLRCLIB(t, a)
	if time.Until(a.lrclibRetryUntil) < 29*time.Second {
		t.Fatal("rate cooldown lost")
	}
	a.cancelLRCLIB()
	a.openLRCLIB()
	a.startLRCLIB(0)
	if a.lrclibJob != nil || count.Load() != 2 {
		t.Fatal("cooldown bypass")
	}
}

func TestLRCLIBNativeManualSave(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(2)
	a.dir = t.TempDir()
	a.show("Lyrics")
	var count atomic.Int32
	a.lrclibClient = lrclibFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		switch r.URL.Path {
		case "/api/v2/search":
			lrclibWriteJSON(w, []lrclibSummary{{ID: 17, Title: "Synthetic recording", Artist: "Local test artist", Duration: 60, Synced: true, Plain: true}, {ID: 18, Title: "Alternative version", Artist: "Local test artist", Duration: 65, Plain: true}})
		case "/api/get/17":
			lrclibWriteJSON(w, map[string]any{"id": 17, "syncedLyrics": "[00:01.00]Synthetic marker A\n[00:03.00]Synthetic marker B"})
		default:
			t.Error("unexpected endpoint", r.URL.Path)
			w.WriteHeader(400)
		}
	})
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Advance(time.Second)
	if count.Load() != 0 {
		t.Fatal("automatic request")
	}
	click19(t, tt, "Find lyrics")
	if count.Load() != 0 || !a.lrclibOpen {
		t.Fatal("opening sent metadata")
	}
	if _, ok := tt.Find("Song title"); !ok {
		t.Fatal("search fields missing")
	}
	click19(t, tt, "Search LRCLIB")
	waitLRCLIB(t, a)
	tt.Frame()
	if count.Load() != 1 || len(a.lrclibRows) != 2 {
		t.Fatal("search not metadata-only", a.lrclibMessage)
	}
	shot := func(name string) {
		if dir := os.Getenv("NADA_LRCLIB_SHOTS"); dir != "" {
			snapshot(t, tt, filepath.Join(dir, name+".png"))
		}
	}
	shot("LRCLIB-Search-Light")
	a.Dark = true
	tt.Frame()
	shot("LRCLIB-Search-Dark")
	click19(t, tt, "Save LRCLIB lyrics 17")
	waitLRCLIB(t, a)
	tt.Frame()
	if count.Load() != 2 || a.lrclibOpen || !a.lyricsTimed || len(a.lyrics) != 2 || !validLyricName(a.LyricImports[a.Last]) {
		t.Fatal("save failed", a.lrclibMessage, a.lyricMessage)
	}
	shot("LRCLIB-Saved-Dark")
	b := newApp(a.dir)
	b.songs = a.songs
	b.Last = a.Last
	b.loadLyrics(b.Last, b.lyricSourcePath(b.Last))
	if len(b.lyrics) != 2 || !b.lyricsTimed {
		t.Fatal("not saved offline")
	}
	click19(t, tt, "Seek lyric 2")
	if a.Position != 3*time.Second {
		t.Fatal("saved synchronized text not seekable", a.Position)
	}
}

func TestLRCLIBStaleDownloadAndRollback(t *testing.T) {
	for _, mode := range []string{"track switch", "metadata edit", "closed panel", "state save failure"} {
		t.Run(mode, func(t *testing.T) {
			a := fixture(2)
			a.dir = t.TempDir()
			a.show("Lyrics")
			a.openLRCLIB()
			// Existing imported lyrics must survive a stale or failed result.
			original := []byte("Synthetic original")
			if err := a.importLyricData(a.Last, original, ".txt"); err != nil {
				t.Fatal(err)
			}
			previous := a.LyricImports[a.Last]
			key := a.Last
			a.lrclibRows = []lrclibSummary{{ID: 17, Title: "Fixture", Plain: true}}
			started, allow := make(chan struct{}), make(chan struct{})
			a.lrclibClient = lrclibFixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-allow:
				case <-r.Context().Done():
					return
				}
				lrclibWriteJSON(w, map[string]any{"id": 17, "plainLyrics": "Synthetic replacement"})
			})
			a.startLRCLIB(17)
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("not started")
			}
			switch mode {
			case "track switch":
				a.Last = a.paths[1]
			case "metadata edit":
				row := a.songs[key]
				row.Artist = "Changed metadata"
				a.songs[key] = row
			case "closed panel":
				a.show("")
			case "state save failure":
				if err := os.Mkdir(filepath.Join(a.dir, "state.tmp"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			close(allow)
			waitLRCLIB(t, a)
			if a.LyricImports[key] != previous {
				t.Fatal("overwrote previous import", mode, a.lrclibMessage)
			}
			got, err := os.ReadFile(filepath.Join(a.dir, "lyrics", previous))
			if err != nil || string(got) != string(original) {
				t.Fatal("previous lyrics file modified")
			}
			if mode == "track switch" && a.LyricImports[a.Last] != "" {
				t.Fatal("saved to wrong track")
			}
		})
	}
}
