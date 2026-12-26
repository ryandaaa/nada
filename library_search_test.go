package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestLibrarySearchFieldsAndPhrases(t *testing.T) {
	x := track{Title: "Midnight Train: Live", Artist: "The Open Road", Album: "A Long Journey", AlbumArtist: "Various Artists", Genre: "Jazz-Fusion", Year: 2024, Quality: [3]string{"FLAC"}}
	for _, q := range []string{
		"", "   ", "midnight road journey", "ROAD midnight", "\"midnight train\"", "artist:\"open road\" album:journey",
		"albumartist:\"Various Artists\" genre:jazz-fusion year:2024 format:flac source:local liked:yes",
		"artist:THE genre:fusion", "2024 flac", "train:", "\"midnight train", "year:2024 liked:true", "format:.FLAC",
	} {
		compiled := compileLibrarySearch(q)
		if !compiled.matches(x, "/private/fixture.bin", true) {
			t.Errorf("query %q did not match; %s", q, compiled.invalid)
		}
	}
	for _, q := range []string{
		"midnight missing", "\"train open\"", "artist:midnight", "albumartist:road", "genre:jazzfusion", "year:202", "year:1999",
		"format:mp3", "source:telegram", "liked:no", "foo:midnight", "\"artist:road\"", "private", "fixture.bin", "source:unknown",
	} {
		if compileLibrarySearch(q).matches(x, "/private/fixture.bin", true) {
			t.Errorf("query %q should not match", q)
		}
	}
	if !compileLibrarySearch("source:telegram liked:false").matches(x, "tg:chat:1", false) {
		t.Fatal("Telegram flags")
	}
	if !compileLibrarySearch("format:wav").matches(track{}, "/fixture.WAV", false) {
		t.Fatal("extension fallback")
	}
	if compileLibrarySearch("format:wav").matches(track{}, "tg:fixture.wav", false) {
		t.Fatal("Telegram identifier treated as path")
	}
	if !compileLibrarySearch("foo:bar").matches(track{Title: "foo:bar"}, "x", false) {
		t.Fatal("unknown prefix literal")
	}
	if !compileLibrarySearch(`artist:"The \"Open\" Road"`).matches(track{Artist: `The "Open" Road`}, "", false) {
		t.Fatal("escaped quote")
	}
}

func TestLibrarySearchUnicodeAndPunctuation(t *testing.T) {
	x := track{Title: "Straße – café Σίσυφος", Artist: "İstanbul", Genre: "R&B"}
	for _, q := range []string{"STRASSE", "CAFE\u0301", "σίΣΥΦΟΣ", "r&b", "–", "artist:i\u0307stanbul"} {
		if !compileLibrarySearch(q).matches(x, "x", false) {
			t.Errorf("Unicode query failed %q", q)
		}
	}
	for _, q := range []string{"cafe", "rb", "-", "artist:istanbul"} {
		if compileLibrarySearch(q).matches(x, "x", false) {
			t.Errorf("punctuation/accent lost %q", q)
		}
	}
	if !compileLibrarySearch("café\u2003STRASSE").matches(x, "x", false) {
		t.Fatal("unicode whitespace")
	}
}

func TestLibrarySearchBoundedAndIncomplete(t *testing.T) {
	for _, s := range []string{strings.Repeat("a", maxLibrarySearchBytes+1), strings.Repeat("a ", maxLibrarySearchTerms+1), "liked:maybe", "year:abc", "source:cloud", string([]byte{0xff})} {
		q := compileLibrarySearch(s)
		if q.invalid == "" || q.empty() || q.matches(track{Title: s}, "x", false) {
			t.Fatalf("invalid query not rejected: %.24q", s)
		}
	}
	for _, s := range []string{" ", "\"\"", "\t\n"} {
		if q := compileLibrarySearch(s); !q.empty() || !q.matches(track{}, "x", false) {
			t.Fatal("empty query", s, q)
		}
	}
	if q := compileLibrarySearch("artist:"); q.invalid != "" || q.empty() {
		t.Fatal("incomplete prefix incorrectly rejected")
	}
}

func TestLibrarySearchLargeLibrary(t *testing.T) {
	const count = 100000
	q := compileLibrarySearch("artist:\"fictional ensemble\" coastal genre:ambient year:2025 format:flac")
	matches := 0
	for i := range count {
		x := track{Title: "Coastal fixture", Artist: "Fictional Ensemble", Album: "Collected work", Genre: "Ambient", Year: 2025, Quality: [3]string{"FLAC"}}
		if i%10 != 0 {
			x.Artist = "Another fictional performer"
		}
		if q.matches(x, "/fixture.flac", false) {
			matches++
		}
	}
	if matches != count/10 {
		t.Fatal("incorrect large library count", matches)
	}
}
func BenchmarkLibrarySearch(b *testing.B) {
	q := compileLibrarySearch("artist:\"fictional ensemble\" coastal genre:ambient year:2025 format:flac")
	tracks := make([]track, 10000)
	for i := range tracks {
		tracks[i] = track{Title: fmt.Sprintf("Coastal fixture %05d", i), Artist: "Fictional Ensemble", Genre: "Ambient", Year: 2025, Quality: [3]string{"FLAC"}}
		if i%5 != 0 {
			tracks[i].Artist = "Another performer"
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, x := range tracks {
			_ = q.matches(x, "/fixture.flac", false)
		}
	}
}
