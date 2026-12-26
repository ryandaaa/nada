package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const rootIF = "org.mpris.MediaPlayer2"
const playerIF = rootIF + ".Player"
const obj dbus.ObjectPath = "/org/mpris/MediaPlayer2"

type remote struct{ a *app }

func (r remote) do(fn func()) *dbus.Error { mygo.RunOnMain(func() { fn(); r.a.refresh() }); return nil }
func (r remote) Next() *dbus.Error        { return r.do(func() { r.a.step(1) }) }
func (r remote) Previous() *dbus.Error    { return r.do(func() { r.a.step(-1) }) }
func (r remote) PlayPause() *dbus.Error   { return r.do(r.a.toggle) }
func (r remote) Play() *dbus.Error {
	return r.do(func() {
		if r.a.player == nil || !r.a.player.Playing() {
			r.a.toggle()
		}
	})
}
func (r remote) Pause() *dbus.Error {
	return r.do(func() {
		if r.a.player != nil && r.a.player.Playing() {
			r.a.toggle()
		}
	})
}
func (r remote) Stop() *dbus.Error {
	return r.do(func() { r.a.close(); r.a.Position = 0; r.a.saveTransport() })
}
func safeMicros(us int64) time.Duration {
	bound := int64(math.MaxInt64 / int64(time.Microsecond))
	return time.Duration(max(-bound, min(bound, us))) * time.Microsecond
}
func (r remote) SeekOffset(us int64) *dbus.Error {
	return r.do(func() {
		pos := r.a.Position
		if r.a.player != nil {
			pos = r.a.trackPosition()
		}
		pos = max(0, pos)
		delta := safeMicros(us)
		if delta > 0 && pos > time.Duration(math.MaxInt64)-delta {
			r.a.seekTo(time.Duration(math.MaxInt64))
		} else {
			r.a.seekTo(max(0, pos+delta))
		}
	})
}
func (r remote) SetPosition(id dbus.ObjectPath, us int64) *dbus.Error {
	return r.do(func() {
		r.a.syncGapless()
		if id == mprisTrackID(r.a.Last) && us >= 0 {
			r.a.seekTo(safeMicros(us))
		}
	})
}
func mprisTrackID(k string) dbus.ObjectPath {
	if k == "" {
		return dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")
	}
	sum := sha256.Sum256([]byte(k))
	return dbus.ObjectPath(fmt.Sprintf("/org/mpris/MediaPlayer2/track/t%x", sum[:16]))
}
func loopStatus(mode string) string {
	switch mode {
	case repeatOne:
		return "Track"
	case repeatAll:
		return "Playlist"
	default:
		return "None"
	}
}
func modeFromLoop(v string) (string, bool) {
	switch v {
	case "None":
		return repeatOff, true
	case "Track":
		return repeatOne, true
	case "Playlist":
		return repeatAll, true
	}
	return "", false
}

type mediaCapabilities struct{ play, pause, seek, next, previous bool }

func (a *app) mediaCaps() mediaCapabilities {
	t, known := a.songs[a.Last]
	available := known && !a.libraryRootUnavailable(a.Last)
	caps := mediaCapabilities{play: a.player != nil || available, pause: a.player != nil, seek: available && t.Length > 0}
	if a.player == nil && !known && !a.libraryRootUnavailable(a.Last) {
		caps.play = slices.ContainsFunc(a.Queue, a.queueTrackAvailable) || slices.ContainsFunc(a.paths, a.queueTrackAvailable)
	}
	if a.player != nil {
		caps.seek = a.trackDuration() > 0
	}
	order := a.queueOrder()
	i := slices.Index(order, a.Last)
	if !a.queueEmpty {
		for _, key := range order[i+1:] {
			if a.queueTrackAvailable(key) {
				caps.next = true
				break
			}
		}
		if !caps.next && a.repeatMode() == repeatAll {
			caps.next = slices.ContainsFunc(order, a.queueTrackAvailable)
		}
		if len(order) == 0 && slices.ContainsFunc(a.paths, a.queueTrackAvailable) {
			caps.next = true
		}
	}
	pos := a.Position
	if a.player != nil {
		pos = a.trackPosition()
	}
	caps.previous = (available || a.player != nil) && pos > 3*time.Second
	if !caps.previous && i > 0 {
		caps.previous = slices.ContainsFunc(order[:i], a.queueTrackAvailable)
	}
	if !caps.previous && !a.queueEmpty && a.repeatMode() == repeatAll {
		caps.previous = slices.ContainsFunc(order, a.queueTrackAvailable)
	}
	return caps
}

