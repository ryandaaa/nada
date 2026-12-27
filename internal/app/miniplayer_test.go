package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type miniGeometryFixture struct {
	rect           mygo.Rectangle
	maximized, top bool
	calls          []string
	sizes          [][2]int
}

func (g *miniGeometryFixture) ContentBounds() mygo.Rectangle { return g.rect }
func (g *miniGeometryFixture) SetContentBounds(r mygo.Rectangle) {
	g.calls = append(g.calls, "restore bounds")
	g.rect = r
}
func (g *miniGeometryFixture) SetContentSize(w, h int) {
	g.calls = append(g.calls, "mini size")
	g.sizes = append(g.sizes, [2]int{w, h})
	g.rect.Width, g.rect.Height = w, h
}
func (g *miniGeometryFixture) SetMinimumSize(w, h int) {
	g.calls = append(g.calls, "minimum")
	g.sizes = append(g.sizes, [2]int{w, h})
}
func (g *miniGeometryFixture) IsMaximized() bool     { return g.maximized }
func (g *miniGeometryFixture) Unmaximize()           { g.calls = append(g.calls, "unmaximize") }
func (g *miniGeometryFixture) Maximize()             { g.calls = append(g.calls, "maximize") }
func (g *miniGeometryFixture) IsAlwaysOnTop() bool   { return g.top }
func (g *miniGeometryFixture) SetAlwaysOnTop(v bool) { g.calls = append(g.calls, "pin"); g.top = v }

func TestMiniGeometryNormalRestore(t *testing.T) {
	normal := mygo.Rectangle{X: 115, Y: 73, Width: 1000, Height: 700}
	g := &miniGeometryFixture{rect: normal}
	var m miniPlayerState
	now := time.Now()
	m.beginMiniGeometry(g, now)
	if !m.mini || m.miniPending || m.miniNormal != normal || !slices.Equal(g.calls, []string{"minimum", "mini size"}) || g.top || !slices.Equal(g.sizes, [][2]int{{miniWindowMinW, miniWindowMinH}, {miniWindowContentW, miniWindowContentH}}) {
		t.Fatal("mini normal request", m, g)
	}
	m.toggleMiniPin(g)
	if !m.miniPin || !g.top {
		t.Fatal("explicit pin not applied")
	}
	m.endMiniGeometry(g, mygo.Rectangle{}, now.Add(time.Second))
	if m.mini || m.miniRestoreStage != "" || g.rect != normal || g.top || !slices.Equal(g.calls, []string{"minimum", "mini size", "pin", "minimum", "pin", "restore bounds"}) || g.sizes[len(g.sizes)-1] != [2]int{normalWindowMinW, normalWindowMinH} {
		t.Fatal("restore mismatch", m, g)
	}
	if m.pollMiniGeometry(g, now.Add(time.Second*2)) {
		t.Fatal("normal restore left pending work")
	}
}
func TestMiniGeometryMaximizedTransition(t *testing.T) {
	maximum := mygo.Rectangle{Width: 1920, Height: 1040}
	normal := mygo.Rectangle{X: 140, Y: 82, Width: 1040, Height: 730}
	g := &miniGeometryFixture{rect: maximum, maximized: true, top: true}
	var m miniPlayerState
	start := time.Now()
	m.beginMiniGeometry(g, start)
	if !m.mini || !m.miniPending || !slices.Equal(g.calls, []string{"unmaximize"}) {
		t.Fatal("resized while maximized", m, g)
	}
	if !m.pollMiniGeometry(g, start.Add(50*time.Millisecond)) || len(g.calls) != 1 {
		t.Fatal("early native resize")
	}
	g.maximized = false
	// State change can arrive before GTK's normal configure.
	if !m.pollMiniGeometry(g, start.Add(100*time.Millisecond)) || len(g.calls) != 1 {
		t.Fatal("captured stale max bounds")
	}
	g.rect = normal
	if m.pollMiniGeometry(g, start.Add(200*time.Millisecond)) || m.miniNormal != normal || !slices.Equal(g.calls, []string{"unmaximize", "minimum", "mini size"}) {
		t.Fatal("did not wait for normal geometry", m, g)
	}
	m.toggleMiniPin(g)
	if g.top {
		t.Fatal("pin toggle failed")
	}
	end := start.Add(time.Second)
	m.endMiniGeometry(g, mygo.Rectangle{}, end)
	if m.mini || m.miniRestoreStage != "maximize" || g.rect != normal || !g.top {
		t.Fatal("normal bounds or topmost not restored", m, g)
	}
	if !m.pollMiniGeometry(g, end.Add(20*time.Millisecond)) {
		t.Fatal("remaximized without settling")
	}
	if m.pollMiniGeometry(g, end.Add(100*time.Millisecond)) || g.calls[len(g.calls)-1] != "maximize" {
		t.Fatal("did not request original maximized state", m, g)
	}
}
func TestMiniGeometryTimeoutAndNativeMaximize(t *testing.T) {
	start := time.Now()
	g := &miniGeometryFixture{rect: mygo.Rectangle{Width: 1500, Height: 800}, maximized: true}
	var m miniPlayerState
	m.beginMiniGeometry(g, start)
	if m.pollMiniGeometry(g, start.Add(2*time.Second)) || !m.mini || m.miniPending || len(g.calls) != 1 {
		t.Fatal("timeout repeated native resize", m, g)
	}
	// Even a compositor refusing unmaximize leaves Restore functional.
	m.endMiniGeometry(g, mygo.Rectangle{}, start.Add(2*time.Second))
	if m.mini || g.calls[len(g.calls)-1] != "maximize" {
		t.Fatal("timed out mini could not restore")
	}
	g = &miniGeometryFixture{rect: mygo.Rectangle{X: 50, Y: 70, Width: 1000, Height: 650}}
	normal := g.rect
	m.beginMiniGeometry(g, start)
	g.maximized = true // user maximized the mini window with native controls
	end := start.Add(time.Second)
	m.endMiniGeometry(g, mygo.Rectangle{}, end)
	if m.mini || m.miniRestoreStage != "unmaximize" || g.calls[len(g.calls)-1] != "unmaximize" {
		t.Fatal("normal resize while mini is maximized", m, g)
	}
	g.maximized = false
	if !m.pollMiniGeometry(g, end.Add(20*time.Millisecond)) {
		t.Fatal("normal native transition not awaited")
	}
	if m.pollMiniGeometry(g, end.Add(120*time.Millisecond)) || g.rect != normal || m.miniRestoreStage != "" || g.calls[len(g.calls)-1] != "restore bounds" {
		t.Fatal("native maximization couldn't be undone", m, g)
	}
}

