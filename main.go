package main

import (
	_ "embed"
	"fmt"
	"github.com/egoist/mygo"

	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
	"github.com/egoist/mygo/ui"
	"log"
	"os"
	"path/filepath"

	"time"
)

//go:embed fonts/Onest-Regular.ttf
var regular []byte

//go:embed fonts/Onest-Bold.ttf
var bold []byte

func fonts() {
	for name, data := range map[string][]byte{"Onest": regular, "Onest Bold": bold} {
		if err := ui.RegisterFont(data, name); err != nil {
			panic(err)
		}
	}
}

func svg(d string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + d + `"/></svg>`))
}

var symbols = map[string]*ui.SVG{
	"Nada":        svg("M2 10v4M6 6v12M10 2v20M14 8v8M18 5v14M22 10v4"),
	"Sidebar":     svg("M3 5h18M3 12h18M3 19h18"),
	"Library":     svg("M4 4v16M9 4v16M14 5l5 14"),
	"Liked Songs": svg("M12 21L3 12C-2 4 8 0 12 7C16 0 26 4 21 12Z"),
	"Theme":       svg("M20 15A9 9 0 0 1 9 4A9 9 0 1 0 20 15Z"),
	"Refresh":     svg("M20 10A8 8 0 1 0 19 17M20 4v6h-6"),
	"Play":        svg("M7 4l13 8-13 8z"), "Pause": svg("M8 5v14M16 5v14"),
	"Previous": svg("M5 5v14M19 5L8 12l11 7z"), "Next": svg("M19 5v14M5 5l11 7-11 7z"),
}

func clock(d time.Duration) string {
	return fmt.Sprintf("%d:%02d", int(d.Seconds())/60, int(d.Seconds())%60)
}
func main() {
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
		fonts()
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

//go:embed wordmark.svg
var lettering []byte

//go:embed monogram.svg
var initial []byte
var wordmark = ui.MustParseSVG(lettering)
var monogram = ui.MustParseSVG(initial)
