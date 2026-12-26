package main

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// Opt-in compatible lossless runs. One real decoder/player maintains a
// continuous PCM timeline; public transport and history remain track-relative.
type gaplessSettings struct {
	GaplessEnabled bool
}

type gaplessPlayback struct {
	decoder  *gaplessDecoder
	tap      *spectrumTap
	player   *audio.Player
	keys     []string
	index    int
	finished bool
	stop     chan struct{}
}

func (a *app) gaplessAllowed() bool {
	return a.GaplessEnabled && a.crossfadeSettings.duration() == 0 &&
		a.playbackSettings.rate() == 1 && !a.EqualizerEnabled &&
		(a.ReplayGainMode == "" || a.ReplayGainMode == "Off") &&
		!a.Shuffle && a.repeatMode() == repeatOff &&
		!a.sleepAtEnd && a.sleepUntil.IsZero()
}

// Pre-open a bounded compatible prefix. No remote downloads or lossy padding
// guesses. If opening or compatibility fails, ordinary playback still works.
func (a *app) openGaplessPlayback(key string, intent *playbackIntent) *gaplessPlayback {
	if !a.gaplessAllowed() || strings.HasPrefix(key, "tg:") {
		return nil
	}
	order := a.Queue
	if intent != nil && intent.replaceQueue {
		order = uniqueQueueKeys(intent.keys)
	} else if a.queueEmpty {
		return nil
	}
	index := slices.Index(order, key)
	if index < 0 || index+1 >= len(order) {
		return nil
	}
	var inputs []gaplessInput
	var keys []string
	for _, candidate := range order[index:min(len(order), index+12)] {
		if strings.HasPrefix(candidate, "tg:") || !a.queueTrackAvailable(candidate) {
			break
		}
		ticket, err := a.libraryPlaybackTicket(candidate)
		if err != nil {
			break
		}
		in, err := openRootCheckedGaplessInput(ticket, candidate)
		if err != nil {
			break
		}
		if len(inputs) > 0 && (in.decoder.SampleRate() != inputs[0].decoder.SampleRate() ||
			in.decoder.Channels() != inputs[0].decoder.Channels()) {
			in.close()
			break
		}
		inputs = append(inputs, in)
		keys = append(keys, candidate)
	}
	if len(inputs) >= 2 {
		if d, err := newGaplessRun(inputs); err == nil {
			p, tap := makeSpectrumPlayer(d, a.spectrumControl())
			return &gaplessPlayback{decoder: d, player: p, tap: tap, keys: keys}
		}
	}
	for _, in := range inputs {
		in.close()
	}
	return nil
}

func (a *app) gaplessActive() *gaplessPlayback {
	if a.gapless != nil && a.gapless.player == a.player {
		return a.gapless
	}
	return nil
}

// All externally visible positions are relative to the current track,
// not the concatenated player. The mapping uses its audible clock rather
// than the decoder's one-second read-ahead.
func (a *app) trackPosition() time.Duration {
	if a.player == nil {
		return a.Position
	}
	if r := a.gaplessActive(); r != nil {
		return max(0, min(r.decoder.SegmentDuration(r.index), a.player.Position()-r.decoder.SegmentStart(r.index)))
	}
	return a.player.Position()
}

func (a *app) trackDuration() time.Duration {
	if r := a.gaplessActive(); r != nil {
		return r.decoder.SegmentDuration(r.index)
	}
	if a.player != nil {
		return a.player.Duration()
	}
	return a.songs[a.Last].Length
}