func TestMiniPlayerNativeTransport(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Library")
	a.query = "one"
	a.show("Queue")
	a.player = playbackTestPlayer(t)
	p := a.player
	a.songs[a.Last] = track{Title: "Quiet crossing", Artist: "Fictional ensemble", Length: p.Duration()}
	a.artwork = a.sleeve(a.songs[a.Last], false)
	a.toggleMini()
	tt := ui.NewTester(a.view, 420, 220)
	tt.Advance(time.Second)
	if !a.mini || !tt.HasText("Quiet crossing") || !tt.HasText("Fictional ensemble") || a.player != p {
		t.Fatal("compact view or same-player state missing", tt.Texts())
	}
	for _, label := range []string{"Restore player", "Mini pin", "Previous", "Play", "Next", "Seek", "Volume"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %s", label)
		}
	}
	seek, _ := tt.Find("Seek")
	tt.ClickAt(seek.X+.65*seek.W, seek.Y+seek.H/2)
	tt.Frame()
	if p.Position() < p.Duration()/3 || a.player != p {
		t.Fatal("seek didn't affect existing player", p.Position(), p.Duration())
	}
	volume, _ := tt.Find("Volume")
	tt.ClickAt(volume.X+.3*volume.W, volume.Y+volume.H/2)
	tt.Frame()
	if a.Volume < .1 || a.Volume > .5 || a.player != p {
		t.Fatal("volume didn't affect existing transport", a.Volume)
	}
	click19(t, tt, "Mini pin")
	if !a.miniPin {
		t.Fatal("pin action missing")
	}
	click19(t, tt, "Play")
	if !p.Playing() || a.player != p {
		t.Fatal("play did not use existing player")
	}
	tt.Frame()
	click19(t, tt, "Pause")
	if p.Playing() {
		t.Fatal("pause did not use existing player")
	}
	click19(t, tt, "Restore player")
	if a.mini || a.page != "Library" || a.query != "one" || a.panel != "Queue" || a.player != p || a.Last != "one" {
		t.Fatal("restore lost workspace/transport state", a.page, a.query, a.panel, a.Last)
	}
	tt.SetSize(1280, 800)
	a.toggleMini()
	tt.SetSize(420, 220)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.mini || a.page != "Library" || a.query != "one" || a.panel != "Queue" || a.player != p {
		t.Fatal("Escape did not restore context")
	}
}

