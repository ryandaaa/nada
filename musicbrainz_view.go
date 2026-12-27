package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type mbScope struct {
	key     string
	account int64
}
type mbResult struct {
	rows      []mbCandidate
	candidate mbCandidate
	art       []byte
	err       error
}
type mbJob struct {
	scope      mbScope
	generation uint64
	kind       string
	cancel     context.CancelFunc
	done       chan mbResult
}
type musicBrainzState struct {
	mbClient                                           mbClient
	mbOpen                                             bool
	mbScope                                            mbScope
	mbGeneration                                       uint64
	mbTitle, mbArtistInput, mbMessage, mbChosenRelease string
	mbChosenAlbum                                      string
	mbRows                                             []mbCandidate
	mbList                                             ui.ListState
	mbJob                                              *mbJob
	mbNextAt, mbRetryUntil                             time.Time
}

func (a *app) currentMBScope() (mbScope, bool) {
	if len(a.metadataDraft.keys) != 1 || a.panel != "Edit metadata" {
		return mbScope{}, false
	}
	k := a.metadataDraft.keys[0]
	if _, ok := a.songs[k]; !ok {
		return mbScope{}, false
	}
	scope := mbScope{key: k}
	if strings.HasPrefix(k, "tg:") {
		scope.account = a.tg.accountID
		if scope.account <= 0 {
			return mbScope{}, false
		}
	}
	return scope, true
}
func (a *app) mbScopeValid() bool {
	s, ok := a.currentMBScope()
	return ok && a.mbOpen && s == a.mbScope && !a.mini && !a.immersive
}
func (a *app) cancelMusicBrainz() {
	if !a.mbOpen && a.mbJob == nil {
		return
	}
	a.mbGeneration++
	a.mbOpen = false
	a.mbScope = mbScope{}
	a.mbRows = nil
	a.mbList = ui.ListState{}
	a.mbMessage = ""
	if a.mbJob != nil {
		a.mbJob.cancel()
	}
}
func (a *app) openMusicBrainz() {
	scope, ok := a.currentMBScope()
	if !ok {
		return
	}
	a.cancelMusicBrainz()
	a.mbOpen = true
	a.mbScope = scope
	a.mbTitle, a.mbArtistInput = a.metadataDraft.title, a.metadataDraft.artist
}
func (a *app) startMB(kind string, row mbCandidate) {
	if !a.mbScopeValid() || a.mbJob != nil || time.Now().Before(a.mbRetryUntil) {
		return
	}
	title, artist := a.mbTitle, a.mbArtistInput
	if kind == "search" {
		if mbClean(title, 256) == "" || (strings.TrimSpace(artist) != "" && mbClean(artist, 256) == "") {
			a.mbMessage = "Enter a title and optional artist (up to 256 bytes each)."
			return
		}
		a.mbRows = nil
		a.mbList = ui.ListState{}
	} else if kind == "release" {
		found := false
		for _, r := range a.mbRows {
			if r == row {
				found = true
				break
			}
		}
		if !found {
			return
		}
		if row.ReleaseID == "" {
			a.applyMBCandidate(row)
			return
		}
	} else if kind == "cover" {
		if !mbIDPattern.MatchString(a.mbChosenRelease) || row.ReleaseID != a.mbChosenRelease {
			return
		}
	} else {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &mbJob{scope: a.mbScope, generation: a.mbGeneration, kind: kind, cancel: cancel, done: make(chan mbResult, 1)}
	a.mbJob = job
	a.mbMessage = ""
	client := a.mbClient
	delay := max(0, time.Until(a.mbNextAt))
	go func() {
		var res mbResult
		defer func() { job.done <- res }()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				res.err = ctx.Err()
				return
			}
		}
		if ctx.Err() != nil {
			res.err = ctx.Err()
			return
		}
		switch kind {
		case "search":
			res.rows, res.err = client.search(ctx, title, artist)
		case "release":
			res.candidate, res.err = client.lookupRelease(ctx, row)
		case "cover":
			res.art, res.err = client.cover(ctx, row.ReleaseID)
		}
	}()
}
func (a *app) applyMBCandidate(r mbCandidate) {
	if !a.mbScopeValid() {
		return
	}
	d := &a.metadataDraft
	// Only available, validated fields prefill the draft. Existing fields
	// aren't cleared by missing data, and nothing is persisted until Save.
	if r.Title != "" {
		d.title = r.Title
	}
	if r.Artist != "" {
		d.artist = r.Artist
	}
	if r.Album != "" {
		d.album = r.Album
	}
	if r.AlbumArtist != "" {
		d.albumArtist = r.AlbumArtist
	}
	if r.Genre != "" {
		d.genre = r.Genre
	}
	if r.Year > 0 {
		d.year = strconv.Itoa(r.Year)
	}
	if r.Disc > 0 {
		d.disc = strconv.Itoa(r.Disc)
	}
	if r.Number > 0 {
		d.number = strconv.Itoa(r.Number)
	}
	a.mbChosenRelease = r.ReleaseID
	a.mbChosenAlbum = d.album
	d.message = ""
	a.cancelMusicBrainz()
}
func (a *app) mbCoverAvailable() bool {
	return mbIDPattern.MatchString(a.mbChosenRelease) && a.mbChosenAlbum == a.metadataDraft.album
}
func (a *app) openMBCover() {
	scope, ok := a.currentMBScope()
	if !ok || !a.mbCoverAvailable() || a.mbJob != nil {
		return
	}
	if time.Now().Before(a.mbRetryUntil) {
		a.metadataDraft.message = "Service is busy. Wait before fetching artwork."
		return
	}
	// Only an explicit action fetches art, and the normal editor is hidden
	// until the user returns, so an in-flight image cannot overwrite a
	// later manual selection.
	a.cancelMusicBrainz()
	a.mbOpen = true
	a.mbScope = scope
	a.startMB("cover", mbCandidate{ReleaseID: a.mbChosenRelease})
}
func (a *app) pollMusicBrainz(c *ui.Context) {
	if a.mbOpen && !a.mbScopeValid() {
		a.cancelMusicBrainz()
	}
	if job := a.mbJob; job != nil {
		select {
		case r := <-job.done:
			job.cancel()
			a.mbJob = nil
			a.mbNextAt = time.Now().Add(1100 * time.Millisecond)
			var failure *mbFailure
			if errors.As(r.err, &failure) && failure.retryAt.After(a.mbRetryUntil) {
				a.mbRetryUntil = failure.retryAt
			}
			if !a.mbScopeValid() || job.scope != a.mbScope || job.generation != a.mbGeneration {
				return
			}
			if r.err != nil {
				if job.kind == "cover" {
					a.metadataDraft.message = r.err.Error()
					a.cancelMusicBrainz()
					return
				}
				a.mbMessage = r.err.Error()
				return
			}
			switch job.kind {
			case "search":
				a.mbRows = r.rows
				if len(r.rows) == 0 {
					a.mbMessage = "No matches found. Try editing the title or artist."
				}
			case "release":
				a.applyMBCandidate(r.candidate)
			case "cover":
				img, _, e := validateMetadataArtwork(r.art)
				if e != nil {
					a.metadataDraft.message = e.Error()
					a.cancelMusicBrainz()
					return
				}
				a.metadataDraft.art = r.art
				a.metadataDraft.preview = img
				a.metadataDraft.removeArt = false
				a.metadataDraft.message = ""
				a.cancelMusicBrainz()
			}
		default:
			if c != nil {
				c.After(100 * time.Millisecond)
			}
		}
	}
}

