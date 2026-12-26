package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// Crossfade is intentionally bounded and opt-in. It uses two real MyGo
// streams and a complementary gain envelope, not a gapless PCM pipeline.
// MyGo doesn't expose buffer readiness or a sample-exact transition API.
type crossfadeSettings struct {
	CrossfadeSeconds int
}

func (s crossfadeSettings) duration() time.Duration {
	if s.CrossfadeSeconds < 2 || s.CrossfadeSeconds > 10 {
		return 0
	}
	return time.Duration(s.CrossfadeSeconds) * time.Second
}

// crossfadeState belongs to Nada's main thread. A single, read-only open
// worker and one ticker can run at a time. Their delivery is guarded by
// crossfade generation and the actual outgoing player identity.
type crossfadeState struct {
	fadeGeneration uint64
	fadeOutgoing   *audio.Player
	fadeSuppressed *audio.Player // canceled audible overlap; do not replay it on this track
	fadeIncoming   *audio.Player
	fadeSpectrum   *spectrumTap
	fadeSource     os.FileInfo
	fadeRootTicket libraryPlaybackRootTicket
	fadeKey        string
	fadePath       string
	fadeQueue      []string
	fadeDuration   time.Duration
	fadeOpening    bool
	fadeWorkerBusy bool
	fadeFailed     bool
	fadeActive     bool
	fadeReadyAt    time.Time
	fadeStartedAt  time.Duration
	fadeLastPos    time.Duration
	fadeLastTick   time.Time
	fadeAwaitEnd   time.Time

	fadeWatchPlayer *audio.Player
	fadeWatchStop   chan struct{}
}

const (
	fadeAhead  = 1600 * time.Millisecond
	fadeMargin = 500 * time.Millisecond
	fadeTick   = 30 * time.Millisecond
	fadePoll   = 250 * time.Millisecond
)

// Policy intentionally excludes repeat, shuffle, sleep timers, speed
// changes and pending Telegram downloads. A stream with an unknown or
// short duration uses the regular end callback instead.
func (a *app) crossfadeAllowed() bool {
	return a.gaplessActive() == nil && !a.abLoopState.hasMarkers(a.player) && a.crossfadeSettings.duration() > 0 &&
		a.playbackSettings.rate() == 1 &&
		!a.Shuffle && a.repeatMode() == repeatOff &&
		!a.sleepAtEnd && a.sleepUntil.IsZero() &&
		!a.queueEmpty && a.tg.want == "" && !a.scanning &&
		a.player != nil && a.fadeSuppressed != a.player
}

func (a *app) crossfadeKey() (key, path string, ok bool) {
	key, ok = a.nextQueueKey(1, true)
	if !ok || key == "" || key == a.Last {
		return "", "", false
	}
	t, ok := a.songs[key]
	if !ok || t.Length <= a.crossfadeSettings.duration()+fadeMargin {
		return "", "", false
	}
	path = key
	if strings.HasPrefix(key, "tg:") || a.tg.files[key] != 0 {
		path = a.cachedTrackPath(key)
	}
	if path == "" {
		return "", "", false
	}
	return key, path, true
}

func (a *app) fadeMatches() bool {
	if !a.crossfadeAllowed() ||
		a.fadeOutgoing == nil || a.player != a.fadeOutgoing ||
		a.fadeDuration != a.crossfadeSettings.duration() ||
		!slices.Equal(a.fadeQueue, a.Queue) {
		return false
	}
	key, path, ok := a.crossfadeKey()
	return ok && key == a.fadeKey && path == a.fadePath
}

