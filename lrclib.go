package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	lrclibOrigin     = "https://lrclib.net"
	lrclibUserAgent  = "Nada/0.3.34 (https://github.com/ryandaaa/nada)"
	lrclibSearchCap  = 256 << 10
	lrclibRecordCap  = 4 << 20
	lrclibMaxResults = 20
	lrclibTimeout    = 12 * time.Second
)

type lrclibSummary struct {
	ID           int64   `json:"id"`
	Title        string  `json:"trackName"`
	Artist       string  `json:"artistName"`
	Album        string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	Plain        bool    `json:"hasPlainLyrics"`
	Synced       bool    `json:"hasSyncedLyrics"`
}

type lrclibRecord struct {
	ID           int64   `json:"id"`
	Instrumental bool    `json:"instrumental"`
	Plain        *string `json:"plainLyrics"`
	Synced       *string `json:"syncedLyrics"`
}

type lrclibFailure struct {
	message string
	retryAt time.Time
}

func (e *lrclibFailure) Error() string { return e.message }

// No redirect, user-supplied URL, credential, or persistent HTTP cache.
// Transport injection is solely used by synthetic TLS server tests.
type lrclibClient struct{ transport http.RoundTripper }

func lrclibTextValid(s string, maxBytes int) bool {
	if !utf8.ValidString(s) || len(s) > maxBytes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}

func lrclibRetryAt(header string, now time.Time) time.Time {
	// Honor provider delay even when it exceeds a typical retry window. A
	// malformed/missing value gets a cautious minute, never automatic retry.
	delay := time.Minute
	if secs, e := strconv.ParseUint(strings.TrimSpace(header), 10, 64); e == nil {
		const maxDelay = time.Duration(math.MaxInt64) - time.Minute
		if secs > uint64(maxDelay/time.Second) {
			delay = maxDelay
		} else {
			delay = time.Duration(secs) * time.Second
		}
	} else if date, e := http.ParseTime(header); e == nil {
		delay = max(0, date.Sub(now))
		delay = min(time.Duration(math.MaxInt64)-time.Minute, delay)
	}
	// Add a short bounded jitter, never subtract from Retry-After.
	jitterMax := min(delay/4, 5*time.Second)
	if jitterMax > 0 {
		delay += time.Duration(rand.Int64N(int64(jitterMax) + 1))
	}
	return now.Add(max(time.Second, delay))
}

func (l lrclibClient) get(ctx context.Context, endpoint string, capBytes int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lrclibOrigin+endpoint, nil)
	if err != nil {
		return &lrclibFailure{message: "Could not create the LRCLIB request."}
	}
	req.Header.Set("User-Agent", lrclibUserAgent)
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: lrclibTimeout, Transport: l.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &lrclibFailure{message: "Could not connect to LRCLIB. Check your connection and try again."}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		message := "LRCLIB is busy. Please wait before retrying."
		if resp.StatusCode == http.StatusTooManyRequests {
			message = "LRCLIB rate limit reached. Please wait before retrying."
		}
		return &lrclibFailure{message: message, retryAt: lrclibRetryAt(resp.Header.Get("Retry-After"), time.Now())}
	case http.StatusNotFound:
		if strings.HasPrefix(endpoint, "/api/v2/search?") {
			return &lrclibFailure{message: "LRCLIB metadata search is currently unavailable. You can still import LRC or TXT lyrics."}
		}
		return &lrclibFailure{message: "This lyrics record is no longer available."}
	case http.StatusBadRequest:
		return &lrclibFailure{message: "LRCLIB rejected the request. Check the search fields."}
	default:
		return &lrclibFailure{message: fmt.Sprintf("LRCLIB returned HTTP %d. Try again later.", resp.StatusCode)}
	}
	media, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || media != "application/json" {
		return &lrclibFailure{message: "LRCLIB sent an unexpected response."}
	}
	if resp.ContentLength > capBytes {
		return &lrclibFailure{message: "The LRCLIB response is too large."}
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, capBytes+1))
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &lrclibFailure{message: "The LRCLIB response could not be read."}
	}
	if int64(len(data)) > capBytes {
		return &lrclibFailure{message: "The LRCLIB response is too large."}
	}
	if !utf8.Valid(data) || json.Unmarshal(data, out) != nil {
		return &lrclibFailure{message: "LRCLIB sent an invalid response."}
	}
	return nil
}

func (l lrclibClient) search(ctx context.Context, title, artist string) ([]lrclibSummary, error) {
	title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
	if title == "" || !lrclibTextValid(title, 256) || !lrclibTextValid(artist, 256) {
		return nil, errors.New("Enter a title and optional artist (up to 256 bytes each).")
	}
	q := url.Values{"track_name": {title}}
	if artist != "" {
		q.Set("artist_name", artist)
	}
	var records []lrclibSummary
	if e := l.get(ctx, "/api/v2/search?"+q.Encode(), lrclibSearchCap, &records); e != nil {
		return nil, e
	}
	if records == nil {
		return nil, &lrclibFailure{message: "LRCLIB sent an invalid search response."}
	}
	out := make([]lrclibSummary, 0, min(len(records), lrclibMaxResults))
	seen := map[int64]bool{}
	for _, r := range records {
		if r.ID <= 0 || seen[r.ID] || strings.TrimSpace(r.Title) == "" || !lrclibTextValid(r.Title, 512) || !lrclibTextValid(r.Artist, 512) || !lrclibTextValid(r.Album, 512) || math.IsNaN(r.Duration) || math.IsInf(r.Duration, 0) || r.Duration < 0 || r.Duration > 600000 {
			continue
		}
		seen[r.ID] = true
		out = append(out, r)
		if len(out) == lrclibMaxResults {
			break
		}
	}
	return out, nil
}

func lrclibUsableLyrics(data string, timed bool) bool {
	if len(data) > maxLyricBytes || !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return false
	}
	doc := parseLyrics([]byte(data), timed)
	for _, line := range doc.Lines {
		if strings.TrimSpace(line.words) != "" {
			return true
		}
	}
	return false
}

func (l lrclibClient) download(ctx context.Context, id int64) ([]byte, string, error) {
	if id <= 0 {
		return nil, "", errors.New("Select a lyrics result.")
	}
	var record lrclibRecord
	if e := l.get(ctx, "/api/get/"+strconv.FormatInt(id, 10), lrclibRecordCap, &record); e != nil {
		return nil, "", e
	}
	if record.ID != id {
		return nil, "", errors.New("LRCLIB returned a different record.")
	}
	if record.Instrumental {
		return nil, "", errors.New("This recording is marked as instrumental.")
	}
	if record.Synced != nil && lrclibUsableLyrics(*record.Synced, true) {
		return []byte(*record.Synced), ".lrc", nil
	}
	if record.Plain != nil && lrclibUsableLyrics(*record.Plain, false) {
		return []byte(*record.Plain), ".txt", nil
	}
	return nil, "", errors.New("This record has no usable synchronized or plain lyrics.")
}
