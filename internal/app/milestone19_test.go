package app

import (
	"encoding/binary"
	"fmt"
	"github.com/egoist/mygo/ui"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func playlistFixture(t *testing.T) *app {
	t.Helper()
	a := fixture(1)
	a.paths = nil
	for i := range 65 {
		k := fmt.Sprintf("track-%03d", i)
		a.paths = append(a.paths, k)
		a.songs[k] = track{Title: fmt.Sprintf("Song %03d", 64-i), Artist: fmt.Sprintf("Artist %02d", i%9), Album: "Album", Length: time.Duration(i+1) * time.Second, Quality: quality("WAV", 192, 48000)}
	}
	a.Last = a.paths[0]
	a.Queue = slices.Clone(a.paths[:4])
	a.Lists[0].Name = "Evening playlist"
	a.Lists[0].Songs = slices.Clone(a.paths)
	files, _ := assets.Photos.ReadDir("sleeves")
	data, _ := assets.Photos.ReadFile("sleeves/" + files[0].Name())
	cover := filepath.Join(t.TempDir(), "cover.jpg")
	if err := os.WriteFile(cover, data, 0600); err != nil {
		t.Fatal(err)
	}
	a.Lists[0].Cover = cover
	a.nav("list:Evening playlist")
	return a
}
func click19(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; %v", label, err, tt.Texts())
	}
	tt.Frame()
}
func TestPlaylistScrollSortRename(t *testing.T) {
	assets.RegisterFonts()
	a := playlistFixture(t)
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	if tt.HasText("Find songs for this playlist") {
		t.Fatal("redundant copy")
	}
	search, ok := tt.Find("Search in playlist")
	if !ok {
		t.Fatal("search missing", tt.Texts())
	}
	title, ok := tt.Find("Playlist heading")
	if !ok {
		t.Fatal("heading missing")
	}
	more, _ := tt.Find("Playlist options")
	theme, _ := tt.Find("Theme")
	if more.Y != theme.Y {
		t.Fatal("menu not aligned", more, theme)
	}
	click19(t, tt, "Pencil")
	if !a.editing {
		t.Fatal("rename not active")
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Renamed evening")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.current() == nil || a.current().Name != "Renamed evening" {
		t.Fatal("rename", a.page, a.nameEdit, a.msg)
	}
	click19(t, tt, "Pencil")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Discard me")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.editing || a.current().Name != "Renamed evening" {
		t.Fatal("cancel rename")
	}
	tt.Scroll(search.X+90, search.Y+150, 0, 620)
	tt.Advance(time.Second)
	after, ok := tt.Find("Search in playlist")
	if !ok || after.Y >= search.Y-100 || after.Y > 35 {
		t.Fatalf("sticky search %v -> %v; heading %v; %v", search, after, title, tt.Texts())
	}
	tt.Scroll(after.X+100, after.Y+180, 0, 440)
	tt.Advance(time.Second)
	again, ok := tt.Find("Search in playlist")
	if !ok || again.Y != after.Y {
		t.Fatalf("sticky search moved %v to %v", after, again)
	}
	click19(t, tt, "Sort by Title")
	if a.sortBy != "Title" || a.reverse || a.visible()[0] != "track-064" {
		t.Fatal("ascending", a.sortBy, a.reverse, a.visible())
	}
	click19(t, tt, "Sort by Title")
	if !a.reverse || a.visible()[0] != "track-000" {
		t.Fatal("descending")
	}
	click19(t, tt, "Original order")
	if a.sortBy != "" || !slices.Equal(a.visible(), a.current().Songs) {
		t.Fatal("original order")
	}
	click19(t, tt, "Search in playlist")
	tt.Type("Song 019")
	tt.Advance(time.Second)
	if len(a.visible()) != 1 || a.visible()[0] != "track-045" {
		t.Fatal("search", a.visible())
	}
}
func TestTrackDetailsAndFloatingMenu(t *testing.T) {
	assets.RegisterFonts()
	a := fixture(1)
	a.nav("Library")
	a.CanvasMode = "Mist"
	a.Last = "one"
	a.Position = 17 * time.Second
	queue := slices.Clone(a.Queue)
	tt := ui.NewTester(a.view, 1440, 900)
	r, _ := tt.Find("Details two")
	click19(t, tt, "Details two")
	tt.Advance(time.Second)
	if a.panel != "Track details" || a.detailKey != "two" || a.Last != "one" || a.Position != 17*time.Second || !slices.Equal(queue, a.Queue) || a.player != nil {
		t.Fatalf("inspection modified playback: %s %s %s", a.panel, a.detailKey, a.Last)
	}
	if _, ok := tt.Find("Play selected track"); !ok {
		t.Fatal("no Play CTA")
	}
	a.show("")
	tt.Frame()
	tt.Advance(time.Second)
	r, _ = tt.Find("Details two")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	if _, ok := tt.Find("Play two"); !ok {
		t.Fatal("play hover absent")
	}
	btn, ok := tt.Find("More two")
	if !ok {
		t.Fatal("more absent")
	}
	before, _ := tt.Find("Details three")
	clickX, clickY := btn.X+9, btn.Y+9
	tt.ClickAt(clickX, clickY)
	tt.Frame()
	item, ok := tt.Find("Play next")
	if !ok {
		t.Fatalf("menu not open; pick=%q text=%v", a.pick, tt.Texts())
	}
	if item.Y < clickY-10 || item.Y > clickY+20 || item.X > clickX+20 || item.X < clickX-210 {
		t.Fatalf("menu not at cursor btn=%v click=%v,%v item=%v", btn, clickX, clickY, item)
	}
	after, _ := tt.Find("Details three")
	if before != after {
		t.Fatal("menu moved list", before, after)
	}
	click19(t, tt, "Play next")
	if a.pick != "" || a.Queue[1] != "two" {
		t.Fatal("queue action", a.pick, a.Queue)
	}
	click19(t, tt, "More three")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.pick != "" {
		t.Fatal("Escape failed")
	}
	click19(t, tt, "More three")
	tt.ClickAt(500, 80)
	tt.Frame()
	if a.pick != "" {
		t.Fatal("outside click failed")
	}
}
func TestSidebarMotion(t *testing.T) {
	a := fixture(1)
	tt := ui.NewTester(a.view, 1440, 900)
	before, _ := tt.Find("Navigation sidebar")
	click19(t, tt, "Sidebar")
	tt.Advance(80 * time.Millisecond)
	during, _ := tt.Find("Navigation sidebar")
	tt.Advance(250 * time.Millisecond)
	after, _ := tt.Find("Navigation sidebar")
	if before.W <= during.W || during.W <= after.W || after.W != 58 {
		t.Fatalf("transition %v %v %v", before, during, after)
	}
	click19(t, tt, "Sidebar")
	tt.Advance(time.Second)
	end, _ := tt.Find("Navigation sidebar")
	if end.W != before.W {
		t.Fatal("expand", end)
	}
}
func TestMilestone19Screens(t *testing.T) {
	dir := os.Getenv("NADA_MILESTONE19")
	if dir == "" {
		t.Skip()
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := playlistFixture(t)
		a.Dark = dark
		a.CanvasMode = "Lavender"
		tt := ui.NewTester(a.view, 1520, 960)
		mode := "Light"
		if dark {
			mode = "Dark"
		}
		snapshot(t, tt, filepath.Join(dir, "19-Playlist-"+mode+".png"))
		search, _ := tt.Find("Search in playlist")
		tt.Scroll(search.X+100, search.Y+130, 0, 650)
		tt.Advance(time.Second)
		snapshot(t, tt, filepath.Join(dir, "19-Sticky-"+mode+".png"))
		a.nav("Library")
		tt.Frame()
		click19(t, tt, "Details Song 064")
		tt.Advance(time.Second)
		snapshot(t, tt, filepath.Join(dir, "19-Details-"+mode+".png"))
		a.show("")
		tt.Frame()
		tt.Advance(time.Second)
		click19(t, tt, "More Song 064")
		snapshot(t, tt, filepath.Join(dir, "19-Menu-"+mode+".png"))
	}
}

