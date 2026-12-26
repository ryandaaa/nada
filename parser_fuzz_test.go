package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Local parsers only. Inputs are synthetic headers/text or Go-generated
// mutations; no audio output, remote files, external URLs, or user media.
// The harness adds its own 64 KiB cap regardless of production limits.
const parserFuzzMaxBytes = 64 << 10

func FuzzNadaAIFFHeader(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("FORM\x00\x00\x00\x04AIFF"))
	f.Add([]byte("FORM\xff\xff\xff\xffAIFC"))
	for _, bits := range []int{8, 16, 24, 32} {
		for _, little := range []bool{false, true} {
			b, _ := makeAIFFFixture(bits, 2, 44100, little)
			f.Add(b)
			f.Add(b[:len(b)-1])
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		d, err := openAIFF(bytes.NewReader(data))
		if err != nil {
			return
		}
		if d == nil || d.Channels() < 1 || d.Channels() > 2 || d.SampleRate() < 1 || d.SampleRate() > 384000 || d.Len() <= 0 || d.Len() > int64(len(data)) {
			t.Fatal("invalid successful AIFF descriptor")
		}
		if err = d.SetPosition(-1); err == nil {
			t.Fatal("negative frame seek accepted")
		}
		if err = d.SetPosition(d.Len() + 1); err == nil {
			t.Fatal("seek beyond end accepted")
		}
		if err = d.SetPosition(d.Len() / 2); err != nil {
			t.Fatalf("valid frame seek failed: %v", err)
		}
		buf := make([]float32, 32*d.Channels())
		n, e := d.Read(buf)
		if n < 0 || n > len(buf) || n%d.Channels() != 0 || int64(n/d.Channels()) > d.Len()-d.Len()/2 || n == 0 && e == nil {
			t.Fatal("invalid bounded sample count")
		}
		for _, x := range buf[:n] {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || x < -1 || x > 1 {
				t.Fatal("invalid PCM sample")
			}
		}
		if err = d.SetPosition(d.Len()); err != nil {
			t.Fatal("seek EOF failed", err)
		}
		if n, e = d.Read(buf); n != 0 || e != io.EOF {
			t.Fatal("EOF read produced data", n, e)
		}
	})
}

// Minimal in-memory ISO BMFF metadata fixture. There are no packet/media
// data or samples. The lossless config permits exercising the deep movie
// header parser without invoking the actual player or a network service.
func fuzzMP4Box(kind string, body ...[]byte) []byte {
	b := make([]byte, 8)
	copy(b[4:], kind)
	for _, x := range body {
		b = append(b, x...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}
func fuzzMP4Header(ticks uint64, timescale uint32, sampleBoxes ...[]byte) []byte {
	mdhd := make([]byte, 32)
	mdhd[0] = 1
	binary.BigEndian.PutUint32(mdhd[20:], timescale)
	binary.BigEndian.PutUint64(mdhd[24:], ticks)
	hdlr := make([]byte, 12)
	copy(hdlr[8:], "soun")
	cookie := make([]byte, 24)
	binary.BigEndian.PutUint32(cookie, 64)
	cookie[5], cookie[6], cookie[7], cookie[8], cookie[9] = 16, 40, 10, 14, 2
	binary.BigEndian.PutUint32(cookie[20:], 48000)
	entry := fuzzMP4Box("alac", make([]byte, 28), fuzzMP4Box("alac", make([]byte, 4), cookie))
	stsd := fuzzMP4Box("stsd", make([]byte, 8), entry)
	stbl := fuzzMP4Box("stbl", append([][]byte{stsd}, sampleBoxes...)...)
	mdia := fuzzMP4Box("mdia", fuzzMP4Box("mdhd", mdhd), fuzzMP4Box("hdlr", hdlr), fuzzMP4Box("minf", stbl))
	return append(fuzzMP4Box("ftyp", []byte("M4A \x00\x00\x00\x00")), fuzzMP4Box("moov", fuzzMP4Box("trak", mdia))...)
}
func FuzzNadaMP4Header(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0, 8, 'f', 't', 'y', 'p'})
	f.Add([]byte{0, 0, 0, 1, 'f', 't', 'y', 'p', 255, 255, 255, 255, 255, 255, 255, 255})
	b := fuzzMP4Header(48000, 48000)
	f.Add(b)
	f.Add(b[:len(b)-1])
	f.Add(fuzzMP4Header(0, 48000))
	f.Add(fuzzMP4Header(48000, 0))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > parserFuzzMaxBytes {
			return
		}
		bounds := checkMP4HeaderBounds(bytes.NewReader(data), int64(len(data)))
		codec, duration, err := probeMP4Reader(bytes.NewReader(data), int64(len(data)))
		if bounds != nil && err == nil {
			t.Fatal("probe bypassed header bounds")
		}
		if err == nil && (duration <= 0 || codec != "alac" && codec != "fLaC") {
			t.Fatal("invalid successful MP4 metadata")
		}
	})
}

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
				if !filepath.IsAbs(path) || uncPath(path) || strings.ContainsAny(path, "\x00\r\n") {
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
	data, _ := makeAIFFFixture(16, 2, 44100, false)
	d, err := openAIFF(bytes.NewReader(data))
	if err != nil || d.Len() != 3 || d.SampleRate() != 44100 {
		t.Fatal("valid AIFF seed not admitted", err)
	}
	h := fuzzMP4Header(48000, 48000)
	codec, duration, e := probeMP4Reader(bytes.NewReader(h), int64(len(h)))
	if e != nil || codec != "alac" || duration != time.Second {
		t.Fatal("valid metadata-only MP4 seed not admitted", codec, duration, e)
	}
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
