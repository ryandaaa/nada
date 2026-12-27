package app

import (
	"fmt"
	"nada/internal/assets"

	"github.com/egoist/mygo/ui"
)

func (s screen) libraryFolders() {
	c := s.c
	roots := s.activeLibraryRoots()
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		s.text("Music folders").Font("Onest Bold").Grow(1)
		if len(roots) < maxLibraryRoots {
			s.action("Add folder", func() { s.libraryRemoveRoot = ""; s.libraryReplaceRoot = ""; s.folder() })
		}
		s.action("Open files", s.chooseAudioFiles)
		s.button("Refresh", "", false, s.reload)
	})
	if s.msg != "" {
		s.text(s.msg).TextColor(s.mut).FontSize(13).Tooltip(s.msg)
	}
	if len(roots) == 0 {
		s.text("No music folders selected.").TextColor(s.mut)
		return
	}
	ui.Column(c).Gap(2).Children(func() {
		for _, root := range roots {
			status := "Not scanned yet"
			changed := false
			reason := ""
			for _, r := range s.libraryRootStatuses {
				if r.Root != root {
					continue
				}
				changed, reason = r.IdentityChanged, r.Error
				if !r.Available {
					status = "Unavailable"
					if changed {
						status = "Location changed"
					}
					if r.Tracks > 0 {
						status += fmt.Sprintf(" — %d indexed tracks retained", r.Tracks)
					}
				} else {
					word := "tracks"
					if r.Tracks == 1 {
						word = "track"
					}
					status = fmt.Sprintf("%d %s", r.Tracks, word)
				}
				break
			}
			if s.scanning && status == "Not scanned yet" {
				status = "Scanning…"
			}
			ui.Row(c.Key("library-folder:" + root)).MinHeight(60).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, assets.Symbols["Folder"]).Size(20, 20).TextColor(s.mut)
				ui.Column(c).Grow(1).Basis(0).Gap(5).Children(func() {
					s.text(root).Font("Onest Bold").Tooltip(root)
					line := s.text(status).FontSize(12).TextColor(s.mut)
					if reason != "" {
						line.Tooltip(reason)
					}
				})
				if changed && !s.scanning {
					s.action("Use new location", func() { s.libraryRemoveRoot = ""; s.libraryReplaceRoot = root })
				}
				if len(roots) > 1 {
					b := ui.Row(c.Key("remove-folder:"+root)).Height(36).Padding(0, 12).Radius(12).Center().Label("Remove folder " + root).Tooltip("Remove from library").Cursor(ui.CursorPointer).Focusable().OnClick(func() { s.libraryReplaceRoot = ""; s.libraryRemoveRoot = root })
					if b.Hovered() {
						b.Background(s.soft)
					}
					b.Children(func() { ui.Icon(c, assets.Symbols["Remove"]).Size(18, 18).TextColor(s.mut) })
				}
			})
			if s.libraryReplaceRoot == root && changed {
				ui.Column(c).Gap(8).Padding(12).Radius(12).Background(s.soft).Children(func() {
					s.text("Use the new location for this folder?").Font("Onest Bold")
					ui.Text(c, "If a drive was unplugged, reconnect it instead. Otherwise, Nada will index the new location. Unavailable tracks may leave the active queue; playlists and audio files are not deleted.").Font("Onest").FontSize(13).TextColor(s.mut)
					ui.Row(c).Gap(8).Children(func() {
						s.action("Cancel", func() { s.libraryReplaceRoot = "" })
						s.option("Confirm new location", true, func() { s.libraryReplaceRoot = ""; s.acceptLibraryRootReplacement(root) })
					})
				})
			}
			if s.libraryRemoveRoot == root {
				ui.Column(c).Gap(8).Padding(12).Radius(12).Background(s.soft).Children(func() {
					s.text("Remove this folder from your library?").Font("Onest Bold")
					ui.Text(c, "Audio files and playlist references are not deleted.").Font("Onest").FontSize(13).TextColor(s.mut)
					ui.Row(c).Gap(8).Children(func() {
						s.action("Cancel", func() { s.libraryRemoveRoot = "" })
						s.option("Remove folder", true, func() { s.libraryRemoveRoot = ""; s.removeLibraryRoot(root) })
					})
				})
			}
		}
	})
	if len(roots) == maxLibraryRoots {
		s.text("8 folder limit reached.").FontSize(12).TextColor(s.mut)
	}
}
