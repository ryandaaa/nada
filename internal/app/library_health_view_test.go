package app

import (
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func healthViewFixture(t *testing.T) *app {
	t.Helper()
	a := newApp(t.TempDir())
	a.Root = t.TempDir()
	a.Dark = true
	path, _ := gaplessTestWAV(t, a.Root, "Quiet Horizon", 8000, 1, 8000, 1)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clear(data[44:])
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(a.Root, "Archive")
	if err = os.Mkdir(archive, 0700); err != nil {
		t.Fatal(err)
	}
	duplicate := filepath.Join(archive, "Quiet Horizon.wav")
	if err = os.WriteFile(duplicate, data, 0600); err != nil {
		t.Fatal(err)
	}
	mix := filepath.Join(a.Root, "Quiet Horizon - alternate.wav")
	alt := append([]byte(nil), data...)
	alt[44] = 1
	if err = os.WriteFile(mix, alt, 0600); err != nil {
		t.Fatal(err)
	}
	a.paths = []string{path, duplicate, mix, "tg:42:10"}
	for _, k := range a.paths[:3] {
		a.songs[k] = track{Title: "Quiet Horizon", Artist: "Sample Artist", Length: time.Second}
	}
	a.songs["tg:42:10"] = track{Title: "Quiet Horizon", Artist: "Sample Artist"}
	return a
}
func waitHealth(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for a.healthJob != nil && time.Now().Before(deadline) {
		a.pollHealthScan()
		time.Sleep(5 * time.Millisecond)
	}
	if a.healthJob != nil {
		t.Fatal("health worker did not exit")
	}
}
func TestLibraryHealthUI26(t *testing.T) {
	assets.RegisterFonts()
	a := healthViewFixture(t)
	a.openSettings("Library")
	tt := ui.NewTester(a.view, 1520, 960)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("Library health")
	if a.page != libraryHealthPage || a.healthJob != nil {
		t.Fatal("health did not open on demand")
	}
	click("Scan local library")
	waitHealth(t, a)
	tt.Frame()
	if a.healthReport == nil || len(a.healthReport.Exact) != 1 || len(a.healthReport.Possible) != 1 || a.healthReport.Scanned != 3 {
		t.Fatal("incorrect local result", a.healthReport, a.healthMessage)
	}
	texts := strings.Join(tt.Texts(), " ")
	if !strings.Contains(texts, "Exact (1)") || !strings.Contains(texts, "Possible (1)") || !strings.Contains(texts, "2 separate files") {
		t.Fatal("missing summary", texts)
	}
	if d := os.Getenv("NADA_MILESTONE26"); d != "" {
		snapshot(t, tt, filepath.Join(d, "26-Library-Health-Dark.png"))
		a.Dark = false
		tt.Frame()
		snapshot(t, tt, filepath.Join(d, "26-Library-Health-Light.png"))
	}
	click("Possible (1)")
	if a.healthTab != "Possible" || len(a.healthRows) != 4 {
		t.Fatal("possible group missing", a.healthRows)
	}
	if d := os.Getenv("NADA_MILESTONE26"); d != "" {
		snapshot(t, tt, filepath.Join(d, "26-Library-Health-Possible.png"))
	}
	click("Review Quiet Horizon - alternate.wav")
	if a.detailKey == "" || a.player != nil {
		t.Fatal("review autoplayed or failed", a.detailKey)
	}
	a.invalidateHealth()
	if a.healthReport != nil || len(a.healthRows) != 0 {
		t.Fatal("stale health report retained")
	}
}
func TestLibraryHealthCancellation26(t *testing.T) {
	a := healthViewFixture(t)
	a.nav(libraryHealthPage)
	a.startHealthScan()
	job := a.healthJob
	if job == nil {
		t.Fatal("no job")
	}
	a.startHealthScan()
	if job != a.healthJob {
		t.Fatal("concurrent job started")
	}
	a.nav("Home")
	waitHealth(t, a)
	if a.healthReport != nil {
		t.Fatal("canceled result applied")
	}
	a.nav(libraryHealthPage)
	a.startHealthScan()
	a.invalidateHealth()
	waitHealth(t, a)
	if a.healthReport != nil || a.healthMessage != "Library changed. Scan again." {
		t.Fatal("stale generation applied", a.healthMessage)
	}
	a.startHealthScan()
	waitHealth(t, a)
	if a.healthReport == nil {
		t.Fatal("cannot rescan after cancellation", a.healthMessage)
	}
}
