package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"time"
)

// An ordered, local start history. Missing files are not replayable, but
// their historical title stays as it was when played.
type listenEvent struct {
	Key, Title, Artist string
	At                 time.Time
}

func (a *app) appendHistory(k string, now time.Time) {
	if t, ok := a.songs[k]; ok {
		a.History = append(a.History, listenEvent{Key: k, Title: t.Title, Artist: t.Artist, At: now})
		if len(a.History) > 2000 {
			a.History = slices.Clone(a.History[len(a.History)-2000:])
		}
	}
}
func (s screen) historyPage() {
	c := s.c
	q := strings.ToLower(strings.TrimSpace(s.query))
	var entries []listenEvent
	for i := len(s.History) - 1; i >= 0; i-- {
		e := s.History[i]
		if q == "" || strings.Contains(strings.ToLower(e.Title+" "+e.Artist), q) {
			entries = append(entries, e)
		}
	}
	slices.SortStableFunc(entries, func(a, b listenEvent) int { return b.At.Compare(a.At) })
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		s.head("Listening history")
		ui.Spacer(c)
		if len(s.History) > 0 {
			s.action("Clear history", func() { s.confirmHistory = true })
		}
	})
	if s.confirmHistory {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			s.text("Clear local listening history and play counts?").Grow(1)
			s.action("Cancel", func() { s.confirmHistory = false })
			s.option("Clear", true, func() {
				s.History = nil
				s.Recent = nil
				for k, v := range s.Stats {
					v.Plays = 0
					v.LastPlayed = time.Time{}
					s.Stats[k] = v
				}
				s.confirmHistory = false
				s.save()
			})
		})
	}
	if len(entries) == 0 {
		s.text("No listening history yet.").TextColor(s.mut)
		return
	}
	// Add date headers as virtualized rows. Time zone is the user's desktop.
	type historyRow struct {
		day   string
		event listenEvent
		index int
	}
	var rows []historyRow
	last := ""
	for i, e := range entries {
		day := e.At.Local().Format("Monday, January 2, 2006")
		if day != last {
			rows = append(rows, historyRow{day: day})
			last = day
		}
		rows = append(rows, historyRow{event: e, index: i})
	}
	s.list.Header = func(i int) bool { return i >= 0 && i < len(rows) && rows[i].day != "" }
	ui.List(c.Key("history"), &s.list, len(rows), func(i int) {
		r := rows[i]
		if r.day != "" {
			ui.Row(c).Background(s.paper).Height(34).AlignItems(ui.Center).Children(func() { s.text(r.day).Font("Onest Bold").FontSize(13).TextColor(s.mut) })
			return
		}
		e := r.event
		row := ui.Row(c.Key(fmt.Sprintf("history:%d", r.index))).Height(52).Radius(9).Gap(12).Padding(0, 10).AlignItems(ui.Center)
		if row.Hovered() {
			row.Background(s.soft)
		}
		row.Children(func() {
			_, available := s.songs[e.Key]
			title := ui.Column(c).Gap(3).Grow(1).Basis(0).Label("History " + e.Title)
			if available {
				title.Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.inspectTrack(e.Key) })
			}
			title.Children(func() { s.text(e.Title).Font("Onest Bold"); s.text(e.Artist).TextColor(s.mut).FontSize(12) })
			s.text(e.At.Local().Format("15:04")).TextColor(s.mut).FontSize(12)
			if available {
				s.button("Play", "", false, func() { s.playHistory(e.Key) })
			} else {
				s.text("Unavailable").TextColor(s.mut).FontSize(12)
			}
		})
	}).Grow(1).Basis(0)
}
func (a *app) playHistory(k string) {
	if _, ok := a.songs[k]; !ok {
		return
	}
	a.cancelCrossfade()
	a.resetQueue([]string{k}, k)
	a.start(k)
	a.show("Now playing")
}