type rootRemote struct{ a *app }

func (r rootRemote) Raise() *dbus.Error {
	return remote{r.a}.do(func() {
		if r.a.win != nil {
			r.a.win.Show()
			r.a.win.Focus()
		}
	})
}

// DBus property callbacks run with the property mutex held. Enqueue native
// UI work without waiting for the main thread or touching mutable app state.
func mediaChange(queue chan func(), fn func()) *dbus.Error {
	select {
	case queue <- fn:
		return nil
	default:
		return dbus.MakeFailedError(fmt.Errorf("Nada is handling media controls; retry"))
	}
}
func (a *app) connectMedia() {
	conn, e := dbus.ConnectSessionBus()
	if e != nil {
		return
	}
	reply, e := conn.RequestName(rootIF+".Nada", dbus.NameFlagDoNotQueue)
	if e != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		conn.Close()
		return
	}
	root := rootRemote{a}
	play := remote{a}
	conn.Export(root, obj, rootIF)
	conn.ExportWithMap(play, map[string]string{"SeekOffset": "Seek"}, obj, playerIF)
	methods := introspect.Methods(play)
	for i := range methods {
		if methods[i].Name == "SeekOffset" {
			methods[i].Name = "Seek"
		}
	}
	changes := make(chan func(), 32)
	props, e := prop.Export(conn, obj, prop.Map{
		rootIF: {"Identity": {Value: "Nada"}, "CanQuit": {Value: false}, "CanRaise": {Value: true}, "HasTrackList": {Value: false}, "SupportedUriSchemes": {Value: []string{}}, "SupportedMimeTypes": {Value: []string{"audio/mpeg", "audio/flac", "audio/ogg", "audio/wav"}}},
		playerIF: {
			"CanPlay": {Value: false, Emit: prop.EmitTrue}, "CanPause": {Value: false, Emit: prop.EmitTrue}, "CanControl": {Value: true}, "CanSeek": {Value: false, Emit: prop.EmitTrue}, "CanGoNext": {Value: false, Emit: prop.EmitTrue}, "CanGoPrevious": {Value: false, Emit: prop.EmitTrue},
			"Rate": {Value: a.playbackSettings.rate(), Writable: true, Emit: prop.EmitTrue, Callback: func(ch *prop.Change) *dbus.Error {
				v, ok := ch.Value.(float64)
				if !ok || !validPlaybackRate(v) {
					return prop.ErrInvalidArg
				}
				return mediaChange(changes, func() { a.setPlaybackRate(v) })
			}},
			"LoopStatus": {Value: loopStatus(a.repeatMode()), Writable: true, Emit: prop.EmitTrue, Callback: func(ch *prop.Change) *dbus.Error {
				v, ok := ch.Value.(string)
				mode, valid := modeFromLoop(v)
				if !ok || !valid {
					return prop.ErrInvalidArg
				}
				return mediaChange(changes, func() {
					a.cancelCrossfade()
					a.setRepeatMode(mode)
					if a.player != nil {
						a.player.SetLoop(a.repeatMode() == repeatOne && !a.sleepAtEnd)
					}
					a.save()
					a.crossfadeWatch()
					a.refresh()
				})
			}},
			"Shuffle": {Value: a.Shuffle, Writable: true, Emit: prop.EmitTrue, Callback: func(ch *prop.Change) *dbus.Error {
				v, ok := ch.Value.(bool)
				if !ok {
					return prop.ErrInvalidArg
				}
				return mediaChange(changes, func() { a.cancelCrossfade(); a.setShuffle(v); a.save(); a.crossfadeWatch(); a.refresh() })
			}},
			"Volume": {Value: a.Volume, Writable: true, Emit: prop.EmitTrue, Callback: func(ch *prop.Change) *dbus.Error {
				v, ok := ch.Value.(float64)
				if !ok || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
					return prop.ErrInvalidArg
				}
				return mediaChange(changes, func() { a.changeVolume(v); a.refresh() })
			}},
			"MinimumRate": {Value: playbackMinRate}, "MaximumRate": {Value: playbackMaxRate}, "Position": {Value: int64(0)}, "Metadata": {Value: map[string]dbus.Variant{}, Emit: prop.EmitTrue}, "PlaybackStatus": {Value: "Stopped", Emit: prop.EmitTrue},
		},
	})
	if e != nil {
		conn.Close()
		return
	}
	go func() {
		for fn := range changes {
			mygo.RunOnMain(fn)
		}
	}()
	conn.Export(introspect.NewIntrospectable(&introspect.Node{Interfaces: []introspect.Interface{{Name: rootIF, Methods: introspect.Methods(root), Properties: props.Introspection(rootIF)}, {Name: playerIF, Methods: methods, Properties: props.Introspection(playerIF)}, prop.IntrospectData}}), obj, "org.freedesktop.DBus.Introspectable")
	a.mediaSeeked = func(pos time.Duration) { _ = conn.Emit(obj, playerIF+".Seeked", pos.Microseconds()) }
	var last, status, lastLoop string
	var lastTrack track
	lastRate := a.playbackSettings.rate()
	lastVolume := a.Volume
	lastShuffle := a.Shuffle
	lastCaps := mediaCapabilities{}
	a.publish = func() {
		st := "Stopped"
		var us int64
		if p := a.player; p != nil {
			us = a.trackPosition().Microseconds()
			st = "Paused"
			if p.Playing() {
				st = "Playing"
			}
		}
		if st != status {
			props.SetMust(playerIF, "PlaybackStatus", st)
			status = st
		}
		if rate := a.playbackSettings.rate(); rate != lastRate {
			props.SetMust(playerIF, "Rate", rate)
			lastRate = rate
		}
		if v := loopStatus(a.repeatMode()); v != lastLoop {
			props.SetMust(playerIF, "LoopStatus", v)
			lastLoop = v
		}
		if a.Volume != lastVolume {
			props.SetMust(playerIF, "Volume", a.Volume)
			lastVolume = a.Volume
		}
		if a.Shuffle != lastShuffle {
			props.SetMust(playerIF, "Shuffle", a.Shuffle)
			lastShuffle = a.Shuffle
		}
		if t, ok := a.songs[a.Last]; ok {
			if a.player != nil {
				t.Length = a.trackDuration()
			}
			if last != a.Last || lastTrack != t {
				last = a.Last
				lastTrack = t
				metadata := map[string]dbus.Variant{
					"mpris:trackid": dbus.MakeVariant(mprisTrackID(last)), "xesam:title": dbus.MakeVariant(t.Title), "xesam:artist": dbus.MakeVariant([]string{t.Artist}), "xesam:album": dbus.MakeVariant(t.Album), "mpris:length": dbus.MakeVariant(t.Length.Microseconds()),
				}
				if t.AlbumArtist != "" {
					metadata["xesam:albumArtist"] = dbus.MakeVariant([]string{t.AlbumArtist})
				}
				props.SetMust(playerIF, "Metadata", metadata)
			}
		} else if last != "" {
			last = ""
			lastTrack = track{}
			props.SetMust(playerIF, "Metadata", map[string]dbus.Variant{})
		}
		caps := a.mediaCaps()
		if caps != lastCaps {
			props.SetMust(playerIF, "CanPlay", caps.play)
			props.SetMust(playerIF, "CanPause", caps.pause)
			props.SetMust(playerIF, "CanSeek", caps.seek)
			props.SetMust(playerIF, "CanGoNext", caps.next)
			props.SetMust(playerIF, "CanGoPrevious", caps.previous)
			lastCaps = caps
		}
		props.SetMust(playerIF, "Position", us)
	}
}
