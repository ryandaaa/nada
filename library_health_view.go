package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const libraryHealthPage = "Library health"

type healthScanResult struct {
	report libraryHealthReport
	err    error
}
type healthScanJob struct {
	cancel   context.CancelFunc
	result   chan healthScanResult
	epoch    uint64
	canceled bool
}
type healthDisplayRow struct {
	header, key string
}
type libraryHealthState struct {
	healthEpoch              uint64
	healthJob                *healthScanJob
	healthReport             *libraryHealthReport
	healthMessage, healthTab string
	healthRows               []healthDisplayRow
	healthList               ui.ListState
}

// A single on-demand scan of an immutable local-only snapshot. A bounded
// completion channel avoids holding the native event loop or an app pointer
// in the worker. Leaving the page cancels I/O; no parallel scan is launched
// until the previous one exits.
func (a *app) startHealthScan() {
	if a.healthJob != nil || a.scanning {
		return
	}
	tracks := make(map[string]track)
	roots := a.activeLibraryRoots()
	blocked := map[string]bool{}
	for _, s := range a.libraryRootStatuses {
		if !s.Available {
			blocked[s.Root] = true
		}
	}
	for _, k := range a.paths {
		if !filepath.IsAbs(k) || uncPath(k) || !musicFile(k) {
			continue
		}
		if extraFolderRoot(roots, k) == "" {
			if _, ok := a.explicitTracks[k]; !ok {
				continue
			}
		}
		if v, ok := a.songs[k]; ok {
			tracks[k] = v
		}
	}
	if len(tracks) == 0 {
		a.healthMessage = "No indexed local audio to review."
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &healthScanJob{cancel: cancel, result: make(chan healthScanResult, 1), epoch: a.healthEpoch}
	a.healthJob = job
	a.healthReport = nil
	a.healthRows = nil
	a.healthMessage = ""
	go func() {
		r, err := scanLibraryHealthRootSnapshot(ctx, roots, blocked, tracks, healthScanLimits{})
		job.result <- healthScanResult{r, err}
	}()
}

func (a *app) cancelHealthScan() {
	if job := a.healthJob; job != nil && !job.canceled {
		job.canceled = true
		job.cancel()
	}
}
func (a *app) invalidateHealth() {
	a.healthEpoch++
	if a.healthReport != nil || a.healthJob != nil {
		a.healthMessage = "Library changed. Scan again."
	}
	a.cancelHealthScan()
	a.healthReport = nil
	a.healthRows = nil
}

func (a *app) pollHealthScan() {
	job := a.healthJob
	if job == nil {
		return
	}
	select {
	case res := <-job.result:
		job.cancel()
		a.healthJob = nil
		if job.epoch != a.healthEpoch {
			return
		}
		if job.canceled || errors.Is(res.err, context.Canceled) {
			a.healthMessage = "Scan canceled."
			return
		}
		if res.err != nil {
			a.healthMessage = "Could not scan the library. Check that the music folder is available."
			return
		}
		a.healthReport = &res.report
		a.healthTab = "Exact"
		if len(res.report.Exact) == 0 && len(res.report.Possible) > 0 {
			a.healthTab = "Possible"
		}
		a.buildHealthRows()
	default:
	}
}

func healthSize(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1f kB", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (a *app) buildHealthRows() {
	a.healthRows = nil
	a.healthList = ui.ListState{}
	if a.healthReport == nil {
		return
	}
	groups := a.healthReport.Exact
	if a.healthTab == "Possible" {
		groups = a.healthReport.Possible
	}
	for _, g := range groups {
		header := fmt.Sprintf("%d paths, %s each", len(g.Paths), healthSize(g.Size))
		if a.healthTab == "Possible" {
			header = fmt.Sprintf("%d matching artist/title entries", len(g.Paths))
		} else if g.DistinctFiles == 1 {
			header = fmt.Sprintf("%d paths, one hard-linked file (%s)", len(g.Paths), healthSize(g.Size))
		} else if g.DistinctFiles == len(g.Paths) {
			header = fmt.Sprintf("%d separate files, %s each", len(g.Paths), healthSize(g.Size))
		} else if g.DistinctFiles > 1 && g.DistinctFiles < len(g.Paths) {
			header = fmt.Sprintf("%d paths, %d distinct files (%s each)", len(g.Paths), g.DistinctFiles, healthSize(g.Size))
		}
		a.healthRows = append(a.healthRows, healthDisplayRow{header: header})
		for _, k := range g.Paths {
			a.healthRows = append(a.healthRows, healthDisplayRow{key: k})
		}
	}
}

func (s screen) libraryHealthView() {
	c := s.c
	ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(14).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			s.head("Library health")
			ui.Spacer(c)
			s.action("Library settings", func() { s.openSettings("Library") })
			if s.healthJob != nil {
				if s.healthJob.canceled {
					s.text("Stopping…").TextColor(s.mut)
				} else {
					s.action("Cancel scan", s.cancelHealthScan)
				}
			} else if !s.scanning {
				s.action("Scan local library", s.startHealthScan)
			}
		})
		s.text("Find duplicate files and possible duplicate tracks. Nada never deletes your music.").FontSize(13).TextColor(s.mut)
		if s.healthJob != nil {
			s.text("Checking local files…").TextColor(s.mut)
			c.After(150 * time.Millisecond)
			return
		}
		if s.scanning {
			s.text("Wait for the library index to finish.").TextColor(s.mut)
			return
		}
		if s.healthMessage != "" {
			s.text(s.healthMessage).TextColor(s.mut)
		}
		r := s.healthReport
		if r == nil {
			s.text("Only files with matching sizes are read for exact duplicate checks.").TextColor(s.mut).FontSize(12)
			return
		}
		s.text(fmt.Sprintf("%d indexed files checked, %s read", r.Scanned, healthSize(r.HashedBytes))).TextColor(s.mut).FontSize(12)
		var issues []string
		if r.UnavailableRoots > 0 {
			issues = append(issues, fmt.Sprintf("%d music folders unavailable", r.UnavailableRoots))
		}
		if r.Missing > 0 {
			issues = append(issues, fmt.Sprintf("%d missing", r.Missing))
		}
		if r.Unreadable > 0 {
			issues = append(issues, fmt.Sprintf("%d unreadable", r.Unreadable))
		}
		if r.Unstable > 0 {
			issues = append(issues, fmt.Sprintf("%d changed during scan", r.Unstable))
		}
		if r.Skipped > 0 {
			issues = append(issues, fmt.Sprintf("%d skipped", r.Skipped))
		}
		if len(issues) > 0 {
			s.text(strings.Join(issues, ", ")).TextColor(s.mut).FontSize(12)
		}
		if r.Partial {
			s.text("Results are partial (scan limits or unavailable folders).").TextColor(s.mut).FontSize(12)
		}
		ui.Row(c).Gap(8).Children(func() {
			for _, tab := range []string{"Exact", "Possible"} {
				count := len(r.Exact)
				if tab == "Possible" {
					count = len(r.Possible)
				}
				s.option(fmt.Sprintf("%s (%d)", tab, count), s.healthTab == tab, func() { s.healthTab = tab; s.buildHealthRows() })
			}
		})
		if s.healthTab == "Possible" {
			s.text("Same artist and title only. These may be different recordings or editions.").FontSize(12).TextColor(s.mut)
		}
		if len(s.healthRows) == 0 {
			s.text("No matches found in this scan.").TextColor(s.mut)
			return
		}
		roots := s.activeLibraryRoots()
		ui.List(c, &s.healthList, len(s.healthRows), func(i int) {
			row := s.healthRows[i]
			if row.header != "" {
				ui.Row(c).Height(42).AlignItems(ui.Center).Children(func() { s.text(row.header).Font("Onest Bold").TextColor(s.mut) })
				return
			}
			k := row.key
			track := s.songs[k]
			b := ui.Row(c.Key(fmt.Sprintf("health:%d:%s", i, k))).Height(56).Gap(12).Padding(0, 8).AlignItems(ui.Center).Radius(10)
			if b.Hovered() {
				b.Background(s.soft)
			}
			b.Children(func() {
				ui.Column(c).Grow(1).Basis(0).Gap(4).Focusable().Cursor(ui.CursorPointer).Label("Review " + filepath.Base(k)).OnClick(func() { s.inspectTrack(k) }).Children(func() {
					title := track.Title
					if title == "" {
						title = filepath.Base(k)
					}
					s.text(title).Font("Onest Bold")
					path := k
					if root := extraFolderRoot(roots, k); root != "" {
						if rel, err := filepath.Rel(root, k); err == nil {
							path = filepath.ToSlash(rel)
							if label := extraRootLabel(roots, root); label != "" {
								path = label + "/" + path
							}
						}
					}
					s.text(path).TextColor(s.mut).FontSize(12).Tooltip(k)
				})
				s.button("Folder", "", false, func() { s.revealTrack(k) })
			})
		}).Grow(1).Basis(0)
	})
}