// Advance identity/history only when playback crosses an audible boundary.
// Multiple short tracks can pass while the window is busy; credit the
// actually heard starts in order, then load only the final artwork/lyrics.
func (a *app) syncGapless() bool {
	r := a.gaplessActive()
	if r == nil {
		return false
	}
	pos := r.player.Position()
	if failedAt, failed := r.decoder.FailedAt(); failed {
		pos = min(pos, max(0, failedAt-time.Second/time.Duration(r.decoder.SampleRate())))
	}
	segment := r.decoder.SegmentAt(pos)
	if segment.Index <= r.index || segment.Index >= len(r.keys) {
		return false
	}
	now := time.Now()
	for i := r.index + 1; i <= segment.Index; i++ {
		key := r.keys[i]
		a.recordStart(key, now)
		a.appendHistory(key, now)
		a.Recent = uniqueFront(key, a.Recent)
		a.Recent = a.Recent[:min(len(a.Recent), 80)]
	}
	r.index = segment.Index
	a.Last = r.keys[r.index]
	a.playerSource = r.decoder.SegmentFileInfo(r.index)
	a.eq = 0
	a.lineIndex = -1
	a.loadArt(a.Last)
	a.cached = false
	a.Position = segment.Position
	return true
}

func (a *app) stopGaplessWatch() {
	if r := a.gapless; r != nil && r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
}

func (a *app) gaplessWatch() {
	r := a.gaplessActive()
	if r == nil || a.win == nil || !r.player.Playing() || r.stop != nil {
		return
	}
	stop := make(chan struct{})
	r.stop = stop
	go func() {
		ticker := time.NewTicker(60 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			keep := false
			mygo.RunOnMain(func() {
				if a.gaplessActive() != r || r.stop != stop {
					return
				}
				if a.syncGapless() {
					a.save()
					a.refresh()
				}
				keep = r.player.Playing()
				if !keep {
					a.stopGaplessWatch()
				}
			})
			if !keep {
				return
			}
		}
	}()
}

// Editing a preloaded queue or changing an incompatible playback mode
// first releases the concatenated run. Resume the audible track from its
// relative position, preserving pause and history. On failure stop safely
// rather than letting a removed/preloaded track continue playing.
func (a *app) detachGapless() {
	r := a.gaplessActive()
	if r == nil {
		return
	}
	a.syncGapless()
	playing := r.player.Playing()
	r.player.Pause()
	pos := a.trackPosition()
	key := a.Last
	oldSource := r.decoder.SegmentFileInfo(r.index)
	a.stopGaplessWatch()
	a.gapless = nil
	r.player.Close()
	a.player = nil
	a.file = nil
	a.playerSource = nil
	a.currentSpectrum = nil
	a.Position = pos
	ticket, ticketErr := a.libraryPlaybackTicket(key)
	if ticketErr != nil {
		a.msg = ticketErr.Error()
		return
	}
	var source os.FileInfo
	p, tap, err := openRootCheckedPlayer(ticket, key, a.equalizerControl(), a.spectrumControl(), &source)
	if err != nil {
		a.msg = "Could not resume the current track: " + err.Error()
		return
	}
	if oldSource == nil || !sameWaveFile(oldSource, source) {
		p.Close()
		a.msg = "Current audio file changed; reopen the track."
		return
	}
	p.Seek(min(pos, p.Duration()))
	p.SetVolume(a.playVolume(key)).SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
	a.applyPlaybackControls(p)
	a.player = p
	a.playerSource = source
	a.currentSpectrum = tap
	a.bindPlayerEnd(p)
	if playing {
		p.Play()
	}
}

func (a *app) setGapless(enabled bool) {
	if a.GaplessEnabled == enabled {
		return
	}
	a.detachGapless()
	a.cancelCrossfade()
	a.GaplessEnabled = enabled
	if enabled {
		a.CrossfadeSeconds = 0
	}
	a.save()
	a.refresh()
}

func (s screen) gaplessPreferences() {
	s.text("Gapless playback (experimental)").Font("Onest Bold").FontSize(13)
	ui.Row(s.c).Gap(8).Children(func() {
		s.option("Off", !s.GaplessEnabled, func() { s.setGapless(false) })
		s.option("On", s.GaplessEnabled, func() { s.setGapless(true) })
	})
	s.text("Compatible local WAV/FLAC at 1x, starting with the next playback.").FontSize(12).TextColor(s.mut)
	s.text("EQ, ReplayGain, repeat, shuffle and sleep use regular transitions.").FontSize(12).TextColor(s.mut)
	if r := s.gaplessActive(); r != nil {
		s.text("Continuous lossless playback active").FontSize(12).TextColor(s.mut)
	}
}
