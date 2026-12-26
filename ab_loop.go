package main

import (
	"errors"
	"time"

	"github.com/egoist/mygo/audio"
)

// A–B markers are temporary and bound to one single-track player. The
// native decoder loops between them; no timer-driven seek or invented PCM.
// A caller must detach a concatenated gapless player before marking A.
const abLoopMinimum = 250 * time.Millisecond

var (
	errABLoopSource = errors.New("A–B loop needs a playing track with known duration")
	errABLoopStart  = errors.New("Set A first")
	errABLoopRange  = errors.New("B must be at least 250 ms after A")
	errABLoopActive = errors.New("Clear the A–B loop before setting a new A")
)

// Main-thread-only runtime state. It is not persisted. A paused player is
// valid, allowing exact selection without playing through the marker.
type abLoopState struct {
	player *audio.Player
	a, b   time.Duration
}

func (s *abLoopState) pendingFor(p *audio.Player) bool {
	return p != nil && s.player == p && s.b == 0
}
func (s *abLoopState) activeFor(p *audio.Player) bool {
	return p != nil && s.player == p && s.b > s.a
}
func (s *abLoopState) hasMarkers(p *audio.Player) bool {
	return s.pendingFor(p) || s.activeFor(p)
}
func (s *abLoopState) points(p *audio.Player) (a, b time.Duration, pending, active bool) {
	if !s.hasMarkers(p) {
		return 0, 0, false, false
	}
	return s.a, s.b, s.pendingFor(p), s.activeFor(p)
}

// Caller supplies the current track-relative position or an explicit
// timeline position. Reject invalid positions instead of silently clamping.
func (s *abLoopState) markA(p *audio.Player, pos time.Duration) error {
	if p == nil || p.Duration() < abLoopMinimum {
		return errABLoopSource
	}
	if s.player != nil && s.player != p {
		return errABLoopActive
	}
	if s.activeFor(p) {
		return errABLoopActive
	}
	if pos < 0 || pos > p.Duration()-abLoopMinimum {
		return errABLoopRange
	}
	s.player, s.a, s.b = p, pos, 0
	return nil
}
func (s *abLoopState) markB(p *audio.Player, pos time.Duration) error {
	if !s.pendingFor(p) {
		return errABLoopStart
	}
	if p.Duration() < abLoopMinimum || pos > s.player.Duration() || pos < s.a || pos-s.a < abLoopMinimum {
		return errABLoopRange
	}
	// MyGo rounds to source frames. The minimum length means A/B cannot
	// collapse to the same frame for normal decoded audio. Explicit seek
	// flushes the old read-ahead queue after setting the range.
	p.SetLoopRange(s.a, pos)
	p.Seek(s.a)
	s.b = pos
	return nil
}

// contains tells transport whether an explicit seek stays within an active
// range. The end is exclusive. Outside seeks must clear first, because
// MyGo's loop range would otherwise wrap immediately to A.
func (s *abLoopState) contains(p *audio.Player, pos time.Duration) bool {
	return s.activeFor(p) && pos >= s.a && pos < s.b
}

// clear is safe for repeated calls. Pass the currently owned player and
// desired whole-track repeat state; never touch an already replaced player.
// MyGo SetLoop(false) preserves loopStart/loopEnd internally; reset both
// markers before restoring whole-track repeat. Seek flushes stale buffered
// looping PCM while preserving Play/Pause state.
func (s *abLoopState) clear(p *audio.Player, repeatOne bool) {
	if s.activeFor(p) {
		pos := p.Position()
		p.SetLoopRange(0, 0)
		p.SetLoop(repeatOne)
		p.Seek(pos)
	}
	*s = abLoopState{}
}
