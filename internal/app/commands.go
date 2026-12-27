package app

import (
	"fmt"
	"nada/internal/assets"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type commandState struct {
	commandOpen                                               bool
	commandQuery                                              string
	commandIndex                                              int
	commandList                                               ui.ListState
	priorVolume                                               float64
	commandTrackQuery                                         string
	commandTrackLibrary, commandTrackLikes, commandTrackStats uint64
	commandTrackKeys                                          []string
	commandTrackValid                                         bool
}

type nadaCommand struct {
	label, detail, icon string
	run                 func()
}

func (a *app) openCommands() {
	if a.modal {
		return
	}
	if a.mini {
		a.exitMini()
	}
	a.commandOpen = true
	a.commandQuery = ""
	a.commandIndex = 0
	a.commandList = ui.ListState{}
	a.commandTrackValid = false
}
func (a *app) seekBy(delta time.Duration) {
	pos := a.Position
	if a.player != nil {
		pos = a.trackPosition()
	}
	a.seekTo(pos + delta)
}
func (a *app) changeVolume(v float64) {
	a.cancelCrossfade()
	a.Volume = max(0, min(1, v))
	if a.player != nil {
		a.player.SetVolume(a.playVolume(a.Last))
	}
	a.saveTransport()
}
func (a *app) toggleMute() {
	if a.Volume > 0 {
		a.priorVolume = a.Volume
		a.changeVolume(0)
	} else {
		v := a.priorVolume
		if v <= 0 {
			v = .72
		}
		a.changeVolume(v)
	}
}
func (a *app) shortcutActions(c *ui.Context) {
	if a.modal || a.commandOpen {
		return
	}
	ctrl := func(mods ui.Modifiers, key ui.Key) bool {
		return c.Shortcut(ui.Ctrl|mods, key) || c.Shortcut(ui.Cmd|mods, key)
	}
	if ctrl(0, ui.KeyQ) && !c.ShortcutRepeated() {
		if a.win != nil {
			mygo.App.Quit()
		}
		return
	}
	if ctrl(ui.Shift, ui.KeyM) && !c.ShortcutRepeated() {
		a.toggleMini()
		return
	}
	if ctrl(0, ui.KeyK) && !c.ShortcutRepeated() {
		a.openCommands()
		return
	}
	if ctrl(0, ui.KeyF) && !c.ShortcutRepeated() {
		a.nav("Search")
		return
	}
	if ctrl(0, ui.KeySpace) && !c.ShortcutRepeated() {
		a.toggle()
		return
	}
	if !c.FocusTakesText() && c.Shortcut(0, ui.KeySpace) && !c.ShortcutRepeated() {
		a.toggle()
		return
	}
	if ctrl(ui.Shift, ui.KeyRight) && !c.ShortcutRepeated() {
		a.step(1)
		return
	}
	if ctrl(ui.Shift, ui.KeyLeft) && !c.ShortcutRepeated() {
		a.step(-1)
		return
	}
	if c.Shortcut(ui.Alt, ui.KeyRight) {
		a.seekBy(10 * time.Second)
		return
	}
	if c.Shortcut(ui.Alt, ui.KeyLeft) {
		a.seekBy(-10 * time.Second)
		return
	}
	if ctrl(0, ui.KeyUp) {
		a.changeVolume(a.Volume + .05)
		return
	}
	if ctrl(0, ui.KeyDown) {
		a.changeVolume(a.Volume - .05)
		return
	}
	if ctrl(0, ui.KeyM) && !c.ShortcutRepeated() {
		a.toggleMute()
		return
	}
	if ctrl(0, ui.KeyComma) && !c.ShortcutRepeated() {
		a.nav("Settings")
		return
	}
	if c.Shortcut(0, ui.KeyF11) && !c.ShortcutRepeated() {
		a.full(!a.immersive)
		return
	}
	if ctrl(0, ui.KeyL) && !c.ShortcutRepeated() {
		a.switchPanel("Now playing")
		return
	}
	if ctrl(0, ui.KeyJ) && !c.ShortcutRepeated() {
		a.switchPanel("Queue")
		return
	}
	if ctrl(0, ui.KeyZ) && !c.FocusTakesText() && !c.ShortcutRepeated() {
		a.undoRemoval()
	}
}
func (a *app) commandResults() []nadaCommand {
	q := strings.ToLower(strings.TrimSpace(a.commandQuery))
	cmds := []nadaCommand{
		{"Play or pause", "Ctrl Space", "Play", a.toggle},
		{"Next track", "Ctrl Shift Right", "Next", func() { a.step(1) }},
		{"Previous track", "Ctrl Shift Left", "Previous", func() { a.step(-1) }},
		{"Open Library", "", "Library", func() { a.nav("Library") }},
		{"Open audio files", "", "Folder", a.chooseAudioFiles},
		{"Browse artists", "", "Artists", func() { a.nav("Artists") }},
		{"Browse albums", "", "Albums", func() { a.nav("Albums") }},
		{"Browse folders", "", "Folder", func() { a.nav(folderCollectionKind) }},
		{"Browse genres", "", "Library", func() { a.nav(genreCollectionKind) }},
		{"Search music", "Ctrl F", "Search", func() { a.nav("Search") }},
		{"Show Queue", "Ctrl J", "Queue", func() { a.switchPanel("Queue") }},
		{"Now playing", "Ctrl L", "Lyrics", func() { a.switchPanel("Now playing") }},
		{"Liked Songs", "", "Liked Songs", func() { a.nav("Liked Songs") }},
		{"Listening history", "", "History", func() { a.nav("History") }},
		{"Open Settings", "Ctrl ,", "Settings", func() { a.nav("Settings") }},
		{"Playback settings", "", "Settings", func() { a.openSettings("Playback") }},
		{"Keyboard shortcuts", "", "Settings", func() { a.openSettings("Shortcuts") }},
		{"Browse playlists", "", "Playlist", func() { a.nav(playlistOverviewPage) }},
		{"New playlist", "", "Add", func() { a.nav("New playlist") }},
		{"New smart playlist", "", "Add", func() { a.openSmartCreation("") }},
		{"Import playlist M3U", "", "Import", a.importM3U},
		{"Toggle theme", "", "Theme", func() { a.Dark = !a.Dark; a.ThemeMode = ""; a.save() }},
		{"Mute / unmute", "Ctrl M", "Volume", a.toggleMute},
		{"Immersive mode", "F11", "Expand", func() { a.full(!a.immersive) }},
		{"Mini player", "Ctrl Shift M", "Mini player", a.toggleMini},
		{"Set A–B loop start", "", "Repeat", a.setABStart},
		{"Set A–B loop end", "", "Repeat", a.setABEnd},
		{"Clear A–B loop", "", "Repeat", a.clearABLoop},
	}
	var out []nadaCommand
	for _, cmd := range cmds {
		if q == "" || strings.Contains(strings.ToLower(cmd.label+" "+cmd.detail), q) {
			out = append(out, cmd)
		}
		if q == "" && len(out) == 7 {
			break
		}
	}
	if q != "" && len(out) < 12 {
		query := compileLibrarySearch(a.commandQuery)
		if !a.commandTrackValid || a.commandTrackQuery != a.commandQuery ||
			a.commandTrackLibrary != a.collectionsEpoch || a.commandTrackLikes != a.searchEpoch || a.commandTrackStats != a.statsEpoch {
			a.commandTrackQuery = a.commandQuery
			a.commandTrackLibrary, a.commandTrackLikes, a.commandTrackStats = a.collectionsEpoch, a.searchEpoch, a.statsEpoch
			a.commandTrackValid = true
			a.commandTrackKeys = nil
			if query.invalid == "" {
				for _, k := range a.paths {
					if t, ok := a.songs[k]; ok && query.matchesAppTrack(a, t, k) {
						a.commandTrackKeys = append(a.commandTrackKeys, k)
						if len(a.commandTrackKeys) >= 12 {
							break
						}
					}
				}
			}
		}
		for _, k := range a.commandTrackKeys {
			if t, ok := a.songs[k]; ok {
				out = append(out, nadaCommand{t.Title, t.Artist, "Nada", func() { a.inspectTrack(k) }})
				if len(out) >= 12 {
					break
				}
			}
		}
	}
	return out
}
func (s screen) commands() {
	if !s.commandOpen {
		return
	}
	c := s.c
	w, h := c.Size()
	ui.DialogBase(c, &s.commandOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .36))
		panel.Label("Command palette").Width(min(600, w*.82)).MaxHeight(min(560, h*.8)).Padding(12).Gap(8).Radius(20).Background(s.paper).Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, .26))
		if c.Shortcut(ui.Ctrl, ui.KeyK) || c.Shortcut(ui.Cmd, ui.KeyK) {
			s.commandOpen = false
			return
		}
		results := s.commandResults()
		if len(results) > 0 {
			s.commandIndex = max(0, min(s.commandIndex, len(results)-1))
		}
		execute := func(i int) {
			if i < 0 || i >= len(results) {
				return
			}
			s.commandOpen = false
			results[i].run()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Height(48).Padding(0, 14).Radius(12).Background(s.soft).Children(func() {
			ui.Icon(c, assets.Symbols["Search"]).Size(19, 19).TextColor(s.mut)
			input := ui.TextInput(c.Key("command-query"), &s.commandQuery).Label("Search commands or music").Placeholder("Search commands or music").Font("Onest").Grow(1).Basis(0).BorderWidth(0).Background(s.soft).TextColor(s.ink).AutoFocus()
			if input.Changed() {
				s.commandIndex = 0
				s.commandList.ScrollTo(0, ui.Start)
				results = s.commandResults()
			}
			if c.Shortcut(0, ui.KeyDown) && len(results) > 0 {
				s.commandIndex = (s.commandIndex + 1) % len(results)
				s.commandList.ScrollIntoView(s.commandIndex)
			}
			if c.Shortcut(0, ui.KeyUp) && len(results) > 0 {
				s.commandIndex = (s.commandIndex + len(results) - 1) % len(results)
				s.commandList.ScrollIntoView(s.commandIndex)
			}
			input.OnSubmit(func() { execute(s.commandIndex) })
			s.button("Close", "", false, func() { s.commandOpen = false })
		})
		if len(results) == 0 {
			s.text("No matches").Padding(12).TextColor(s.mut)
			return
		}
		ui.List(c.Key("command-results"), &s.commandList, len(results), func(i int) {
			cmd := results[i]
			row := ui.Row(c.Key(fmt.Sprintf("command:%d:%s", i, cmd.label))).Height(44).Radius(10).Padding(0, 12).AlignItems(ui.Center).Gap(12).Cursor(ui.CursorPointer).Focusable().Label("Command " + cmd.label).OnClick(func() { execute(i) })
			if i == s.commandIndex || row.Hovered() {
				row.Background(s.soft)
			}
			row.Children(func() {
				ui.Icon(c, assets.Symbols[cmd.icon]).Size(17, 17).TextColor(s.mut)
				s.text(cmd.label).Grow(1).Basis(0)
				s.text(cmd.detail).TextColor(s.mut).FontSize(12).Shrink(1)
			})
		}).Height(min(float32(len(results))*44, min(420, h*.57))).Scrollbars(false)

	})
}
