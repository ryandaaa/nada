package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	mbOrigin            = "https://musicbrainz.org"
	caaOrigin           = "https://coverartarchive.org"
	mbAgent             = "Nada/0.3.34 (https://github.com/ryandaaa/nada)"
	mbSearchLimit       = 20
	mbJSONLimit   int64 = 4 << 20
	mbCoverLimit  int64 = 3 << 20
)

var mbIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type mbCredit struct {
	Name   string `json:"name"`
	Join   string `json:"joinphrase"`
	Artist struct {
		Name string `json:"name"`
	} `json:"artist"`
}
type mbGenre struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}
type mbReleaseSummary struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Date   string     `json:"date"`
	Credit []mbCredit `json:"artist-credit"`
}
type mbRecording struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Length   int64              `json:"length"`
	Credit   []mbCredit         `json:"artist-credit"`
	Releases []mbReleaseSummary `json:"releases"`
	Genres   []mbGenre          `json:"genres"`
}
type mbRelease struct {
	mbReleaseSummary
	Genres []mbGenre `json:"genres"`
	Media  []struct {
		Position int `json:"position"`
		Tracks   []struct {
			Position  int         `json:"position"`
			Title     string      `json:"title"`
			Credit    []mbCredit  `json:"artist-credit"`
			Recording mbRecording `json:"recording"`
		} `json:"tracks"`
	} `json:"media"`
}
type mbCandidate struct {
	RecordingID, ReleaseID                   string
	Title, Artist, Album, AlbumArtist, Genre string
	Year, Disc, Number                       int
	Duration                                 time.Duration
}
type mbClient struct{ transport http.RoundTripper }
type mbFailure struct {
	text    string
	retryAt time.Time
}

func (e *mbFailure) Error() string { return e.text }