// cancelCrossfade closes every prefetched/playing secondary stream and
// invalidates a pending open. It restores the outgoing player's current
// normal volume. It must be called before transport/settings/queue edits;
// next watch tick can begin a new eligible transition after the edit.
func (a *app) cancelCrossfade() {
	a.fadeGeneration++
	if a.fadeIncoming != nil {
		a.fadeIncoming.Close()
	}
	if a.fadeActive && a.fadeOutgoing != nil && a.fadeOutgoing == a.player {
		a.fadeSuppressed = a.fadeOutgoing
		a.fadeOutgoing.SetVolume(a.playVolume(a.Last))
	}
	a.fadeOutgoing = nil
	a.fadeIncoming = nil
	a.fadeSpectrum = nil
	a.fadeSource = nil
	a.fadeRootTicket = libraryPlaybackRootTicket{}
	a.fadeKey = ""
	a.fadePath = ""
	a.fadeQueue = nil
	a.fadeDuration = 0
	a.fadeOpening = false
	a.fadeFailed = false
	a.fadeActive = false
	a.fadeReadyAt = time.Time{}
	a.fadeStartedAt = 0
	a.fadeLastPos = 0
	a.fadeLastTick = time.Time{}
	a.fadeAwaitEnd = time.Time{}
}

func (a *app) stopCrossfadeWatch() {
	if a.fadeWatchStop != nil {
		close(a.fadeWatchStop)
		a.fadeWatchStop = nil
	}
	a.fadeWatchPlayer = nil
}

// crossfadeWatch is cheap and idempotent. No dependency on rendering
// frames means a minimized window can still transition. At shutdown MyGo
// drops main dispatches; a dropped tick stops this worker.
func (a *app) crossfadeWatch() {
	p := a.player
	if a.fadeSuppressed != p {
		a.fadeSuppressed = nil
	}
	if a.win == nil || p == nil || !p.Playing() || a.crossfadeSettings.duration() == 0 || a.fadeSuppressed == p {
		if a.fadeIncoming == nil || !a.fadeActive {
			a.stopCrossfadeWatch()
		}
		return
	}
	if p == a.fadeWatchPlayer && a.fadeWatchStop != nil {
		return
	}
	a.stopCrossfadeWatch()
	stop := make(chan struct{})
	a.fadeWatchPlayer, a.fadeWatchStop = p, stop
	go func() {
		delay := time.Millisecond
		for {
			timer := time.NewTimer(delay)
			select {
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
			}
			delay = 0
			mygo.RunOnMain(func() {
				if a.fadeWatchStop != stop || a.player != p {
					return
				}
				delay = a.tickCrossfade(p, time.Now())
				if delay <= 0 {
					a.stopCrossfadeWatch()
				}
			})
			if delay <= 0 {
				return
			}
		}
	}()
}

// beginFadeOpen runs disk/decoder opening off the main thread. OpenStream
// owns the opened file after success and closes it when its player closes.
func (a *app) beginFadeOpen(p *audio.Player, key, path string) {
	if a.fadeWorkerBusy {
		return
	}
	a.cancelCrossfade()
	a.fadeOutgoing = p
	a.fadeGeneration++
	gen := a.fadeGeneration
	a.fadeKey, a.fadePath = key, path
	a.fadeQueue = slices.Clone(a.Queue)
	a.fadeDuration = a.crossfadeSettings.duration()
	ticket, err := a.libraryPlaybackTicket(key)
	if err != nil {
		a.fadeFailed = true
		return
	}
	a.fadeRootTicket = ticket
	a.fadeOpening = true
	a.fadeWorkerBusy = true
	control := a.equalizerControl()
	spec := a.spectrumControl()
	go func() {
		var source os.FileInfo
		// ticket is immutable; this worker never reads a mutable app status.
		next, tap, _ := openRootCheckedPlayer(ticket, path, control, spec, &source)
		delivered := false
		mygo.RunOnMain(func() {
			delivered = true
			a.acceptFadeOpenSource(gen, p, next, time.Now(), source, tap)
		})
		// RunOnMain drops pending work after app shutdown.
		if !delivered && next != nil {
			next.Close()
		}
	}()
}

// Do not crash the app or leak a file when an optional prefetched
// source has a malformed header. Normal playback can report its own error.
func openCrossfadeStream(path string, controls ...*equalizerControl) *audio.Player {
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return nil
	}
	var ctl *equalizerControl
	if len(controls) > 0 {
		ctl = controls[0]
	}
	p, err := openEQPlayer(path, ctl)
	if err != nil {
		return nil
	}
	return p
}

