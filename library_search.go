package main

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const librarySearchHelp = `Search words or "exact phrases". Use artist:, album:, albumartist:, genre:, year:, format:, source:local or source:telegram, liked:yes or liked:no, duration:>=5m (s/m/h), and plays:0 or plays:>=10. Plays count playback starts.`
const maxLibrarySearchBytes = 4096
const maxLibrarySearchTerms = 48

type searchField uint8

const (
	searchAny searchField = iota
	searchArtist
	searchAlbum
	searchAlbumArtist
	searchGenre
	searchYear
	searchFormat
	searchSource
	searchLiked
	searchDuration
	searchPlays
)

type librarySearchTerm struct {
	field      searchField
	value      string
	n          int
	flag       bool
	comparison searchComparison
	number     int64
}

type librarySearch struct {
	terms     []librarySearchTerm
	invalid   string
	usesPlays bool
}

// Fold Unicode independently of the system locale, using a fast ASCII path
// for typical metadata. NFC handles canonically equivalent spellings without
// discarding accents or punctuation.
func librarySearchFold(s string) string {
	ascii := true
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(s)))
}

func searchPrefix(s string) searchField {
	switch strings.ToLower(s) {
	case "artist":
		return searchArtist
	case "album":
		return searchAlbum
	case "albumartist":
		return searchAlbumArtist
	case "genre":
		return searchGenre
	case "year":
		return searchYear
	case "format":
		return searchFormat
	case "source":
		return searchSource
	case "liked":
		return searchLiked
	case "duration":
		return searchDuration
	case "plays":
		return searchPlays
	default:
		return searchAny
	}
}

type searchComparison uint8

const (
	searchEqual searchComparison = iota
	searchLess
	searchLessEqual
	searchGreater
	searchGreaterEqual
)

func searchComparator(value string) (searchComparison, string) {
	for _, v := range []struct {
		prefix     string
		comparison searchComparison
	}{
		{"<=", searchLessEqual}, {">=", searchGreaterEqual}, {"<", searchLess}, {">", searchGreater}, {"=", searchEqual},
	} {
		if strings.HasPrefix(value, v.prefix) {
			return v.comparison, value[len(v.prefix):]
		}
	}
	return searchEqual, value
}
func (c searchComparison) matches(actual, expected int64) bool {
	switch c {
	case searchLess:
		return actual < expected
	case searchLessEqual:
		return actual <= expected
	case searchGreater:
		return actual > expected
	case searchGreaterEqual:
		return actual >= expected
	default:
		return actual == expected
	}
}
func unsignedSearchInteger(s string, maxValue int64) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(s, 10, 63)
	if err != nil || n > uint64(maxValue) {
		return 0, false
	}
	return int64(n), true
}
func durationSearchNumber(value string) (int64, bool) {
	if len(value) < 2 {
		return 0, false
	}
	var unit time.Duration
	switch value[len(value)-1] {
	case 's':
		unit = time.Second
	case 'm':
		unit = time.Minute
	case 'h':
		unit = time.Hour
	default:
		return 0, false
	}
	n, ok := unsignedSearchInteger(value[:len(value)-1], math.MaxInt64/int64(unit))
	if !ok {
		return 0, false
	}
	return n * int64(unit), true
}

// Quotes can wrap all or part of a term. A field is recognized only before
// an unquoted colon, so "artist:example" remains literal. Unclosed quotes
// are accepted while the person is typing. Escaping quote/backslash is
// supported inside quoted phrases, all other punctuation stays literal.
func compileLibrarySearch(input string) librarySearch {
	var q librarySearch
	if len(input) > maxLibrarySearchBytes || !utf8.ValidString(input) {
		q.invalid = "Search is too long or invalid."
		return q
	}
	var token strings.Builder
	quoted, hadQuote := false, false
	colon := -1
	flush := func() {
		raw := token.String()
		token.Reset()
		at := colon
		colon = -1
		hadQuote = false
		if raw == "" {
			return
		}
		if len(q.terms) >= maxLibrarySearchTerms {
			q.invalid = "Use at most 48 search terms."
			return
		}
		field := searchAny
		value := raw
		if at > 0 {
			if candidate := searchPrefix(raw[:at]); candidate != searchAny && (at < len(raw)-1 || candidate == searchDuration || candidate == searchPlays) {
				field = candidate
				value = raw[at+1:]
			}
		}
		t := librarySearchTerm{field: field, value: librarySearchFold(value)}
		switch field {
		case searchYear:
			n, err := strconv.Atoi(t.value)
			if err != nil || n < 1 || n > 9999 {
				q.invalid = "Year must be a number from 1 to 9999."
				return
			}
			t.n = n
		case searchDuration:
			cmp, value := searchComparator(t.value)
			n, ok := durationSearchNumber(value)
			if !ok {
				q.invalid = "Duration needs a nonnegative integer with s, m or h (e.g. duration:>=5m)."
				return
			}
			t.comparison, t.number = cmp, n
		case searchPlays:
			cmp, value := searchComparator(t.value)
			n, ok := unsignedSearchInteger(value, int64(^uint(0)>>1))
			if !ok {
				q.invalid = "Plays needs a nonnegative integer (e.g. plays:0 or plays:>=10)."
				return
			}
			t.comparison, t.number = cmp, n
			q.usesPlays = true
		case searchFormat:
			t.value = strings.TrimPrefix(t.value, ".")
			if t.value == "" {
				q.invalid = "Enter an audio format."
				return
			}
		case searchSource:
			switch t.value {
			case "local":
				t.flag = false
			case "telegram":
				t.flag = true
			default:
				q.invalid = "Source must be local or telegram."
				return
			}
		case searchLiked:
			switch t.value {
			case "yes", "true":
				t.flag = true
			case "no", "false":
				t.flag = false
			default:
				q.invalid = "Liked must be yes or no."
				return
			}
		}
		q.terms = append(q.terms, t)
	}
	for i := 0; i < len(input) && q.invalid == ""; {
		r, n := utf8.DecodeRuneInString(input[i:])
		i += n
		if r == '"' {
			quoted = !quoted
			hadQuote = true
			continue
		}
		if quoted && r == '\\' && i < len(input) && (input[i] == '"' || input[i] == '\\') {
			token.WriteByte(input[i])
			i++
			continue
		}
		if !quoted && unicode.IsSpace(r) {
			flush()
			continue
		}
		if r == ':' && !quoted && !hadQuote && colon < 0 {
			colon = token.Len()
		}
		token.WriteRune(r)
	}
	if q.invalid == "" {
		flush()
	}
	return q
}

