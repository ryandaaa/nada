package app

import (
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSmartLibrary(t *testing.T) {
	a := fixture(1)
	a.dir = t.TempDir()
	now := time.Date(2026, 12, 26, 17, 0, 0, 0, time.UTC)
	a.paths = []string{"one", "two"}
	a.rememberLibrary(now)
	a.paths = append(a.paths, "three")
	a.rememberLibrary(now.Add(time.Minute))
	a.recordStart("two", now)
	a.recordStart("two", now.Add(time.Minute))
	a.recordStart("one", now.Add(time.Second))
	a.Recent = []string{"two", "one"}
	a.save()
	for name, want := range map[string][]string{"Recently added": {"three", "one", "two"}, "Most played": {"two", "one"}, "Never played": {"three"}, "Recently played": {"two", "one"}} {
		a.nav("smart:" + name)
		if !slices.Equal(a.visible(), want) {
			t.Fatalf("%s: %v", name, a.visible())
		}
	}
	fresh := newApp(a.dir)
	if fresh.Stats["two"].Plays != 2 || fresh.Stats["three"].FirstSeen != now.Add(time.Minute) {
		t.Fatal(fresh.Stats)
	}
	a.nav("Home")
	tt := ui.NewTester(a.view, 1440, 900)
	click19(t, tt, "Most played")
	if a.page != "smart:Most played" || !tt.HasText("two") || tt.HasText("three") {
		t.Fatal(a.page, tt.Texts())
	}
}
func TestSleepTimer(t *testing.T) {
	a := fixture(1)
	a.dir = t.TempDir()
	now := time.Now()
	a.armSleep(now, 30*time.Minute, false)
	if a.sleepAtEnd || a.sleepUntil != now.Add(30*time.Minute) {
		t.Fatal(a.sleepState)
	}
	a.checkSleep(now.Add(29 * time.Minute))
	if a.sleepUntil.IsZero() {
		t.Fatal("early stop")
	}
	a.checkSleep(now.Add(31 * time.Minute))
	if !a.sleepUntil.IsZero() {
		t.Fatal("expired not cleared")
	}
	a.armSleep(now, 0, true)
	if !a.consumeSleepEnd() || a.sleepAtEnd || a.consumeSleepEnd() {
		t.Fatal("end-of-track flag")
	}
	tt := ui.NewTester(a.view, 1440, 900)
	click19(t, tt, "Sleep timer")
	if err := tt.Click("15 minutes"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if a.sleepUntil.IsZero() {
		t.Fatal("menu didn't arm")
	}
	click19(t, tt, "Sleep timer")
	click19(t, tt, "Off")
	if !a.sleepUntil.IsZero() {
		t.Fatal("menu didn't cancel")
	}
}
func TestRemovalUndo(t *testing.T) {
	a := fixture(1)
	a.Lists[0].Songs = []string{"one", "two", "three"}
	a.nav("list:Set 0")
	tt := ui.NewTester(a.view, 1440, 900)
	// Select the specific first row's removal by its position.
	r, _ := tt.Find("Details two")
	for _, label := range []string{"Remove"} {
		// Multiple identical labels exist; the second row's button is positioned
		// immediately before the add and overflow controls.
		first, ok := tt.Find(label)
		if !ok {
			t.Fatal("remove missing")
		}
		tt.ClickAt(first.X+first.W/2, r.Y+r.H/2)
	}
	tt.Frame()
	if slices.Contains(a.current().Songs, "two") {
		t.Fatal(a.current().Songs)
	}
	click19(t, tt, "Undo removal")
	if !slices.Equal(a.current().Songs, []string{"one", "two", "three"}) {
		t.Fatal(a.current().Songs)
	}
	a.removeReference("Set 0", "two", false)
	a.current().Songs = append(a.current().Songs, "other")
	if !a.undoRemoval() || !slices.Equal(a.current().Songs, []string{"one", "two", "three", "other"}) {
		t.Fatal("later changes overwritten")
	}
	a.removeReference("", "two", true)
	if !a.undoRemoval() || !slices.Equal(a.Queue, []string{"one", "two", "three"}) {
		t.Fatal(a.Queue)
	}
	a.queueEmpty = true
	a.Queue = nil
	a.dir = t.TempDir()
	a.save()
	fresh := newApp(a.dir)
	if !fresh.queueEmpty {
		t.Fatal("clear queue not restored")
	}
}
func TestSeekPreview(t *testing.T) {
	a := fixture(1)
	a.Position = 10 * time.Second
	tt := ui.NewTester(a.view, 1440, 900)
	r, ok := tt.Find("Seek")
	if !ok {
		t.Fatal("seek")
	}
	tt.Move(r.X+r.W*.5, r.Y+r.H/2)
	tt.Frame()
	if _, ok := tt.Find("Seek preview"); !ok {
		t.Fatal("preview absent", tt.Texts())
	}
	tt.ClickAt(r.X+r.W*.5, r.Y+r.H/2)
	tt.Frame()
	if a.Position < 25*time.Second || a.Position > 35*time.Second {
		t.Fatal("paused seek position", a.Position)
	}
}
func TestListening20Screens(t *testing.T) {
	dir := os.Getenv("NADA_MILESTONE20")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	a := playlistFixture(t)
	a.nav("Home")
	a.rememberLibrary(time.Now())
	a.recordStart(a.paths[0], time.Now())
	a.recordStart(a.paths[0], time.Now())
	a.recordStart(a.paths[1], time.Now())
	a.Recent = slices.Clone(a.paths[:3])
	for _, dark := range []bool{false, true} {
		a.Dark = dark
		a.nav("Home")
		tt := ui.NewTester(a.view, 1520, 960)
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		snapshot(t, tt, filepath.Join(dir, "20-Home-"+mode+".png"))
		click19(t, tt, "Most played")
		snapshot(t, tt, filepath.Join(dir, "20-Smart-"+mode+".png"))
		click19(t, tt, "Sleep timer")
		snapshot(t, tt, filepath.Join(dir, "20-Sleep-"+mode+".png"))
		tt.Key(0, ui.KeyEscape)
		a.nav("list:Evening playlist")
		tt.Frame()
		a.removeReference("Evening playlist", a.paths[1], false)
		tt.Frame()
		snapshot(t, tt, filepath.Join(dir, "20-Undo-"+mode+".png"))
		a.undoRemoval()
		a.openSettings("Playback")
		tt.Frame()
		// Scroll playback settings into view; screenshot only actual toolkit output.
		r, _ := tt.Find("Main surface")
		tt.Scroll(r.X+100, r.Y+r.H*.7, 0, 520)
		tt.Advance(time.Second)
		snapshot(t, tt, filepath.Join(dir, "20-Playback-"+mode+".png"))
	}
}
