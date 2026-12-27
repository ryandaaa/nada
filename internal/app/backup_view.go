package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s screen) backupPreferences() {
	c := s.c
	s.head("Library backup")
	ui.Row(c).Gap(10).Wrap().Children(func() {
		s.action("Export backup", s.exportNadaBackup)
		s.action("Import backup", s.importNadaBackup)
	})
}
func (a *app) backupMessage(title, message, detail string, buttons []string) (bool, error) {
	cancel := -1
	if len(buttons) > 1 {
		cancel = len(buttons) - 1
	}
	r, e := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageInfo, Title: title, Message: message, Detail: detail, Buttons: buttons, DefaultButton: 0, CancelButton: cancel})
	return e == nil && r.Button == 0, e
}
func (a *app) backupError(e error) {
	if e != nil {
		a.msg = e.Error()
		mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageError, Title: "Library backup", Message: e.Error(), Buttons: []string{"OK"}})
	}
}
func (a *app) exportNadaBackup() {
	b, report, e := a.buildNadaBackup()
	if e != nil {
		a.backupError(e)
		return
	}
	yes, e := a.backupMessage("Export library backup", report.overview("Export"), report.detail()+"\nAudio files and private Telegram/account data are not included.", []string{"Continue", "Cancel"})
	if e != nil {
		a.backupError(e)
		return
	}
	if !yes {
		return
	}
	path, e := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "Export library backup", DefaultPath: "Nada-library.nadabackup", Filters: []mygo.FileFilter{{Name: "Nada backup", Extensions: []string{"nadabackup"}}}})
	if e != nil {
		a.backupError(e)
		return
	}
	if path == "" {
		return
	}
	if e = writeNadaBackup(path, b); e != nil {
		a.backupError(e)
		return
	}
	a.backupMessage("Backup exported", "Library backup saved.", "Keep the backup private if it contains personal track names or artwork.", []string{"OK"})
}
func (a *app) importNadaBackup() {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Import library backup", Filters: []mygo.FileFilter{{Name: "Nada backup", Extensions: []string{"nadabackup"}}}})
	if e != nil {
		a.backupError(e)
		return
	}
	if len(paths) == 0 {
		return
	}
	b, e := readNadaBackup(paths[0])
	if e != nil {
		a.backupError(e)
		return
	}
	for {
		p, e := a.planBackupMerge(b)
		if e != nil {
			a.backupError(e)
			return
		}
		yes, e := a.backupMessage("Merge library backup", p.report.overview("Add"), p.report.detail()+"\nExisting playlists and edits are preserved. Static tracks must match uniquely in your configured music folders; smart rules use the current library.", []string{"Merge", "Cancel"})
		if e != nil {
			a.backupError(e)
			return
		}
		if !yes {
			return
		}
		// A native dialog can yield to watcher/UI callbacks. Re-plan against
		// the current index and re-confirm if the preview counts changed.
		fresh, e := a.planBackupMerge(b)
		if e != nil {
			a.backupError(e)
			return
		}
		if fresh.report != p.report {
			continue
		}
		if e = a.commitBackupMerge(fresh); e != nil {
			a.backupError(e)
			return
		}
		a.backupMessage("Backup merged", fresh.report.overview("Added"), fresh.report.detail(), []string{"OK"})
		return
	}
}
