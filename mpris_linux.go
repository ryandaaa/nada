package main

import (
	"github.com/egoist/mygo"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
	"time"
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
func (r remote) Stop() *dbus.Error { return r.do(func() { r.a.close(); r.a.Position = 0; r.a.save() }) }
func (r remote) SeekOffset(us int64) *dbus.Error {
	return r.do(func() {
		r.a.seekBy(time.Duration(us) * time.Microsecond)
	})
}

type rootRemote struct{ a *app }

func (r rootRemote) Raise() *dbus.Error { r.a.win.Show(); r.a.win.Focus(); return nil }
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
	rateChanges := make(chan float64, 1)
	props, e := prop.Export(conn, obj, prop.Map{
		rootIF: {"Identity": {Value: "Nada"}, "CanQuit": {Value: false}, "CanRaise": {Value: true}, "HasTrackList": {Value: false}, "SupportedUriSchemes": {Value: []string{"file"}}, "SupportedMimeTypes": {Value: []string{"audio/mpeg", "audio/flac", "audio/ogg", "audio/wav"}}},
		playerIF: {"CanPlay": {Value: true}, "CanPause": {Value: true}, "CanControl": {Value: true}, "CanSeek": {Value: true}, "CanGoNext": {Value: true}, "CanGoPrevious": {Value: true}, "Rate": {Value: a.playbackSettings.rate(), Writable: true, Emit: prop.EmitTrue, Callback: func(ch *prop.Change) *dbus.Error {
			v, ok := ch.Value.(float64)
			if !ok || !validPlaybackRate(v) {
				return prop.ErrInvalidArg
			}
			// The DBus property lock is held here. Never wait for the UI thread.
			select {
			case rateChanges <- v:
			default:
				select {
				case <-rateChanges:
				default:
				}
				select {
				case rateChanges <- v:
				default:
				}
			}
			return nil
		}}, "MinimumRate": {Value: playbackMinRate}, "MaximumRate": {Value: playbackMaxRate}, "Position": {Value: int64(0)}, "Metadata": {Value: map[string]dbus.Variant{}, Emit: prop.EmitTrue}, "PlaybackStatus": {Value: "Stopped", Emit: prop.EmitTrue}},
	})
	if e != nil {
		conn.Close()
		return
	}
	go func() {
		for v := range rateChanges {
			mygo.RunOnMain(func() { a.setPlaybackRate(v) })
		}
	}()
	conn.Export(introspect.NewIntrospectable(&introspect.Node{Interfaces: []introspect.Interface{
		{Name: rootIF, Methods: introspect.Methods(root), Properties: props.Introspection(rootIF)},
		{Name: playerIF, Methods: methods, Properties: props.Introspection(playerIF)}, prop.IntrospectData,
	}}), obj, "org.freedesktop.DBus.Introspectable")
	last, status := "", ""
	var lastTrack track
	lastRate := a.playbackSettings.rate()
	a.publish = func() {
		st := "Stopped"
		var us int64
		if p := a.player; p != nil {
			us = p.Position().Microseconds()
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
		if t, ok := a.songs[a.Last]; ok && (last != a.Last || lastTrack != t) {
			last = a.Last
			lastTrack = t
			props.SetMust(playerIF, "Metadata", map[string]dbus.Variant{
				"mpris:trackid": dbus.MakeVariant(dbus.ObjectPath("/org/mpris/MediaPlayer2/track/current")),
				"xesam:title":   dbus.MakeVariant(t.Title), "xesam:artist": dbus.MakeVariant([]string{t.Artist}), "xesam:album": dbus.MakeVariant(t.Album), "mpris:length": dbus.MakeVariant(t.Length.Microseconds()),
			})
		}
		props.SetMust(playerIF, "Position", us)
	}
}