func (q librarySearch) empty() bool { return q.invalid == "" && len(q.terms) == 0 }

// Match does not perform any I/O and never uses a filesystem path as search
// text. The local extension is only a fallback when the scanner has not
// identified a format; a Telegram identifier contains no searchable path.
func (q librarySearch) matches(t track, key string, liked bool) bool {
	return q.matchesWithPlays(t, key, liked, 0)
}

// Ordinary text/sort/filter views do not need a playback-stat map
// lookup for every track. Compile that requirement once with the query.
func (q librarySearch) matchesAppTrack(a *app, t track, key string) bool {
	plays := 0
	if q.usesPlays {
		plays = a.Stats[key].Plays
	}
	return q.matchesWithPlays(t, key, a.Likes[key], plays)
}

func (q librarySearch) matchesWithPlays(t track, key string, liked bool, plays int) bool {
	if q.invalid != "" {
		return false
	}
	if len(q.terms) == 0 {
		return true
	}
	telegram := strings.HasPrefix(key, "tg:")
	var folded [5]string
	var initialized [5]bool
	text := func(i int) string {
		if !initialized[i] {
			switch i {
			case 0:
				folded[i] = librarySearchFold(t.Title)
			case 1:
				folded[i] = librarySearchFold(t.Artist)
			case 2:
				folded[i] = librarySearchFold(t.Album)
			case 3:
				folded[i] = librarySearchFold(t.AlbumArtist)
			case 4:
				folded[i] = librarySearchFold(t.Genre)
			}
			initialized[i] = true
		}
		return folded[i]
	}
	format := func() string {
		f := t.Quality[0]
		if f == "" && !telegram {
			f = filepath.Ext(key)
		}
		return strings.TrimPrefix(librarySearchFold(f), ".")
	}
	for _, term := range q.terms {
		var ok bool
		switch term.field {
		case searchArtist:
			ok = strings.Contains(text(1), term.value)
		case searchAlbum:
			ok = strings.Contains(text(2), term.value)
		case searchAlbumArtist:
			ok = strings.Contains(text(3), term.value)
		case searchGenre:
			ok = strings.Contains(text(4), term.value)
		case searchYear:
			ok = t.Year == term.n
		case searchDuration:
			// Zero or negative duration means unknown; never interpret it
			// as a zero-second recording or match a less-than predicate.
			ok = t.Length > 0 && term.comparison.matches(int64(t.Length), term.number)
		case searchPlays:
			ok = term.comparison.matches(int64(max(0, plays)), term.number)
		case searchFormat:
			ok = format() == term.value || !telegram && strings.TrimPrefix(librarySearchFold(filepath.Ext(key)), ".") == term.value
		case searchSource:
			ok = telegram == term.flag
		case searchLiked:
			ok = liked == term.flag
		default:
			for i := range 5 {
				if strings.Contains(text(i), term.value) {
					ok = true
					break
				}
			}
			if !ok && t.Year > 0 {
				ok = strings.Contains(strconv.Itoa(t.Year), term.value)
			}
			if !ok {
				ok = format() == term.value || !telegram && strings.TrimPrefix(librarySearchFold(filepath.Ext(key)), ".") == term.value
			}
		}
		if !ok {
			return false
		}
	}
	return true
}