// acceptFadeOpen is isolated to allow stale-generation and short-track
// rejection to be tested without a physical audio device.
func (a *app) acceptFadeOpen(gen uint64, p, next *audio.Player, ready time.Time, taps ...*spectrumTap) {
	a.acceptFadeOpenSource(gen, p, next, ready, nil, taps...)
}
func (a *app) acceptFadeOpenSource(gen uint64, p, next *audio.Player, ready time.Time, source os.FileInfo, taps ...*spectrumTap) {
	a.fadeWorkerBusy = false
	if gen != a.fadeGeneration || p != a.player || !a.fadeOpening ||
		!p.Playing() || !a.fadeMatches() {
		if next != nil {
			next.Close()
		}
		return
	}
	a.fadeOpening = false
	if next == nil || next.Duration() <= a.fadeDuration+fadeMargin || !a.fadeRootStillValid() {
		if next != nil {
			next.Close()
		}
		a.fadeFailed = true
		return
	}
	a.fadeIncoming = next
	a.fadeSource = source
	if len(taps) > 0 {
		a.fadeSpectrum = taps[0]
	}
	a.fadeReadyAt = ready
	next.SetVolume(0).SetLoop(false)
	a.applyPlaybackControls(next)
}

func crossfadeProgress(position, start, end time.Duration) float64 {
	if end <= start {
		return 1
	}
	return min(1, max(0, float64(position-start)/float64(end-start)))
}

func crossfadeGains(progress, from, to float64) (float64, float64) {
	if math.IsNaN(progress) || math.IsInf(progress, 0) {
		progress = 0
	}
	progress = min(1, max(0, progress))
	return from * (1 - progress), to * progress
}

// setFadeGains uses actual stream volumes, with the existing ReplayGain
// multiplier. Linear complementary gains avoid the extra combined gain of
// equal-power fades on correlated signals. MyGo ramps changes over 5 ms.
func (a *app) setFadeGains(progress float64) {
	from := a.playVolume(a.Last)
	to := a.playVolume(a.fadeKey)
	from, to = crossfadeGains(progress, from, to)
	a.fadeOutgoing.SetVolume(from)
	a.fadeIncoming.SetVolume(to)
}

func (a *app) beginFadePlayback(pos time.Duration, now time.Time) {
	// The incoming decoder may have been open for more than a second.
	// Recheck once at the audible handoff, not on every fade tick.
	if !a.fadeRootStillValid() {
		a.cancelCrossfade()
		a.fadeSuppressed = a.player
		return
	}
	a.fadeStartedAt = pos
	a.fadeLastPos = pos
	a.fadeLastTick = now
	a.fadeActive = true
	a.setFadeGains(0)
	a.fadeIncoming.Play()
}

