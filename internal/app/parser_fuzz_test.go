package app

import (
	"bytes"
	"nada/internal/localfile"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Local parsers only. Inputs are synthetic text or Go-generated mutations.
const parserFuzzMaxBytes = 64 << 10

func FuzzNadaLibraryQuery(f *testing.F) {
	for _, seed := range []string{"", "artist:\"Fictional ensemble\" album:demo", "duration:>=5m plays:0", "duration:18446744073709551615h", "plays:9223372036854775808", "liked:no source:telegram", "artist:\"a\\\"b", "unknown:literal", "Straße café\u2003Σίσυφος", "\x00\xff", strings.Repeat("x", 4097), strings.Repeat("a ", 49)} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		q := compileLibrarySearch(string(data))
		if len(q.terms) > maxLibrarySearchTerms {
			t.Fatal("term limit bypassed")
		}
		if (len(data) > maxLibrarySearchBytes || !utf8.Valid(data)) && q.invalid == "" {
			t.Fatal("input validation bypassed")
		}
		if !reflect.DeepEqual(q, compileLibrarySearch(string(data))) {
			t.Fatal("nondeterministic query")
		}
		meta := track{Title: "Fixture", Artist: "Fictional ensemble", Album: "Demo", AlbumArtist: "Compilation", Genre: "Ambient", Length: 3 * time.Minute, Year: 2024}
		matched := q.matchesWithPlays(meta, "fixture.FLAC", true, 5)
		if q.invalid != "" && (matched || q.empty()) {
			t.Fatal("invalid query matched")
		}
		if q.empty() && !matched {
			t.Fatal("empty query failed")
		}
		for _, term := range q.terms {
			if term.field > searchPlays || len(term.value) > 4*maxLibrarySearchBytes || term.number < 0 {
				t.Fatal("invalid compiled term")
			}
		}
	})
}

func FuzzNadaM3U(f *testing.F) {
	for _, seed := range []string{"", "#EXTM3U\n#EXTINF:1,Fixture\nMusic/track.wav\n", "\ufefftrack.wav\r\ntrack.wav\n", "file://localhost/a.wav\nhttps://invalid.example/a.wav\n", "file://remote/a.wav\nfile:///a%00.wav\n", "../x.wav\n\\\\server\\share\\a.wav\n", "\xff\x00", strings.Repeat("x", 64<<10)} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		refs, e := readM3UReferences(bytes.NewReader(data))
		// An empty index is intentional: even arbitrary absolute paths,
		// URLs and traversal references cannot cause file stat/read.
		songs, report, err := parseM3U(bytes.NewReader(data), ".", m3uLocalIndex{})
		if (e == nil) != (err == nil) {
			t.Fatal("inconsistent parser validation")
		}
		if err != nil {
			return
		}
		if len(refs) > maxM3UEntries || len(refs) > len(data) || len(songs) != 0 || report.accepted != 0 || report.duplicates != 0 || report.total != len(refs) || report.unsupported+report.unavailable != report.total {
			t.Fatal("playlist bounds/accounting violated")
		}
		for _, ref := range refs {
			if len(ref) > maxM3ULine || strings.ContainsRune(ref, '\n') || !utf8.ValidString(ref) {
				t.Fatal("invalid reference admitted")
			}
			if path, ok := m3uLocalReference(".", ref); ok {
				if !filepath.IsAbs(path) || localfile.IsUNC(path) || strings.ContainsAny(path, "\x00\r\n") {
					t.Fatal("unsafe accepted local reference")
				}
			}
		}
	})
}

func FuzzNadaLRC(f *testing.F) {
	for _, seed := range []string{"", "[00:01.50]Synthetic label\n[00:02.25]Another label", "[00:03][00:01]Shared fixture\n[offset:-500]", "[9999:59.999][offset:2147483647]Boundary", "[10000:01]invalid\n[0:NaN]invalid\n[0:+Inf]invalid", "[ti:Sample]\r\n\ufeffplain fixture", "\xff\x00", strings.Repeat("[0:0]", 100) + "Repeated fixture"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		for _, timed := range []bool{false, true} {
			doc := parseLyrics(data, timed)
			if len(doc.Lines) > len(data)+1 || (!utf8.Valid(data) && len(doc.Lines) != 0) {
				t.Fatal("lyric parser output unbounded or invalid UTF-8")
			}
			if doc.Timed != (timed && len(doc.Lines) > 0) {
				t.Fatal("timed flag disagrees with content")
			}
			last := time.Duration(0)
			for _, line := range doc.Lines {
				if !utf8.ValidString(line.words) || line.at < last || line.at > 10000*time.Minute+10*time.Minute || (!timed && line.at != 0) {
					t.Fatal("invalid timestamp/text")
				}
				if !timed && strings.TrimSpace(line.words) == "" {
					t.Fatal("blank plain lyric line")
				}
				last = line.at
			}
		}
	})
}

// Keep positive baseline seeds meaningful: a parser that rejects every
// input would pass many safety invariants but should fail these checks.
func TestNadaParserFuzzSeedsAreMeaningful(t *testing.T) {
	q := compileLibrarySearch(`artist:"Fictional ensemble" duration:>=1m plays:>=2`)
	if q.invalid != "" || !q.matchesWithPlays(track{Artist: "Fictional ensemble", Length: 2 * time.Minute}, "fixture.wav", false, 2) {
		t.Fatal("valid query seed not matched", q.invalid)
	}
	_, report, e := parseM3U(strings.NewReader("#EXTM3U\nfixture.wav\n"), ".", m3uLocalIndex{})
	if e != nil || report.total != 1 || report.unavailable != 1 {
		t.Fatal("valid M3U seed not counted", report, e)
	}
	doc := parseLyrics([]byte("[0:01.25]Synthetic fixture"), true)
	if !doc.Timed || len(doc.Lines) != 1 || doc.Lines[0].at != 1250*time.Millisecond {
		t.Fatal("valid LRC seed not admitted", doc)
	}
}
