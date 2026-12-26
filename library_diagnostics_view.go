package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

const libraryDiagnosticsPage = "Scan diagnostics"

// A quiet link replaces the existing skipped-count label. No additional
// permanent chrome, metrics cards, or destructive actions.
func (s screen) libraryScanDiagnosticsLink() {
	d := s.scanDiagnostics
	label := ""
	if d.Total > 0 {
		label = fmt.Sprintf("%d skipped audio files", d.Total)
		if d.Total == 1 {
			label = "1 skipped audio file"
		}
	} else if len(d.UnavailableRoots) > 0 {
		label = "Some music folders could not be scanned"
	}
	if label == "" {
		return
	}
	c := s.c
	row := ui.Row(c.Key("scan-diagnostics-link")).Height(26).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Focusable().Label("Review scan diagnostics").OnClick(func() { s.nav(libraryDiagnosticsPage) })
	color := s.mut
	if row.Hovered() || row.FocusVisible() {
		color = s.ink
	}
	row.Children(func() {
		s.text(label).FontSize(12).TextColor(color)
		ui.Icon(c, symbols["Forward"]).Size(11, 11).TextColor(color)
	})
}

func (s screen) libraryScanDiagnosticsView() {
	c := s.c
	d := s.scanDiagnostics
	ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			s.head("Scan diagnostics")
			ui.Spacer(c)
			s.action("Library", func() { s.nav("Library") })
			s.action("Music folders", func() { s.openSettings("Library") })
			if !s.scanning {
				s.button("Refresh", "", false, s.reload)
			}
		})
		if s.scanning {
			s.text("Scanning music folders…").TextColor(s.mut)
			s.text("Showing the last completed scan until the refresh finishes.").FontSize(12).TextColor(s.mut)
		}
		if len(d.UnavailableRoots) > 0 {
			message := fmt.Sprintf("%d folders excluded because their scans were incomplete.", len(d.UnavailableRoots))
			if len(d.UnavailableRoots) == 1 {
				message = "1 folder excluded because its scan was incomplete."
			}
			ui.Text(c, message).Font("Onest").FontSize(13).TextColor(s.mut)
			for _, root := range d.UnavailableRoots {
				reason := "Not scanned"
				for _, status := range s.libraryRootStatuses {
					if status.Root == root && status.Error != "" {
						reason = status.Error
						break
					}
				}
				ui.Column(c).Gap(3).Children(func() {
					s.text(root).FontSize(12).TextColor(s.mut).Tooltip(root)
					s.text(reason).FontSize(12).TextColor(s.mut).Tooltip(reason)
				})
			}
		}
		if d.Total == 0 {
			if d.ScannedRoots > 0 {
				s.text("No skipped audio files in available folders.").TextColor(s.mut)
			} else if !s.scanning && len(d.UnavailableRoots) == 0 {
				s.text("Refresh the library to see scan diagnostics.").TextColor(s.mut)
			}
			return
		}
		ui.Row(c).AlignItems(ui.Center).Gap(16).Wrap().Children(func() {
			label := fmt.Sprintf("%d skipped audio files", d.Total)
			if d.Total == 1 {
				label = "1 skipped audio file"
			}
			s.text(label).Font("Onest Bold")
			if d.Invalid > 0 {
				label := fmt.Sprintf("%d read or decode failures", d.Invalid)
				if d.Invalid == 1 {
					label = "1 read or decode failure"
				}
				s.text(label).FontSize(12).TextColor(s.mut)
			}
			if d.UnsupportedExtensions > 0 {
				label := fmt.Sprintf("%d files with unsupported extensions", d.UnsupportedExtensions)
				if d.UnsupportedExtensions == 1 {
					label = "1 file with unsupported extension"
				}
				s.text(label).FontSize(12).TextColor(s.mut)
			}
		})
		if len(d.Items) < d.Total {
			s.text(fmt.Sprintf("Showing first %d of %d skipped files", len(d.Items), d.Total)).FontSize(12).TextColor(s.mut)
		}
		s.list.Header = nil
		ui.List(c.Key("scan-diagnostic-rows"), &s.list, len(d.Items), func(i int) {
			issue := d.Items[i]
			ui.Column(c.Key("scan-issue:"+issue.Path)).Height(70).Padding(0, 6).Gap(3).Label("Skipped " + filepath.Base(issue.Path)).Children(func() {
				s.text(filepath.Base(issue.Path)).Font("Onest Bold").Tooltip(issue.Path)
				s.text(issue.displayPath()).FontSize(12).TextColor(s.mut).Tooltip(issue.Path)
				s.text(issue.reason()).FontSize(12).TextColor(s.mut).Tooltip(issue.reason())
			})
		}).Grow(1).Basis(0)
	})
}
