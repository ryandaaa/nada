package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type lrclibScope struct {
	key, title, artist string
	account            int64
}
type lrclibResult struct {
	rows []lrclibSummary
	data []byte
	ext  string
	err  error
}
type lrclibJob struct {
	scope       lrclibScope
	generation  uint64
	saveID      int64
	priorImport string
	cancel      context.CancelFunc
	done        chan lrclibResult
}
type lrclibState struct {
	lrclibClient                   lrclibClient
	lrclibOpen                     bool
	lrclibScope                    lrclibScope
	lrclibGeneration               uint64
	lrclibTitle, lrclibArtist      string
	lrclibRows                     []lrclibSummary
	lrclibList                     ui.ListState
	lrclibMessage                  string
	lrclibJob                      *lrclibJob
	lrclibRetryUntil, lrclibNextAt time.Time
}

func (a *app) currentLRCLIBScope() (lrclibScope, bool) {
	t, ok := a.songs[a.Last]
	if !ok || a.Last == "" {
		return lrclibScope{}, false
	}
	scope := lrclibScope{key: a.Last, title: t.Title, artist: t.Artist}
	if strings.HasPrefix(a.Last, "tg:") {
		scope.account = a.tg.accountID
		if scope.account <= 0 {
			return lrclibScope{}, false
		}
	}
	return scope, true
}
func (a *app) lrclibScopeValid() bool {
	scope, ok := a.currentLRCLIBScope()
	return a.lrclibOpen && ok && a.panel == "Lyrics" && !a.immersive && !a.mini && scope == a.lrclibScope
}
func (a *app) cancelLRCLIB() {
	if !a.lrclibOpen && a.lrclibJob == nil {
		return
	}
	a.lrclibGeneration++
	a.lrclibOpen = false
	a.lrclibRows = nil
	a.lrclibMessage = ""
	a.lrclibList = ui.ListState{}
	a.lrclibScope = lrclibScope{}
	a.lrclibTitle, a.lrclibArtist = "", ""
	// Keep the slot occupied until the canceled worker actually exits.
	if a.lrclibJob != nil {
		a.lrclibJob.cancel()
	}
}
func (a *app) openLRCLIB() {
	scope, ok := a.currentLRCLIBScope()
	if !ok || a.panel != "Lyrics" || a.immersive || a.mini {
		return
	}
	a.cancelLRCLIB()
	a.lrclibOpen = true
	a.lrclibScope = scope
	// Editable fields; sending metadata requires a second explicit click.
	a.lrclibTitle, a.lrclibArtist = scope.title, scope.artist
}
func (a *app) startLRCLIB(id int64) {
	if !a.lrclibScopeValid() || a.lrclibJob != nil {
		return
	}
	if time.Now().Before(a.lrclibRetryUntil) {
		return
	}
	title, artist := strings.TrimSpace(a.lrclibTitle), strings.TrimSpace(a.lrclibArtist)
	if id == 0 {
		if title == "" || !lrclibTextValid(title, 256) || !lrclibTextValid(artist, 256) {
			a.lrclibMessage = "Enter a title and optional artist (up to 256 bytes each)."
			return
		}
		a.lrclibRows = nil
		a.lrclibList = ui.ListState{}
	} else {
		found := false
		for _, row := range a.lrclibRows {
			if row.ID == id && !row.Instrumental && (row.Plain || row.Synced) {
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &lrclibJob{scope: a.lrclibScope, generation: a.lrclibGeneration, saveID: id, priorImport: a.LyricImports[a.Last], cancel: cancel, done: make(chan lrclibResult, 1)}
	a.lrclibJob = job
	a.lrclibMessage = ""
	client := a.lrclibClient
	delay := max(0, time.Until(a.lrclibNextAt))
	go func() {
		var result lrclibResult
		defer func() { job.done <- result }()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				result.err = ctx.Err()
				return
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			result.err = ctx.Err()
			return
		}
		if id == 0 {
			result.rows, result.err = client.search(ctx, title, artist)
		} else {
			result.data, result.ext, result.err = client.download(ctx, id)
		}
	}()
}

func (a *app) pollLRCLIB(c *ui.Context) {
	if a.lrclibOpen && !a.lrclibScopeValid() {
		a.cancelLRCLIB()
	}
	if job := a.lrclibJob; job != nil {
		select {
		case result := <-job.done:
			job.cancel()
			a.lrclibJob = nil
			a.lrclibNextAt = time.Now().Add(500 * time.Millisecond)
			var failure *lrclibFailure
			if errors.As(result.err, &failure) && failure.retryAt.After(a.lrclibRetryUntil) {
				a.lrclibRetryUntil = failure.retryAt
			}
			if !a.lrclibScopeValid() || job.scope != a.lrclibScope || job.generation != a.lrclibGeneration {
				return
			}
			if result.err != nil {
				a.lrclibMessage = result.err.Error()
				return
			}
			if job.saveID == 0 {
				a.lrclibRows = result.rows
				if len(result.rows) == 0 {
					a.lrclibMessage = "No matching recordings. Try another title or artist."
				}
				return
			}
			if a.LyricImports[a.Last] != job.priorImport {
				a.lrclibMessage = "Local lyrics changed. Select a result again before replacing them."
				return
			}
			if err := a.importLyricData(a.Last, result.data, result.ext); err != nil {
				a.lrclibMessage = err.Error()
				return
			}
			a.cancelLRCLIB()
			a.lyricMessage = "Lyrics saved locally from LRCLIB."
		default:
			if c != nil {
				c.After(100 * time.Millisecond)
			}
		}
	}
}

func (s screen) lrclibView() {
	c := s.c
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("LRCLIB").Font("Onest Bold").Grow(1)
		s.action("Back", s.cancelLRCLIB)
	})
	ui.Text(c, "Search sends these fields to LRCLIB. Only selected lyrics are saved locally.").Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(3)
	if s.lrclibJob != nil {
		msg := "Searching LRCLIB…"
		if s.lrclibJob.saveID != 0 {
			msg = "Downloading selected lyrics…"
		}
		if s.lrclibJob.generation != s.lrclibGeneration {
			msg = "Finishing previous request…"
		}
		s.text(msg).TextColor(s.mut)
		s.action("Cancel request", s.cancelLRCLIB)
		return
	}
	field := func(key, label string, value *string) {
		ui.TextInput(c.Key(key), value).Label(label).Placeholder(label).Font("Onest").Background(s.soft).TextColor(s.ink).BorderWidth(0).Radius(11).Padding(9, 12).Height(40)
	}
	field("lrclib-title", "Song title", &s.lrclibTitle)
	field("lrclib-artist", "Artist", &s.lrclibArtist)
	if until := time.Until(s.lrclibRetryUntil); until > 0 {
		wait := fmt.Sprintf("Try again in %s.", until.Round(time.Second))
		if until > time.Hour {
			wait = "LRCLIB requested a longer wait. Try again later."
		}
		s.text(wait).FontSize(12).TextColor(s.mut)
		c.After(min(time.Second, until))
	} else {
		s.action("Search LRCLIB", func() { s.startLRCLIB(0) })
	}
	if s.lrclibMessage != "" {
		ui.Text(c, s.lrclibMessage).Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(4)
	}
	if len(s.lrclibRows) == 0 {
		return
	}
	if len(s.lyrics) > 0 {
		ui.Text(c, "Saving replaces active lyrics. Original sidecar files remain unchanged.").Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(3)
	}
	ui.List(c.Key("lrclib-results"), &s.lrclibList, len(s.lrclibRows), func(i int) {
		r := s.lrclibRows[i]
		ui.Column(c.Key(fmt.Sprintf("lrclib-result:%d", r.ID))).Padding(10, 0).Gap(5).Children(func() {
			ui.Text(c, r.Title).Font("Onest Bold").TextColor(s.ink).FontSize(14).MaxLines(2)
			info := r.Artist
			if r.Album != "" {
				if info != "" {
					info += " / "
				}
				info += r.Album
			}
			if info != "" {
				ui.Text(c, info).Font("Onest").FontSize(12).TextColor(s.mut).MaxLines(2)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				kind := "Unavailable"
				if r.Instrumental {
					kind = "Instrumental"
				} else if r.Synced {
					kind = "Synced"
				} else if r.Plain {
					kind = "Plain text"
				}
				if r.Duration > 0 {
					kind = clock(time.Duration(r.Duration*float64(time.Second))) + "  " + kind
				}
				s.text(kind).FontSize(12).TextColor(s.mut).Grow(1)
				if !r.Instrumental && (r.Plain || r.Synced) && !time.Now().Before(s.lrclibRetryUntil) {
					label := "Save"
					if len(s.lyrics) > 0 {
						label = "Replace"
					}
					ui.Row(c).Height(34).Padding(0, 10).Center().Background(s.soft).Radius(12).Label(fmt.Sprintf("%s LRCLIB lyrics %d", label, r.ID)).Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.startLRCLIB(r.ID) }).Children(func() { s.text(label).FontSize(12) })
				}
			})
		})
	}).Grow(1).Basis(0).Scrollbars(false)
}
