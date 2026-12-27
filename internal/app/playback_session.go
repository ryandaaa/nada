package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *app) close() {
	a.cancelMusicBrainz()
	a.cancelLRCLIB()
	a.abLoopState = abLoopState{}
	a.currentSpectrum = nil
	a.syncGapless()
	a.stopGaplessWatch()
	a.gapless = nil
	a.cancelTelegramPlayback()
	a.cancelCrossfade()
	a.stopCrossfadeWatch()
	if a.player != nil {
		a.player.Close()
		a.player = nil
		a.file = nil
	}
	a.playerSource = nil
}
func (a *app) start(k string) bool {
	a.cancelCrossfade()
	if a.libraryRootUnavailable(k) {
		a.pendingPlayback = nil
		a.msg = "Music folder unavailable. Reconnect it before playing this track."
		return false
	}
	if _, ok := a.songs[k]; !ok {
		return false
	}
	ticket, ticketErr := a.libraryPlaybackTicket(k)
	if ticketErr != nil {
		a.pendingPlayback = nil
		a.msg = ticketErr.Error()
		return false
	}
	intent := a.pendingPlayback
	if intent != nil && intent.key != k {
		intent = nil
	}
	a.cancelTelegramPlayback()
	a.pendingPlayback = intent
	path := k
	if j := a.tg.cacheRemove; j != nil && !strings.HasPrefix(k, "tg:") && sameCachePath(k, j.path) {
		a.pendingPlayback = nil
		a.msg = "Wait for the selected local cache removal to finish."
		return false
	}
	if strings.HasPrefix(k, "tg:") {
		var ready bool
		path, ready = a.telegramPlaybackPath(k)
		if !ready {
			accepted := a.tg.want == k
			if !accepted {
				a.pendingPlayback = nil
			}
			return accepted
		}
	}
	run := a.openGaplessPlayback(k, intent)
	var p *audio.Player
	var tap *spectrumTap
	var source os.FileInfo
	var e error
	if run != nil {
		p, tap = run.player, run.tap
		source = run.decoder.SegmentFileInfo(0)
		// All preopened segments were checked around their decoder opens.
		// Check the first again before taking ownership of the new player.
		if e = ticket.verify(); e != nil {
			p.Close()
		}
	} else {
		p, tap, e = openRootCheckedPlayer(ticket, path, a.equalizerControl(), a.spectrumControl(), &source)
	}
	if e != nil {
		a.pendingPlayback = nil
		a.msg = fmt.Sprintf("Could not play %s: %v", filepath.Base(k), e)
		return false
	}
	// Closing the old stream will clear pending remote requests. Preserve
	// the validated intent in a local value, then atomically commit it.
	a.close()
	a.pendingPlayback = nil
	if intent != nil && intent.key == k {
		if intent.replaceQueue {
			a.resetQueue(intent.keys, k)
		}
		duration := p.Duration()
		if run != nil {
			duration = run.decoder.SegmentDuration(0)
		}
		if intent.resume > 0 && intent.resume < duration {
			p.Seek(intent.resume)
		}
	}
	p.SetVolume(a.playVolume(k)).SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
	a.applyPlaybackControls(p)
	a.gapless = run
	a.currentSpectrum = tap
	a.adoptPlayer(k, path, p, source)
	p.Play()
	a.gaplessWatch()
	a.crossfadeWatch()
	a.save()
	return true
}

// Adoption is shared by normal start and actual crossfade promotion. The
// stream owns its file; do not seek, start or change volume here.
func (a *app) adoptPlayer(k, path string, p *audio.Player, source ...os.FileInfo) {
	a.player = p
	a.file = nil
	a.playerSource = nil
	if len(source) > 0 {
		a.playerSource = source[0]
	}
	a.Last = k
	a.eq = 0
	a.lineIndex = -1
	a.loadArt(path)
	a.msg = ""
	a.Recent = uniqueFront(k, a.Recent)
	a.Recent = a.Recent[:min(len(a.Recent), 80)]
	a.bindPlayerEnd(p)
	now := time.Now()
	a.recordStart(k, now)
	a.appendHistory(k, now)
}

func (a *app) bindPlayerEnd(p *audio.Player) {
	p.OnEnd(func() { mygo.RunOnMain(func() { a.handlePlayerEnd(p) }) })
}

func (a *app) handlePlayerEnd(p *audio.Player) {
	if a.player != p || p.Playing() {
		return
	}
	if a.abLoopState.activeFor(p) {
		a.abLoopState = abLoopState{}
		a.msg = "A–B loop stopped before completing the range."
		a.saveTransport()
		a.refresh()
		return
	}
	if r := a.gaplessActive(); r != nil {
		a.stopGaplessWatch()
		a.syncGapless()
		if r.decoder.Failed() {
			pos := a.trackPosition()
			a.close()
			a.Position = pos
			a.msg = "Lossless transition stopped: invalid audio data."
			a.save()
			a.refresh()
			return
		}
		r.finished = true
	}
	if a.crossfadeEnded(p) {
		a.refresh()
		return
	}
	if !a.consumeSleepEnd() {
		if k, ok := a.nextQueueKey(1, true); ok && !a.tg.playbackPending() {
			a.start(k)
		} else {
			a.save()
		}
	}
	a.refresh()
}
func (a *app) play(k string) { a.playCollection(a.visible(), k) }
func (a *app) step(delta int) {
	a.syncGapless()
	a.cancelTelegramPlayback()
	a.cancelCrossfade()
	pos := a.Position
	if a.player != nil {
		pos = a.trackPosition()
	}
	if delta < 0 && pos > 3*time.Second {
		a.seekTo(0)
		return
	}
	if len(a.Queue) == 0 && !a.queueEmpty {
		keys := a.visible()
		if delta > 0 {
			for _, k := range keys {
				if a.queueTrackAvailable(k) {
					a.playCollection(keys, k)
					return
				}
			}
			if len(keys) > 0 {
				a.msg = "No available tracks. Reconnect the music folder."
			}
		}
		return
	}
	if k, ok := a.nextQueueKey(delta, false); ok {
		a.start(k)
	}
}
func (a *app) changeShuffle() {
	a.cancelCrossfade()
	a.setShuffle(!a.Shuffle)
	a.save()
	a.crossfadeWatch()
}
func (a *app) changeRepeat() {
	a.cancelCrossfade()
	a.cycleRepeatMode()
	if a.player != nil {
		a.player.SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
	}
	a.save()
	a.crossfadeWatch()
}
func (a *app) toggle() {
	a.syncGapless()
	a.cancelCrossfade()
	if a.tg.playbackPending() {
		a.cancelTelegramPlayback()
		a.msg = ""
		if a.player == nil || !a.player.Playing() {
			return
		}
	}
	if a.player == nil {
		if a.libraryRootUnavailable(a.Last) {
			a.msg = "Reconnect the music folder before resuming this track."
			return
		}
		if _, ok := a.songs[a.Last]; ok {
			a.resumeSaved(a.Last, a.Position)
		} else {
			a.step(1)
		}
	} else if a.player.Playing() {
		a.player.Pause()
		a.stopGaplessWatch()
		a.stopCrossfadeWatch()
		a.saveTransport()
	} else {
		if r := a.gaplessActive(); r != nil && (r.finished || a.player.Position() >= a.player.Duration()) {
			a.start(a.Last)
			return
		}
		a.player.Play()
		a.gaplessWatch()
		a.crossfadeWatch()
	}
}