func TestMiniPlayerScreens(t *testing.T) {
	dir := os.Getenv("NADA_MINI_SCREENS")
	if dir == "" {
		t.Skip("NADA_MINI_SCREENS is not set")
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := fixture(1)
		a.Dark = dark
		a.songs[a.Last] = track{Title: "Quiet crossing", Artist: "Fictional ensemble", Length: 3*time.Minute + 20*time.Second}
		a.Position = 75 * time.Second
		a.Volume = .58
		a.artwork = a.sleeve(a.songs[a.Last], false)
		a.toggleMini()
		tt := ui.NewTester(a.view, 420, 220)
		tt.Advance(time.Second)
		theme := "Light"
		if dark {
			theme = "Dark"
		}
		snapshot(t, tt, filepath.Join(dir, "34-Mini-Player-"+theme+".png"))
	}
}

func TestMiniPlayerTransferAndOffline(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(0)
	a.Root = t.TempDir()
	local := filepath.Join(a.Root, "fixture.wav")
	a.Last = local
	a.paths = []string{local}
	a.songs[local] = track{Title: "Offline fixture", Artist: "Fictional ensemble", Length: time.Minute}
	a.libraryRootStatuses = []libraryRootStatus{{Root: a.Root, Available: false}}
	a.toggleMini()
	a.Zoom = 2
	tt := ui.NewTester(a.view, 350, 190)
	tt.Advance(time.Second)
	if !tt.HasText("Music folder offline") {
		t.Fatal("offline root status missing", tt.Texts())
	}
	a.tg.want = "tg:-101:1"
	a.tg.playKey = a.tg.want
	a.tg.playFileID = 12
	a.tg.transferProgress = telegramTransferProgress{downloaded: 400, total: 1000}
	tt.Frame()
	if !tt.HasText("Offline, downloading 40%") {
		t.Fatal("combined status missing", tt.Texts())
	}
	for _, label := range []string{"Cancel download", "Restore player", "Seek", "Volume", "Previous", "Next"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 351 || r.Y+r.H > 191 {
			t.Fatalf("compact control clipped: %s %+v %v", label, r, ok)
		}
	}
	if dir := os.Getenv("NADA_MINI_SCREENS"); dir != "" {
		tt.SetSize(420, 220)
		a.Zoom = 1
		tt.Advance(time.Second)
		snapshot(t, tt, filepath.Join(dir, "34-Mini-Transfer-Light.png"))
	}
	click19(t, tt, "Cancel download")
	if a.tg.want != "" || a.tg.playKey != "" || !a.mini || !tt.HasText("Music folder offline") {
		t.Fatal("mini transfer cancel lost current context", tt.Texts())
	}
	if _, ok := tt.Find("Mini pin"); !ok {
		t.Fatal("pin did not return after download canceled")
	}
}

func TestMiniPlayerShortcutsRestoreNavigation(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Library")
	a.query = "one"
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyM)
	if !a.mini || a.query != "one" {
		t.Fatal("shortcut didn't enter mini", a.mini, a.query)
	}
	tt.SetSize(420, 220)
	tt.Key(ui.Ctrl, ui.KeyK)
	tt.SetSize(1520, 960)
	tt.Frame()
	if a.mini || !a.commandOpen || a.query != "one" {
		t.Fatal("command palette didn't restore context")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyM)
	if !a.mini {
		t.Fatal("second mini shortcut failed")
	}
	tt.SetSize(420, 220)
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.SetSize(1520, 960)
	tt.Frame()
	if a.mini || a.page != "Search" {
		t.Fatal(a.mini, a.page)
	}
}
