package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func privateArtFixture(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 16), uint8(y * 16), 90, 255})
		}
	}
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestOnlineArtCancellationStopsFallbacks(t *testing.T) {
	data := privateArtFixture(t)
	for _, cancelAt := range []int{1, 2, 3} {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		fetch := func(c context.Context, address string) []byte {
			calls++
			if c.Err() != nil {
				t.Fatal("fetch invoked after cancellation")
			}
			if calls == cancelAt {
				cancel()
			}
			switch calls {
			case 1:
				if !strings.HasPrefix(address, "https://itunes.apple.com/search?") {
					t.Fatal(address)
				}
				return []byte(`{"results":[{"trackName":"Test","artistName":"Fixture","artworkUrl100":"https://is1-ssl.mzstatic.com/image/100x100bb.jpg"}]}`)
			case 2:
				if !strings.Contains(address, "mzstatic.com") {
					t.Fatal(address)
				}
				return data // deliberately small, would otherwise trigger fallback
			case 3:
				if !strings.HasPrefix(address, "https://picsum.photos/seed/") {
					t.Fatal(address)
				}
				return data
			default:
				t.Fatal("extra fetch")
			}
			return nil
		}
		src := backdropContext(ctx, track{Title: "Test", Artist: "Fixture"}, dir, fetch)
		cancel()
		if src != nil || calls != cancelAt {
			t.Fatal("canceled result or followup request", cancelAt, calls, src)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "scenes", "*")); len(files) != 0 {
			t.Fatal("canceled session cached artwork", files)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if src := backdropContext(ctx, track{}, t.TempDir(), func(context.Context, string) []byte { t.Fatal("pre-canceled fetch"); return nil }); src != nil {
		t.Fatal("pre-canceled backdrop")
	}
}
func TestOnlineArtGenerationRejectsQueuedSleeve(t *testing.T) {
	a := newApp(t.TempDir())
	data := privateArtFixture(t)
	dispatch := make(chan func(), 4)
	fetches := make(chan context.Context, 4)
	a.artFetch = func(ctx context.Context, address string) []byte {
		fetches <- ctx
		if !strings.HasPrefix(address, "https://picsum.photos/id/") {
			return nil
		}
		return data
	}
	a.artDispatch = func(fn func()) { dispatch <- fn }
	song := track{Title: "fixture"}
	index := slot(song)
	a.setOnlineArt(false)
	a.sleeve(song, true)
	if a.requested[index] || len(fetches) != 0 {
		t.Fatal("Local only requested network")
	}
	a.setOnlineArt(true)
	a.sleeve(song, true)
	job := waitArtCallback(t, dispatch)
	ctx := <-fetches
	a.setOnlineArt(false)
	if ctx.Err() == nil {
		t.Fatal("Local only did not cancel")
	}
	job()
	if a.remoteStock[index] != nil || a.requested[index] || a.scene != nil || a.prior != nil {
		t.Fatal("stale remote data survived opt-out")
	}
	// Re-enable can load a cached image, but stale older callbacks may not
	// overwrite the new generation. It does not need a second HTTP request.
	a.setOnlineArt(true)
	a.sleeve(song, true)
	current := waitArtCallback(t, dispatch)
	current()
	if a.remoteStock[index] == nil {
		t.Fatal("opted-in generation did not publish")
	}
	a.stopOnlineArt()
	a.sleeve(song, true)
	if a.remoteStock[index] != nil || a.requested[index] || !a.artStopped {
		t.Fatal("shutdown allowed new jobs")
	}
}
func waitArtCallback(t *testing.T, ch <-chan func()) func() {
	t.Helper()
	select {
	case f := <-ch:
		return f
	case <-time.After(3 * time.Second):
		t.Fatal("art callback not queued")
		return nil
	}
}
func TestOnlineArtSceneRejectsOldSameTrack(t *testing.T) {
	a := newApp(t.TempDir())
	a.immersive = true
	a.songs["a"] = track{Title: "A"}
	a.songs["b"] = track{Title: "B"}
	data := privateArtFixture(t)
	dispatch := make(chan func(), 4)
	a.artFetch = func(ctx context.Context, address string) []byte { return data }
	a.artDispatch = func(fn func()) { dispatch <- fn }
	a.setOnlineArt(true)
	s := screen{app: a}
	a.Last = "a"
	s.loadScene()
	old := waitArtCallback(t, dispatch)
	a.Last = "b"
	s.loadScene()
	middle := waitArtCallback(t, dispatch)
	a.Last = "a"
	s.loadScene()
	latest := waitArtCallback(t, dispatch)
	fallback := a.scene
	old()
	middle()
	if a.scene != fallback || !a.sceneFallback {
		t.Fatal("old scene appeared again")
	}
	latest()
	if a.scene == nil || a.sceneFallback {
		t.Fatal("current scene not accepted")
	}
	a.setOnlineArt(false)
	if a.scene != nil || a.prior != nil {
		t.Fatal("opt-out retained remote scene")
	}
}
func TestOnlineArtCacheRegularPrivateBounded(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	data := privateArtFixture(t)
	if e := writeArtCache(ctx, dir, "sample.png", data); e != nil {
		t.Fatal(e)
	}
	if got := readArtCache(ctx, dir, "sample.png"); !bytes.Equal(got, data) {
		t.Fatal("cache bytes mismatch")
	}
	st, e := os.Stat(filepath.Join(dir, "scenes", "sample.png"))
	if e != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		t.Fatal("cache not private", st, e)
	}
	if e := writeArtCache(ctx, dir, "../escape", data); e == nil {
		t.Fatal("traversal accepted")
	}
	huge := filepath.Join(dir, "scenes", "huge")
	f, e := os.Create(huge)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(maxOnlineArtBytes + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if got := readArtCache(ctx, dir, "huge"); got != nil {
		t.Fatal("oversized file read")
	}
	target := filepath.Join(dir, "untouched")
	if e = os.WriteFile(target, data, 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "scenes", "link")
	if e = os.Symlink(target, link); e == nil {
		if b := readArtCache(ctx, dir, "link"); b != nil {
			t.Fatal("symlink read")
		}
		if e = writeArtCache(ctx, dir, "link", []byte("replacement")); e == nil {
			t.Fatal("symlink write")
		}
		if b, _ := os.ReadFile(target); !bytes.Equal(b, data) {
			t.Fatal("symlink target overwritten")
		}
	}
	other := t.TempDir()
	if e = os.Symlink(filepath.Join(dir, "scenes"), filepath.Join(other, "scenes")); e == nil {
		if b := readArtCache(ctx, other, "sample.png"); b != nil {
			t.Fatal("symlink directory read")
		}
		if e = writeArtCache(ctx, other, "new", data); e == nil {
			t.Fatal("symlink directory write")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e := writeArtCache(canceled, dir, "canceled", data); e == nil {
		t.Fatal("canceled cache write")
	}
	if b := readArtCache(canceled, dir, "sample.png"); b != nil {
		t.Fatal("canceled cache read")
	}
}
func TestOnlineArtURLPolicy(t *testing.T) {
	for _, address := range []string{"https://itunes.apple.com/search", "https://is1-ssl.mzstatic.com/image/a.jpg", "https://picsum.photos/id/1/800/800", "https://fastly.picsum.photos/id/1"} {
		u, _ := url.Parse(address)
		if !allowedArtURL(u) {
			t.Fatal("valid URL blocked", address)
		}
	}
	for _, address := range []string{"http://picsum.photos/id", "https://picsum.photos:8443/a", "https://user@picsum.photos/a", "https://picsum.photos.evil.example/a", "https://evil-mzstatic.com/a", "https://127.0.0.1/a", "file:///tmp/image"} {
		u, _ := url.Parse(address)
		if allowedArtURL(u) {
			t.Fatal("unsafe URL admitted", address)
		}
	}
}
