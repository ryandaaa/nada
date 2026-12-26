package main

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"math"
	"time"
)

type uiState struct {
	drawerState
	waveformState
	collectionsState
	commandState
	confirmHistory bool
	metadataEditorState
	sleepState
	removed removalUndo
	editState
	browserState
	panel, leaving, pop    string
	popAt, eqAt            time.Time
	eq                     float64
	sourceOpen             bool
	menuX, menuY, sidebarW float32
	detailKey              string
	detailArt              ui.ImageSource
	detailQueue            []string
	selected               map[string]bool
	anchor                 int
	contentW               float32
	chromeColor            string
	chromeDark             bool
	mods                   ui.Modifiers
}

func init() {
	symbols["Settings"] = svg("M3 6h6m4 0h8M3 17h10m4 0h4M9 3v6h4V3ZM13 14v6h4v-6Z")
	symbols["Lyrics"] = svg("M4 5h16M4 10h12M4 15h16M4 20h8")
	symbols["More"] = svg("M4 12h1m6 0h1m6 0h1")
	symbols["Check"] = svg("M4 12l5 5 11-11")
	symbols["Filled"] = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M12 22L3 13C-3 5 6-1 12 6C18-1 27 5 21 13Z"/></svg>`))
}
func (a *app) resetPage() {
	a.resetEdit()
	a.confirmHistory = false
	a.sourceOpen = false
	a.sleepMenu = false
	a.pick = ""
	a.cached = false
	a.selected = nil
	a.anchor = 0
}
func (a *app) prepare(c *ui.Context) {
	a.mods = c.Modifiers()
	a.waveformScope()
	a.crossfadeWatch()
	a.checkSleep(time.Now())
	if !a.sleepUntil.IsZero() {
		c.After(min(time.Second, max(time.Millisecond, time.Until(a.sleepUntil))))
	}
	z := a.Zoom
	if z < .75 || z > 2 {
		z = 1
	}
	w, h := c.Size()
	limit := max(.75, min(w*c.Zoom()/720, h*c.Zoom()/525))
	if c.Zoom() != min(z, limit) {
		c.SetZoom(min(z, limit))
	}
	if a.ThemeMode == "System" {
		a.Dark = mygo.Theme.IsDark()
	}
	if a.player != nil && a.player.Playing() {
		now := time.Now()
		if !a.eqAt.IsZero() {
			a.eq += min(.12, now.Sub(a.eqAt).Seconds())
		}
		a.eqAt = now
		if !c.Preferences().ReduceMotion {
			c.After(time.Second / 25)
		}
	} else {
		a.eqAt = time.Time{}
	}
}
func (s screen) chrome() {
	if s.win == nil {
		return
	}
	hex := fmt.Sprintf("#%02x%02x%02x", s.bg.R, s.bg.G, s.bg.B)
	if hex == s.chromeColor && s.Dark == s.chromeDark {
		return
	}
	s.chromeColor = hex
	s.chromeDark = s.Dark
	theme := mygo.ThemeLight
	if s.Dark {
		theme = mygo.ThemeDark
	}
	if s.ThemeMode == "System" {
		theme = mygo.ThemeSystem
	}
	mygo.Theme.SetSource(theme)
	s.win.SetWindowButtonsTheme(theme)
	s.win.SetBackgroundColor(hex)
	rules := fmt.Sprintf("headerbar.titlebar, window > .titlebar { background-image:none; background-color:%s; color:%s; box-shadow:none; border-bottom-width:0; } .titlebar label, .titlebar button { color:%s; text-shadow:none; }", hex, colorHex(s.ink), colorHex(s.ink))
	if err := mygo.Theme.SetGTKCSS(rules); err != nil {
		s.msg = err.Error()
	}
}
func (s screen) preferences() {
	c := s.c
	ui.Scroll(c).Fill().Padding(32).Gap(20).Children(func() {
		s.head("Settings")
		s.text("Appearance").Font("Onest Bold")
		ui.Row(c).Gap(8).Children(func() {
			for _, name := range []string{"System", "Light", "Dark"} {
				s.option(name, s.ThemeMode == "System" && name == "System" || s.ThemeMode != "System" && (name == "Dark" && s.Dark || name == "Light" && !s.Dark), func() { s.ThemeMode = name; s.Dark = name == "Dark"; s.chromeColor = ""; s.save() })
			}
		})
		s.canvasPreferences()
		s.text("Interface scale").Font("Onest Bold")
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, n := range []int{0, 75, 80, 90, 100, 110, 125, 150, 175, 200} {
				v := float32(n) / 100
				name := fmt.Sprintf("%d%%", n)
				if n == 0 {
					name = "System"
				}
				s.option(name, s.Zoom == v, func() { s.Zoom = v; s.save() })
			}
		})
		s.text(fmt.Sprintf("Effective scale %.0f%% (limited by window size)", 100*c.Zoom())).TextColor(s.mut)
		s.text("Playback").Font("Onest Bold")
		s.text("ReplayGain").Font("Onest Bold").FontSize(13)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, mode := range []string{"Off", "Track", "Album"} {
				s.option(mode, s.ReplayGainMode == mode || mode == "Off" && s.ReplayGainMode == "", func() {
					s.cancelCrossfade()
					s.ReplayGainMode = mode
					if s.player != nil {
						s.player.SetVolume(effectiveVolume(s.Volume, mode, s.songs[s.Last].Gain))
					}
					s.save()
				})
			}
		})
		s.text("Normalize using existing gain tags. No changes to your audio files.").FontSize(12).TextColor(s.mut)
		if s.ReplayGainMode != "" && s.ReplayGainMode != "Off" && s.Last != "" {
			s.text("Current track: " + s.songs[s.Last].Gain.status(s.ReplayGainMode)).FontSize(12).TextColor(s.mut)
		}
		s.playbackPreferences()
		s.crossfadePreferences()
		s.text("Library").Font("Onest Bold")
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			s.text("Automatically watch music folder").Grow(1)
			s.option(map[bool]string{true: "Off", false: "On"}[s.DisableFolderWatch], !s.DisableFolderWatch, func() {
				s.DisableFolderWatch = !s.DisableFolderWatch
				s.save()
				if s.win != nil {
					s.reload()
				}
			})
		})
		s.text("New or changed audio is indexed automatically; original files are never rewritten.").FontSize(12).TextColor(s.mut)
		s.text("Fullscreen backgrounds").Font("Onest Bold")
		s.text("Fullscreen shares title and artist with iTunes. Picsum receives only a number.").FontSize(12).TextColor(s.mut)
		ui.Row(c).Gap(8).Children(func() {
			s.option("Online", !s.NoOnlineArt, func() { s.NoOnlineArt = false; s.save() })
			s.option("Local only", s.NoOnlineArt, func() { s.NoOnlineArt = true; s.save() })
		})
	})
}
func (s screen) option(label string, on bool, fn func()) {
	bg, fg := s.soft, s.ink
	if on {
		bg, fg = s.ink, s.paper
	}
	b := ui.Row(s.c.Key(label)).Height(42).Radius(21).Padding(0, 16).AlignItems(ui.Center).Background(bg).Cursor(ui.CursorPointer).Label(label).Focusable().OnClick(fn)
	if !on && b.Hovered() {
		b.Background(s.bg)
	}
	b.Children(func() { s.text(label).TextColor(fg) })
}
func (s screen) heart(k string) {
	name := "Liked Songs"
	if s.Likes[k] {
		name = "Filled"
	}
	scale := float32(1)
	t := time.Since(s.popAt).Seconds() / .22
	if s.pop == k && t < 1 && !s.c.Preferences().ReduceMotion {
		scale += .18 * float32(math.Sin(math.Pi*t))
		s.c.After(16 * time.Millisecond)
	}
	ui.Row(s.c.Key("like:"+k)).Size(34, 34).Center().Radius(17).Cursor(ui.CursorPointer).Label("Like " + k).Focusable().OnClick(func() { s.like(k) }).Children(func() { ui.Icon(s.c, symbols[name]).Size(19, 19).Scale(scale, scale).TextColor(s.ink) })
}
func (s screen) meter() {
	phase := s.eq
	if s.c.Preferences().ReduceMotion {
		phase = 0
	}
	ui.Row(s.c).Size(18, 18).Draw(func(p *ui.Painter, r ui.Rect) {
		for i := range 4 {
			h := float32(9 + 5*math.Sin(phase*float64(7+i)+float64(i)*2))
			p.Fill(ui.Rect{X: r.X + 2 + float32(i)*4, Y: r.Y + (18-h)/2, W: 2, H: h}, s.ink, 1)
		}
	})
}
func (a *app) show(p string) {
	a.panel = p
	if p != "" {
		a.leaving = p
	}
}
func (a *app) switchPanel(p string) {
	if a.immersive {
		a.full(false)
	}
	if a.panel == p {
		p = ""
	}
	a.show(p)
}
func (a *app) full(on bool) {
	a.immersive = on
	a.motion = time.Now()
	a.sceneKey = ""
	a.prior = nil
	a.scene = nil
	if a.win != nil {
		a.win.SetFullScreen(on)
	}
}
func flag(v bool) float32 {
	if v {
		return 1
	}
	return 0
}

func colorHex(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
