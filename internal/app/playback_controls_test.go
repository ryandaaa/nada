package app

import (
	"math"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

func playbackTestPlayer(t *testing.T) *audio.Player {
	t.Helper()
	path := silentWAV19(t, "playback-controls")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	player, err := audio.OpenStream(f)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	t.Cleanup(player.Close)
	return player
}

func TestPlaybackControlParameters(t *testing.T) {
	p := playbackTestPlayer(t)
	p.SetVolume(.6)
	cfg := playbackSettings{PlaybackRate: 1.5, Balance: -.8}
	cfg.apply(p)
	if p.Speed() != 1.5 || !p.PreservesPitch() || p.Pan() != -.8 {
		t.Fatal("wrong live playback parameters", p.Speed(), p.PreservesPitch(), p.Pan())
	}
	cfg.PitchShift = true
	cfg.Balance = .9
	cfg.PlaybackRate = .75
	cfg.apply(p)
	if p.Speed() != .75 || p.PreservesPitch() || p.Pan() != .9 {
		t.Fatal("variable-pitch playback controls did not apply")
	}
	playbackSettings{}.apply(p)
	if p.Speed() != 1 || p.PreservesPitch() || p.Pan() != 0 || p.Volume() != .6 {
		t.Fatal("default settings should be neutral and leave volume alone")
	}
}

func TestPlaybackSettingsBounds(t *testing.T) {
	for _, v := range []float64{-1, 0, .49, 2.01, math.NaN(), math.Inf(1)} {
		if validPlaybackRate(v) || normalizePlaybackRate(v) != 1 {
			t.Fatal("invalid rate", v)
		}
	}
	for _, v := range []float64{.5, 1, 1.1, 2} {
		if !validPlaybackRate(v) || normalizePlaybackRate(v) != v {
			t.Fatal("valid rate rejected", v)
		}
	}
	if normalizeBalance(-9) != -1 || normalizeBalance(9) != 1 || normalizeBalance(math.NaN()) != 0 || normalizeBalance(math.Inf(1)) != 0 {
		t.Fatal("unsafe stereo pan")
	}
}

func TestPlaybackPreferencesNative(t *testing.T) {
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	a.player = playbackTestPlayer(t)
	a.player.SetVolume(.65)
	a.Position = 250 * time.Millisecond
	tt := ui.NewTester(func(c *ui.Context) {
		s := screen{
			app: a, c: c, ink: ui.Hex("#19202b"), paper: ui.Hex("#fafbfe"),
			bg: ui.Hex("#e1eaf5"), soft: ui.Hex("#edf0f6"), mut: ui.Hex("#657185"),
		}
		ui.Column(c).Fill().Padding(32).Gap(18).Background(s.paper).Children(s.playbackPreferences)
	}, 1100, 620)
	click19(t, tt, "1.5x")
	if a.PlaybackRate != 1.5 || a.player.Speed() != 1.5 || !a.player.PreservesPitch() {
		t.Fatal("live playback speed not applied")
	}
	click19(t, tt, "Pitch preserved")
	if !a.PitchShift || a.player.PreservesPitch() {
		t.Fatal("live pitch preference not applied")
	}
	r, ok := tt.Find("Stereo pan slider")
	if !ok {
		t.Fatal("stereo pan slider missing", tt.Texts())
	}
	tt.ClickAt(r.X+.17*r.W, r.Y+r.H/2)
	tt.Frame()
	if a.Balance >= -.1 || math.Abs(a.player.Pan()-a.Balance) > 1e-8 {
		t.Fatal("left pan not applied live", a.Balance, a.player.Pan())
	}
	persisted := newApp(a.dir)
	if persisted.PlaybackRate != 1.5 || !persisted.PitchShift || persisted.Balance != a.Balance {
		t.Fatal("settings failed to persist", persisted.playbackSettings)
	}
	click19(t, tt, "Center")
	if a.Balance != 0 || a.player.Pan() != 0 || a.player.Volume() != .65 {
		t.Fatal("center reset or volume changed")
	}
	click19(t, tt, "1x")
	if a.player.Speed() != 1 || a.player.PreservesPitch() {
		t.Fatal("normal playback not restored")
	}
}

// Render the actual Nada settings page, in both themes, not a mockup.
func TestPlaybackControlsScreens(t *testing.T) {
	dir := os.Getenv("NADA_PLAYBACK_SCREENS")
	if dir == "" {
		t.Skip("NADA_PLAYBACK_SCREENS is not set")
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := fixture(1)
		a.Dark = dark
		a.PlaybackRate = 1.25
		a.Balance = .42
		a.ReplayGainMode = "Track"
		a.nav("Settings")
		tt := ui.NewTester(a.view, 1520, 960)
		click19(t, tt, "Settings Playback")
		tt.Advance(time.Second)
		if _, ok := tt.Find("Stereo pan slider"); !ok {
			t.Fatal("playback controls not rendered", tt.Texts())
		}
		name := "Playback-Controls-Light.png"
		if dark {
			name = "Playback-Controls-Dark.png"
		}
		snapshot(t, tt, filepath.Join(dir, name))
	}
}
