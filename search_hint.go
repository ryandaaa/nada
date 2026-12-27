package main

import "time"

const defaultSearchHint = "Search songs, artists, albums"

var searchHints = []string{
	defaultSearchHint,
	`Try artist:"Name"`,
	"Try duration:>=5m",
	"Try plays:0",
	"Try format:flac",
	"Try liked:yes",
	"Try source:local",
}

const (
	hintTypeStep    = 55 * time.Millisecond
	hintHold        = 3400 * time.Millisecond
	hintEraseStep   = 24 * time.Millisecond
	hintReducedHold = 4 * time.Second
)

// The hint is display text only; the input's bound query never changes.
// Schedule exactly the next glyph or hold boundary instead of a permanent
// frame timer; hints are short ASCII examples but rune-safe for future copy.
func searchHintAt(elapsed time.Duration, reduceMotion bool) (string, time.Duration) {
	elapsed = max(0, elapsed)
	if reduceMotion {
		i := int(elapsed/hintReducedHold) % len(searchHints)
		return searchHints[i], hintReducedHold - elapsed%hintReducedHold
	}
	var cycle time.Duration
	for _, hint := range searchHints {
		n := time.Duration(len([]rune(hint)))
		cycle += n*(hintTypeStep+hintEraseStep) + hintHold
	}
	// Show the familiar search placeholder immediately; start typing the
	// other examples after its first hold.
	t := (elapsed + time.Duration(len([]rune(searchHints[0])))*hintTypeStep) % cycle
	for _, hint := range searchHints {
		runes := []rune(hint)
		n := time.Duration(len(runes))
		typing, erasing := n*hintTypeStep, n*hintEraseStep
		if t < typing {
			count := min(len(runes), int(t/hintTypeStep)+1)
			return string(runes[:count]), hintTypeStep - t%hintTypeStep
		}
		t -= typing
		if t < hintHold {
			return hint, hintHold - t
		}
		t -= hintHold
		if t < erasing {
			count := max(1, len(runes)-int(t/hintEraseStep))
			return string(runes[:count]), hintEraseStep - t%hintEraseStep
		}
		t -= erasing
	}
	return defaultSearchHint, hintHold
}

func (s screen) searchPlaceholder() string {
	// Only the deliberately opened Search page animates. Home, Library,
	// other views, and real typed queries stay quiet.
	if s.page != "Search" || s.query != "" {
		s.searchHintSince = time.Time{}
		return defaultSearchHint
	}
	now := s.c.Now()
	if s.searchHintSince.IsZero() || now.Before(s.searchHintSince) {
		s.searchHintSince = now
	}
	value, next := searchHintAt(now.Sub(s.searchHintSince), s.c.Preferences().ReduceMotion)
	s.c.After(next)
	return value
}