func (a *app) tickCrossfade(p *audio.Player, now time.Time) time.Duration {
	if p != a.player || p == nil || a.crossfadeSettings.duration() == 0 || a.fadeSuppressed == p {
		a.cancelCrossfade()
		return 0
	}
	if !a.crossfadeAllowed() {
		a.cancelCrossfade()
		if !p.Playing() {
			return 0
		}
		return fadePoll
	}
	if a.fadeOutgoing != nil && !a.fadeMatches() {
		a.cancelCrossfade()
	}
	if !p.Playing() {
		// Natural EOF is delivered independently by the OnEnd callback. Do
		// not close a valid fading candidate before that callback promotes.
		if a.fadeActive {
			if a.fadeAwaitEnd.IsZero() {
				a.fadeAwaitEnd = now
			}
			if now.Sub(a.fadeAwaitEnd) < 350*time.Millisecond {
				return fadeTick
			}
		}
		a.cancelCrossfade()
		return 0
	}
	a.fadeAwaitEnd = time.Time{}
	duration := p.Duration()
	requested := a.crossfadeSettings.duration()
	if duration <= requested+fadeMargin {
		a.cancelCrossfade()
		return fadePoll
	}
	pos := p.Position()
	remaining := duration - pos
	if a.fadeActive {
		// Defensive guard for a seek that accidentally bypasses a caller
		// hook. A slow main-thread tick is allowed to advance normally.
		elapsed := max(0, now.Sub(a.fadeLastTick))
		if pos+150*time.Millisecond < a.fadeLastPos ||
			pos-a.fadeLastPos > elapsed+500*time.Millisecond ||
			a.fadeIncoming == nil || !a.fadeIncoming.Playing() {
			a.cancelCrossfade()
			return fadePoll
		}
		a.fadeLastPos, a.fadeLastTick = pos, now
		a.setFadeGains(crossfadeProgress(pos, a.fadeStartedAt, duration))
		return fadeTick
	}
	if remaining <= fadeMargin {
		// Never begin a vanishingly short late transition.
		return fadePoll
	}
	if remaining > requested+fadeAhead {
		if a.fadeOutgoing != nil {
			a.cancelCrossfade()
		}
		return fadePoll
	}
	if a.fadeIncoming == nil {
		if a.fadeOpening || a.fadeWorkerBusy || a.fadeFailed {
			return fadeTick
		}
		if key, path, ok := a.crossfadeKey(); ok {
			a.beginFadeOpen(p, key, path)
		}
		return fadePoll
	}
	// OpenStream starts decoding in a goroutine before playback, but MyGo
	// has no ready signal. A conservative prefetch interval gives a local
	// stream a head start. If a slow decoder is starved, it falls back to
	// its existing decoder behavior rather than claiming seamless PCM.
	if remaining <= requested && now.Sub(a.fadeReadyAt) >= 120*time.Millisecond {
		a.beginFadePlayback(pos, now)
		return fadeTick
	}
	return fadeTick
}

// crossfadeEnded is called only from the outgoing player's natural OnEnd
// callback, on the main thread. A valid incoming stream is already
// playing. Transfer ownership and metadata without seeking/restarting.
func (a *app) crossfadeEnded(p *audio.Player) bool {
	if p != a.player {
		return false
	}
	if !a.fadeActive || a.fadeIncoming == nil || !a.fadeIncoming.Playing() ||
		!a.fadeMatches() || !a.fadeRootStillValid() {
		a.cancelCrossfade()
		return false
	}
	next, key, path, tap, source := a.fadeIncoming, a.fadeKey, a.fadePath, a.fadeSpectrum, a.fadeSource
	// Detach before cancel/close/adopt so shared lifecycle code cannot
	// close the incoming player being promoted.
	a.fadeIncoming = nil
	a.fadeActive = false
	a.cancelCrossfade()
	a.stopCrossfadeWatch()
	p.Close()
	a.player = nil
	a.file = nil
	a.currentSpectrum = tap
	next.SetVolume(a.playVolume(key))
	a.adoptPlayer(key, path, next, source)
	a.save()
	a.crossfadeWatch()
	return true
}

func (s screen) crossfadePreferences() {
	c := s.c
	s.text("Crossfade (experimental)").Font("Onest Bold").FontSize(13)
	ui.Row(c).Wrap().Gap(8).Children(func() {
		for _, seconds := range []int{0, 2, 4, 6, 8, 10} {
			label := "Off"
			if seconds > 0 {
				label = fmt.Sprintf("%d sec", seconds)
			}
			selected := s.crossfadeSettings.duration() == time.Duration(seconds)*time.Second
			s.option(label, selected, func() {
				s.cancelCrossfade()
				if seconds > 0 {
					s.detachGapless()
					s.GaplessEnabled = false
				}
				s.CrossfadeSeconds = seconds
				s.save()
				s.crossfadeWatch()
			})
		}
	})
	s.text("Overlap local and cached tracks at 1x. Shuffle, repeat and sleep timers use regular transitions.").FontSize(12).TextColor(s.mut)
}