// Silent PCM is a disposable test fixture, not a music asset.
func silentWAV19(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".wav")
	const bytes = 48000 * 2 * 2
	var b [44]byte
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], 36+bytes)
	copy(b[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:20], 16)
	binary.LittleEndian.PutUint16(b[20:22], 1)
	binary.LittleEndian.PutUint16(b[22:24], 1)
	binary.LittleEndian.PutUint32(b[24:28], 48000)
	binary.LittleEndian.PutUint32(b[28:32], 96000)
	binary.LittleEndian.PutUint16(b[32:34], 2)
	binary.LittleEndian.PutUint16(b[34:36], 16)
	copy(b[36:40], "data")
	binary.LittleEndian.PutUint32(b[40:44], bytes)
	if err := os.WriteFile(path, append(b[:], make([]byte, bytes)...), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestExplicitPlayback19(t *testing.T) {
	a := newApp("")
	defer a.close()
	first, second := silentWAV19(t, "First"), silentWAV19(t, "Second")
	a.paths = []string{first, second}
	for _, k := range a.paths {
		a.songs[k] = readTrack(k)
	}
	a.nav("Library")
	a.Repeat = true
	tt := ui.NewTester(a.view, 1440, 900)
	click19(t, tt, "Play First")
	if a.player == nil || a.Last != first {
		t.Fatal("direct Play", a.msg)
	}
	old := a.player
	old.Pause()
	click19(t, tt, "Details Second")
	tt.Advance(time.Second)
	if a.player != old || a.Last != first || a.player.Playing() {
		t.Fatal("inspection interrupted player")
	}
	click19(t, tt, "Play selected track")
	if a.player == nil || a.player == old || a.Last != second || a.panel != "Now playing" {
		t.Fatal("detail Play", a.msg, a.Last, a.panel)
	}
}
func TestEmptyPlaylist19(t *testing.T) {
	a := fixture(1)
	a.Lists[0].Songs = nil
	a.nav("list:Set 0")
	tt := ui.NewTester(a.view, 1280, 820)
	if tt.HasText("Find songs for this playlist") {
		t.Fatal("redundant empty copy")
	}
	if _, ok := tt.Find("Search your library"); !ok {
		t.Fatal("search missing", tt.Texts())
	}
	click19(t, tt, "Sort by Duration")
	if a.sortBy != "Duration" {
		t.Fatal("sort")
	}
	click19(t, tt, "+ Add")
	if len(a.current().Songs) != 1 || !a.adding {
		t.Fatal("add song", a.current().Songs)
	}
}
