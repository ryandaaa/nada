package app

import (
	"nada/internal/assets"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrackDoubleClickPlays44(t *testing.T) {
	assets.RegisterFonts()
	a, keys := gaplessAppFixture(t, 80000, 80000)
	a.GaplessEnabled = false
	a.nav("Library")
	label := "Details " + a.songs[keys[0]].Title
	tt := ui.NewTester(a.view, 1520, 960)
	r, ok := tt.Find(label)
	if !ok {
		t.Fatal(label, tt.Texts())
	}
	// Use the title's left edge, which remains under the cursor even
	// when the first click brings in the right detail drawer.
	x, y := r.X+12, r.Y+r.H/2
	tt.ClickAt(x, y)
	if a.player != nil || a.detailKey != keys[0] || a.panel != "Track details" {
		t.Fatal("single click should inspect only", a.panel, a.detailKey)
	}
	tt.Advance(80 * time.Millisecond)
	tt.ClickAt(x, y)
	if a.player == nil || a.Last != keys[0] {
		t.Fatal("double-click did not start playback", a.msg, a.Last)
	}
	if len(a.Queue) != 2 {
		t.Fatal("did not use visible collection", a.Queue)
	}
}
func TestTrackDoubleClickModifierDoesNotPlay44(t *testing.T) {
	assets.RegisterFonts()
	a, keys := gaplessAppFixture(t, 80000, 80000)
	a.GaplessEnabled = false
	a.nav("Library")
	tt := ui.NewTester(a.view, 1280, 820)
	label := "Details " + a.songs[keys[0]].Title
	if err := tt.ClickWith(ui.Ctrl, label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(80 * time.Millisecond)
	if err := tt.ClickWith(ui.Ctrl, label); err != nil {
		t.Fatal(err)
	}
	if a.player != nil {
		t.Fatal("modifier double-click started audio")
	}
}
