package main

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

func abLoopSilent(t *testing.T) *audio.Player {
	t.Helper()
	// Actual streaming WAV decoder, silence only.
	const rate, frames = 48000, 48000 * 3
	data := make([]byte, 44+frames*2)
	copy(data[:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	copy(data[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], rate)
	binary.LittleEndian.PutUint32(data[28:32], rate*2)
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], frames*2)
	d, format, err := audio.NewDecoder(bytes.NewReader(data))
	if err != nil || format != "wav" {
		t.Fatal("silent WAV fixture", format, err)
	}
	return audio.NewPlayer(d)
}
func TestABLoopValidateMarkerState(t *testing.T) {
	p, other := abLoopSilent(t), abLoopSilent(t)
	defer p.Close()
	defer other.Close()
	var s abLoopState
	if s.markA(nil, 0) == nil || s.markB(p, time.Second) == nil || s.markA(p, -time.Second) == nil || s.markA(p, p.Duration()) == nil {
		t.Fatal("accepted invalid marker")
	}
	if err := s.markA(p, 0); err != nil || !s.pendingFor(p) || p.Loop() {
		t.Fatal("mark A", err)
	}
	if s.markA(other, 0) == nil || s.markB(other, time.Second) == nil || s.markB(p, abLoopMinimum-time.Nanosecond) == nil || s.markB(p, p.Duration()+time.Nanosecond) == nil {
		t.Fatal("accepted invalid B")
	}
	if err := s.markB(p, time.Second); err != nil || !s.activeFor(p) || !p.Loop() {
		t.Fatal("mark B", err)
	}
	if p.Playing() {
		t.Fatal("loop activation unexpectedly started paused player")
	}
	if !s.contains(p, 0) || s.contains(p, time.Second) || s.contains(other, 0) || s.markA(p, 0) == nil {
		t.Fatal("marker range")
	}
	if a, b, pending, active := s.points(p); a != 0 || b != time.Second || pending || !active {
		t.Fatal("points", a, b, pending, active)
	}
	s.clear(p, false)
	s.clear(p, false)
	if p.Loop() || s.hasMarkers(p) || p.Playing() {
		t.Fatal("clear failed")
	}
}
func TestABLoopRealClockWrapAndClear(t *testing.T) {
	p := abLoopSilent(t)
	defer p.Close()
	var s abLoopState
	a, b := 400*time.Millisecond, 800*time.Millisecond
	if err := s.markA(p, a); err != nil {
		t.Fatal(err)
	}
	if err := s.markB(p, b); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{}, 1)
	off := p.OnEnd(func() {
		select {
		case ended <- struct{}{}:
		default:
		}
	})
	defer off()
	p.Play()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	var prev time.Duration
	wraps := 0
	for wraps < 2 {
		select {
		case <-ended:
			t.Fatal("OnEnd fired during A-B loop")
		case <-timer.C:
			t.Fatal("loop clock did not wrap", prev, wraps)
		case <-tick.C:
			pos := p.Position()
			if pos < prev-150*time.Millisecond {
				wraps++
			}
			if pos < a-40*time.Millisecond || pos > b+40*time.Millisecond {
				t.Fatal("loop clock outside range", pos)
			}
			prev = pos
		}
	}
	p.Pause()
	s.clear(p, true)
	if p.Playing() || !p.Loop() || s.hasMarkers(p) {
		t.Fatal("whole repeat not restored")
	}
	// Clear's zero-range reset must allow playback past old B even when
	// whole-track repeat is enabled. Seek just after B, then play.
	p.Seek(b + 100*time.Millisecond)
	p.Play()
	timer.Reset(2 * time.Second)
	for p.Position() < b+300*time.Millisecond {
		select {
		case <-timer.C:
			t.Fatal("old range survived clearing", p.Position())
		case <-tick.C:
		}
	}
	p.Pause()
}
func TestABLoopClearPendingPreservesRepeat(t *testing.T) {
	p := abLoopSilent(t)
	defer p.Close()
	p.SetLoop(true)
	var s abLoopState
	if err := s.markA(p, time.Second); err != nil {
		t.Fatal(err)
	}
	s.clear(p, true)
	if !p.Loop() || s.hasMarkers(p) {
		t.Fatal("pending A changed repeat")
	}
}