func mbClean(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || len(s) > maxBytes {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ""
		}
	}
	return s
}
func mbArtist(credits []mbCredit) string {
	var b strings.Builder
	for _, c := range credits {
		name := mbClean(c.Name, 512)
		if name == "" {
			name = mbClean(c.Artist.Name, 512)
		}
		if name == "" {
			continue
		}
		if b.Len()+len(name)+len(c.Join) > 1024 {
			return ""
		}
		b.WriteString(name)
		if utf8.ValidString(c.Join) && len(c.Join) <= 32 {
			valid := true
			for _, r := range c.Join {
				if unicode.IsControl(r) {
					valid = false
				}
			}
			if valid {
				b.WriteString(c.Join)
			}
		}
	}
	return mbClean(b.String(), 1024)
}
func mbYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	n, e := strconv.Atoi(date[:4])
	if e != nil || n < 1 || n > 9999 {
		return 0
	}
	return n
}
func mbBestGenre(genres []mbGenre) string {
	best := ""
	votes := -1
	for _, g := range genres {
		if name := mbClean(g.Name, 1024); name != "" && g.Count > votes {
			best, votes = name, g.Count
		}
	}
	return best
}
func mbQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
func mbRetry(header string, now time.Time) time.Time {
	// LRCLIB's bounded Retry-After parser is shared for manual online
	// lookups. No retry occurs without a new user action.
	return lrclibRetryAt(header, now)
}
func mbAllowedCoverURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "coverartarchive.org" || host == "archive.org" || strings.HasSuffix(host, ".archive.org")
}
func (m mbClient) get(ctx context.Context, endpoint string, cover bool) ([]byte, error) {
	origin, limit := mbOrigin, mbJSONLimit
	if cover {
		origin, limit = caaOrigin, mbCoverLimit
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, origin+endpoint, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", mbAgent)
	if cover {
		req.Header.Set("Accept", "image/jpeg, image/png")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	client := http.Client{Timeout: 12 * time.Second, Transport: m.transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if !cover || len(via) > 3 || !mbAllowedCoverURL(r.URL) {
			return http.ErrUseLastResponse
		}
		r.Header.Del("Referer")
		return nil
	}}
	resp, e := client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &mbFailure{text: "Could not connect. Check your connection and try again."}
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 || resp.StatusCode == 503 {
		return nil, &mbFailure{text: "Service is busy. Please wait before retrying.", retryAt: mbRetry(resp.Header.Get("Retry-After"), time.Now())}
	}
	if resp.StatusCode == 404 && cover {
		return nil, &mbFailure{text: "No cover was found for this release."}
	}
	if resp.StatusCode != 200 {
		return nil, &mbFailure{text: fmt.Sprintf("Service returned HTTP %d.", resp.StatusCode)}
	}
	media, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || (!cover && media != "application/json") || (cover && media != "image/jpeg" && media != "image/png") {
		return nil, &mbFailure{text: "Unexpected response format."}
	}
	if resp.ContentLength > limit {
		return nil, &mbFailure{text: "Response is too large."}
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, &mbFailure{text: "Could not read the bounded response."}
	}
	return b, nil
}
func (m mbClient) search(ctx context.Context, title, artist string) ([]mbCandidate, error) {
	title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
	if mbClean(title, 256) == "" || (artist != "" && mbClean(artist, 256) == "") {
		return nil, errors.New("Enter a title and optional artist (up to 256 bytes each).")
	}
	query := "recording:" + mbQuote(title)
	if artist != "" {
		query += " AND artist:" + mbQuote(artist)
	}
	q := url.Values{"query": {query}, "fmt": {"json"}, "limit": {"12"}}
	data, e := m.get(ctx, "/ws/2/recording?"+q.Encode(), false)
	if e != nil {
		return nil, e
	}
	var response struct {
		Recordings []mbRecording `json:"recordings"`
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &response) != nil || response.Recordings == nil {
		return nil, errors.New("MusicBrainz sent an invalid response.")
	}
	out := make([]mbCandidate, 0, mbSearchLimit)
	seen := map[string]bool{}
	for _, r := range response.Recordings {
		if !mbIDPattern.MatchString(r.ID) || mbClean(r.Title, 1024) == "" || r.Length < 0 || r.Length > 24*60*60*1000 {
			continue
		}
		base := mbCandidate{RecordingID: r.ID, Title: mbClean(r.Title, 1024), Artist: mbArtist(r.Credit), Genre: mbBestGenre(r.Genres), Duration: time.Duration(r.Length) * time.Millisecond}
		n := 0
		for _, rel := range r.Releases {
			if n >= 3 || len(out) >= mbSearchLimit {
				break
			}
			if !mbIDPattern.MatchString(rel.ID) || mbClean(rel.Title, 1024) == "" || seen[r.ID+rel.ID] {
				continue
			}
			c := base
			c.ReleaseID = rel.ID
			c.Album = mbClean(rel.Title, 1024)
			c.AlbumArtist = mbArtist(rel.Credit)
			c.Year = mbYear(rel.Date)
			out = append(out, c)
			seen[r.ID+rel.ID] = true
			n++
		}
		if n == 0 && !seen[r.ID] && len(out) < mbSearchLimit {
			out = append(out, base)
			seen[r.ID] = true
		}
		if len(out) >= mbSearchLimit {
			break
		}
	}
	return out, nil
}
func (m mbClient) lookupRelease(ctx context.Context, c mbCandidate) (mbCandidate, error) {
	if !mbIDPattern.MatchString(c.RecordingID) || !mbIDPattern.MatchString(c.ReleaseID) {
		return c, errors.New("Invalid MusicBrainz result.")
	}
	q := url.Values{"fmt": {"json"}, "inc": {"recordings+artist-credits+genres"}}
	data, e := m.get(ctx, "/ws/2/release/"+c.ReleaseID+"?"+q.Encode(), false)
	if e != nil {
		return c, e
	}
	var rel mbRelease
	if !utf8.Valid(data) || json.Unmarshal(data, &rel) != nil || rel.ID != c.ReleaseID {
		return c, errors.New("MusicBrainz sent an invalid release.")
	}
	if v := mbClean(rel.Title, 1024); v != "" {
		c.Album = v
	}
	if v := mbArtist(rel.Credit); v != "" {
		c.AlbumArtist = v
	}
	if y := mbYear(rel.Date); y > 0 {
		c.Year = y
	}
	if c.Genre == "" {
		c.Genre = mbBestGenre(rel.Genres)
	}
	matches := 0
	for _, medium := range rel.Media {
		for _, tr := range medium.Tracks {
			if tr.Recording.ID != c.RecordingID {
				continue
			}
			matches++
			if matches == 1 {
				if t := mbClean(tr.Title, 1024); t != "" {
					c.Title = t
				}
				if ar := mbArtist(tr.Credit); ar != "" {
					c.Artist = ar
				}
				if medium.Position > 0 && medium.Position <= 9999 {
					c.Disc = medium.Position
				}
				if tr.Position > 0 && tr.Position <= 9999 {
					c.Number = tr.Position
				}
			}
		}
	}
	// A repeated recording in one release is ambiguous. Keep the known
	// album fields but do not invent the track/disc position.
	if matches != 1 {
		c.Disc, c.Number = 0, 0
	}
	return c, nil
}
func (m mbClient) cover(ctx context.Context, releaseID string) ([]byte, error) {
	if !mbIDPattern.MatchString(releaseID) {
		return nil, errors.New("Invalid release ID.")
	}
	return m.get(ctx, "/release/"+releaseID+"/front-500", true)
}