func (s screen) musicBrainzView() {
	c := s.c
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("MusicBrainz").Font("Onest Bold").Grow(1)
		s.action("Back", s.cancelMusicBrainz)
	})
	if s.mbJob != nil {
		msg := "Searching recordings…"
		if s.mbJob.kind == "release" {
			msg = "Reading album details…"
		}
		if s.mbJob.kind == "cover" {
			msg = "Fetching cover artwork…"
		}
		s.text(msg).TextColor(s.mut)
		s.action("Cancel request", s.cancelMusicBrainz)
		return
	}
	ui.Text(c, "Search sends the entered title and artist to MusicBrainz. Choose a result to fill the editor, then review and save.").Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(4)
	field := func(key, label string, value *string) {
		ui.TextInput(c.Key(key), value).Label(label).Placeholder(label).Font("Onest").Background(s.soft).TextColor(s.ink).BorderWidth(0).Radius(11).Padding(9, 12).Height(40)
	}
	field("mb-title", "Song title", &s.mbTitle)
	field("mb-artist", "Artist", &s.mbArtistInput)
	if until := time.Until(s.mbRetryUntil); until > 0 {
		label := "Try again later."
		if until < time.Hour {
			label = fmt.Sprintf("Try again in %s.", until.Round(time.Second))
		}
		s.text(label).FontSize(12).TextColor(s.mut)
		c.After(min(time.Second, until))
	} else {
		s.action("Search MusicBrainz", func() { s.startMB("search", mbCandidate{}) })
	}
	if s.mbMessage != "" {
		ui.Text(c, s.mbMessage).Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(4)
	}
	if len(s.mbRows) == 0 {
		return
	}
	length := s.songs[s.mbScope.key].Length
	ui.List(c.Key("mb-results"), &s.mbList, len(s.mbRows), func(i int) {
		r := s.mbRows[i]
		ui.Column(c.Key(fmt.Sprintf("mb-result:%d", i))).Padding(10, 0).Gap(4).Children(func() {
			ui.Text(c, r.Title).Font("Onest Bold").FontSize(14).TextColor(s.ink).MaxLines(2)
			if r.Artist != "" {
				s.text(r.Artist).FontSize(12).TextColor(s.mut)
			}
			if r.Album != "" {
				album := r.Album
				if r.Year > 0 {
					album += " (" + strconv.Itoa(r.Year) + ")"
				}
				ui.Text(c, album).Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(2)
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if r.Duration > 0 {
					s.text(clock(r.Duration)).FontSize(12).TextColor(s.mut)
					if length > 0 && absDuration(length-r.Duration) > 5*time.Second {
						s.text("Different length").FontSize(11).TextColor(s.mut)
					}
				}
				ui.Spacer(c)
				ui.Row(c.Key(fmt.Sprintf("mb-use:%d", i))).Height(30).Padding(0, 10).Radius(12).Background(s.soft).Center().Label(fmt.Sprintf("Use MusicBrainz result %d", i+1)).Tooltip("Fill editor").Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.startMB("release", r) }).Children(func() { s.text("Use").FontSize(12) })
			})
		})
	}).Grow(1).Basis(0).Scrollbars(false)
}
func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
