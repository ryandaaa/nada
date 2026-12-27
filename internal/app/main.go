package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"nada/internal/assets"

	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
	"github.com/egoist/mygo/ui"
	"log"
	"os"
	"path/filepath"

	"time"
)

func clock(d time.Duration) string {
	return fmt.Sprintf("%d:%02d", int(d.Seconds())/60, int(d.Seconds())%60)
}
func Run() {
	mygo.App.SetName("Nada")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	home, _ := os.UserHomeDir()
	config, e := os.UserConfigDir()
	if e != nil {
		log.Fatal(e)
	}
	a := newApp(filepath.Join(config, "Nada"))
	wd, _ := os.Getwd()
	files, folder := resolveAudioArgs(os.Args[1:], wd)
	if folder != "" && len(files) == 0 {
		// Explicit directory launch adds the selected location instead of
		// overwriting a previously configured music collection.
		if _, err := a.configureLibraryRoot(folder); err != nil {
			a.msg = err.Error()
		}
	}
	if a.Root == "" {
		a.Root = filepath.Join(home, "Music")
	}
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
		next, folder := resolveAudioArgs(args, workingDir)
		if len(next) > 0 {
			a.openFiles(next, true)
		} else if folder != "" {
			if err := a.addLibraryRoot(folder); err != nil {
				a.msg = err.Error()
				a.refresh()
			}
		}
	})
	mygo.App.OnOpenFile(func(path string) { f, _ := resolveAudioArgs([]string{path}, wd); a.openFiles(f, true) })

	defer a.close()
	mygo.App.WhenReady(func() {
		assets.RegisterFonts()
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Nada", MinWidth: 780, MinHeight: 610, Width: 1220, Height: 810, Content: ui.View(a.view)})
		a.win.OnLeaveFullScreen(func() { a.immersive = false; a.refresh() })
		a.win.OnFileDrop(func(e *mygo.FileDropEvent) { a.dropAudioFiles(e.Paths, wd) })
		a.connectMedia()
		a.restoreExplicitThenReload(files)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	a.cancelHealthScan()
	a.stopOnlineArt()
	a.stopTelegramExport()
	a.cancelTelegramCacheReview()
	a.cancelTelegramTransfer()
	a.cancelTelegramSync()
	if a.tg.client != nil {
		a.tg.client.request("close", "shutdown", nil)
	}
	a.watcher.close()
	if a.player != nil {
		a.player.Pause()
		a.syncGapless()
		a.Position = a.trackPosition()
	}
	a.close()
	a.finishStateWrites()
}
