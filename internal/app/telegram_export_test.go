package app

import (
	"bytes"
	"context"
	"errors"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func cachedTelegramExportFixture(t *testing.T) (*app, *syntheticTG, string, string) {
	t.Helper()
	a, f, key, other := tgTransferFixture(t)
	a.downloadTelegramOffline(key)
	a.handleTelegramSync(tgCompleteFixture(t, a, f, key, 7))
	if a.telegramCachedPath(key) == "" {
		t.Fatal("fixture cache unavailable")
	}
	t.Cleanup(a.stopTelegramExport)
	return a, f, key, other
}
func waitTelegramExportStage(t *testing.T, j *telegramExportJob) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for len(j.result) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(j.result) == 0 {
		t.Fatal("copy worker did not stage")
	}
}
func finishTelegramExportTest(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for a.telegramExportJob != nil && time.Now().Before(deadline) {
		a.pollTelegramExport()
		time.Sleep(time.Millisecond)
	}
	if a.telegramExportJob != nil {
		t.Fatal("copy worker did not finish")
	}
}
func assertNoTelegramExportTemp(t *testing.T, dir string) {
	t.Helper()
	files, e := filepath.Glob(filepath.Join(dir, ".nada-copy-*.part"))
	if e != nil || len(files) != 0 {
		t.Fatal("staged data leaked", files, e)
	}
}

func TestTelegramExportExactBytesNoNetworkOrPlayback(t *testing.T) {
	a, f, key, _ := cachedTelegramExportFixture(t)
	// Existing local playback continues; exporting must not alter the
	// player's identity, transport, library or queue.
	local := silentWAV19(t, "Current silent fixture")
	a.paths = append(a.paths, local)
	a.songs[local] = readTrack(local)
	if !a.playCollection([]string{local}, local) {
		t.Fatal(a.msg)
	}
	player := a.player
	paths, queue := slices.Clone(a.paths), slices.Clone(a.Queue)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	want, e := os.ReadFile(src.path)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy"))
	if e != nil || filepath.Ext(target.path) != ".wav" {
		t.Fatal(target, e)
	}
	requests := len(f.requests)
	if !a.beginTelegramExport(src, a.tg.client, target) {
		t.Fatal(a.msg)
	}
	finishTelegramExportTest(t, a)
	got, e := os.ReadFile(target.path)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatal("copy not exact", len(got), len(want), e, a.msg)
	}
	if st, e := os.Stat(target.path); e != nil || runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		t.Fatal("copy not private", st, e)
	}
	if len(f.requests) != requests || a.player != player || a.Last != local || !slices.Equal(a.paths, paths) || !slices.Equal(a.Queue, queue) {
		t.Fatal("copy used network or changed playback/library")
	}
	if a.telegramCachedPath(key) == "" {
		t.Fatal("source cache removed")
	}
	assertNoTelegramExportTemp(t, dir)
	a.disconnect()
	if got, e := os.ReadFile(target.path); e != nil || !bytes.Equal(got, want) {
		t.Fatal("local copy did not survive sign-out")
	}
}

func TestTelegramExportRejectsAliasesIncompleteAndWrongFormat(t *testing.T) {
	a, _, key, other := cachedTelegramExportFixture(t)
	if _, e := a.captureTelegramExport(other); e == nil {
		t.Fatal("uncached track admitted")
	}
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := telegramExportTarget(src, src.path); e == nil {
		t.Fatal("source alias admitted")
	}
	destDir := t.TempDir()
	if _, e := telegramExportTarget(src, filepath.Join(destDir, "copy.mp3")); e == nil {
		t.Fatal("incorrect extension admitted")
	}
	alias := filepath.Join(destDir, "alias.wav")
	if e := os.Link(src.path, alias); e == nil {
		if _, e := telegramExportTarget(src, alias); !errors.Is(e, errTelegramCopyExists) {
			t.Fatal("hardlink alias admitted", e)
		}
	}
	sym := filepath.Join(destDir, "symlink.wav")
	if e := os.Symlink(src.path, sym); e == nil {
		if _, e := telegramExportTarget(src, sym); !errors.Is(e, errTelegramCopyExists) {
			t.Fatal("symlink destination admitted", e)
		}
	}
	parent := filepath.Join(destDir, "cache-alias")
	if e := os.Symlink(filepath.Dir(src.path), parent); e == nil {
		if _, e := telegramExportTarget(src, filepath.Join(parent, "new.wav")); e == nil {
			t.Fatal("destination parent alias into private cache admitted")
		}
	}
	r := a.tg.catalog.Records[key]
	old := r
	r.CacheSize--
	a.tg.catalog.Records[key] = r
	if _, e := a.captureTelegramExport(key); e == nil {
		t.Fatal("incomplete size admitted")
	}
	r = old
	r.Track.Quality[0] = "MP3"
	a.tg.catalog.Records[key] = r
	if _, e := a.captureTelegramExport(key); !errors.Is(e, errTelegramCopyFormat) {
		t.Fatal("metadata/ext mismatch admitted", e)
	}
	r = old
	r.CacheRel = "../../outside.wav"
	a.tg.catalog.Records[key] = r
	if _, e := a.captureTelegramExport(key); e == nil {
		t.Fatal("cache traversal admitted")
	}
	a.tg.catalog.Records[key] = old
	a.tg.catalog.Account = 99
	if _, e := a.captureTelegramExport(key); e == nil {
		t.Fatal("foreign catalog admitted")
	}
	a.tg.catalog.Account = a.tg.accountID
	a.tg.state = "Closing"
	if _, e := a.captureTelegramExport(key); e == nil {
		t.Fatal("unverified closing account admitted")
	}
	a.tg.state = "Ready"
	// A catalog identity can pass size/mtime yet still have an invalid
	// audio header. The worker must refuse to disguise it as WAV.
	if e := os.WriteFile(src.path, []byte("not an audio file"), 0600); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(src.path)
	if e != nil {
		t.Fatal(e)
	}
	r = old
	r.Size = st.Size()
	r.CacheSize = st.Size()
	r.CacheModified = st.ModTime().UnixNano()
	a.tg.catalog.Records[key] = r
	src, e = a.captureTelegramExport(key)
	if e != nil {
		t.Fatal("expected metadata candidate", e)
	}
	target, e := telegramExportTarget(src, filepath.Join(destDir, "invalid.wav"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e := stageTelegramExport(context.Background(), src, target); !errors.Is(e, errTelegramCopyFormat) {
		t.Fatal("invalid magic admitted", e)
	}
	assertNoTelegramExportTemp(t, destDir)
}
func TestTelegramExportNoClobberAtCommit(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	if !a.beginTelegramExport(src, a.tg.client, target) {
		t.Fatal(a.msg)
	}
	waitTelegramExportStage(t, a.telegramExportJob)
	sentinel := []byte("unrelated existing destination")
	if e = os.WriteFile(target.path, sentinel, 0600); e != nil {
		t.Fatal(e)
	}
	finishTelegramExportTest(t, a)
	if got, e := os.ReadFile(target.path); e != nil || !bytes.Equal(got, sentinel) {
		t.Fatal("existing destination overwritten", got, e)
	}
	if a.msg != errTelegramCopyExists.Error() {
		t.Fatal("no-clobber failure not reported", a.msg)
	}
	assertNoTelegramExportTemp(t, dir)
}
func TestTelegramExportAccountSwitchCancelsStagedData(t *testing.T) {
	a, f, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	requests := len(f.requests)
	if !a.beginTelegramExport(src, a.tg.client, target) {
		t.Fatal(a.msg)
	}
	waitTelegramExportStage(t, a.telegramExportJob)
	// Even if a caller forgot the cancellation hook, the app-thread
	// publication must compare the current account/catalog identity.
	a.tg.accountID = 43
	a.tg.catalog.Account = 43
	finishTelegramExportTest(t, a)
	if _, e = os.Lstat(target.path); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("staged account audio published after switch")
	}
	if len(f.requests) != requests {
		t.Fatal("copy invoked TDLib")
	}
	assertNoTelegramExportTemp(t, dir)
}
func TestTelegramExportSourceChangedOrShutdownDiscardsStage(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		a, _, key, _ := cachedTelegramExportFixture(t)
		src, e := a.captureTelegramExport(key)
		if e != nil {
			t.Fatal(e)
		}
		dir := t.TempDir()
		target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
		if e != nil {
			t.Fatal(e)
		}
		if !a.beginTelegramExport(src, a.tg.client, target) {
			t.Fatal(a.msg)
		}
		waitTelegramExportStage(t, a.telegramExportJob)
		if shutdown {
			a.stopTelegramExport()
		} else {
			f, e := os.OpenFile(src.path, os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			_, e = f.Write([]byte{0})
			f.Close()
			if e != nil {
				t.Fatal(e)
			}
			finishTelegramExportTest(t, a)
		}
		if _, e = os.Lstat(target.path); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("canceled copy published", shutdown, e)
		}
		assertNoTelegramExportTemp(t, dir)
	}
}
func TestTelegramExportMenuOnlyCached(t *testing.T) {
	assets.RegisterFonts()
	a, _, key, other := cachedTelegramExportFixture(t)
	a.nav("Library")
	tt := ui.NewTester(a.view, 1520, 960)
	tt.Advance(time.Second)
	click19(t, tt, "More "+a.songs[key].Title)
	if _, ok := tt.Find("Save local copy"); !ok {
		t.Fatal("cached action absent", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	click19(t, tt, "More "+a.songs[other].Title)
	if _, ok := tt.Find("Save local copy"); ok {
		t.Fatal("uncached action visible")
	}
}

func TestTelegramExportBoundedAndPreCanceled(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	target, e := telegramExportTarget(src, filepath.Join(dir, "canceled.wav"))
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := stageTelegramExport(ctx, src, target); !errors.Is(e, context.Canceled) {
		t.Fatal("pre-canceled job accepted", e)
	}
	assertNoTelegramExportTemp(t, dir)
	// A sparse fixture represents an oversized cache without allocating its
	// bytes or reading any unrelated file. Capture must fail before copying.
	f, e := os.OpenFile(src.path, os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(maxTelegramCopyBytes + 1); e != nil {
		f.Close()
		t.Fatal(e)
	}
	f.Close()
	st, e := os.Stat(src.path)
	if e != nil {
		t.Fatal(e)
	}
	r := a.tg.catalog.Records[key]
	r.CacheSize = st.Size()
	r.Size = st.Size()
	r.CacheModified = st.ModTime().UnixNano()
	a.tg.catalog.Records[key] = r
	if _, e := a.captureTelegramExport(key); e == nil {
		t.Fatal("oversized cache accepted")
	}
}

func TestTelegramExportMovedParentRootedCleanup(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	base := t.TempDir()
	dir := filepath.Join(base, "selected")
	moved := filepath.Join(base, "renamed")
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	stage, e := stageTelegramExport(context.Background(), src, target)
	if e != nil {
		t.Fatal(e)
	}
	defer removeTelegramExportOwned(stage)
	if e = os.Rename(dir, moved); e != nil {
		t.Skipf("filesystem prevents directory rename while rooted: %v", e)
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	// A malicious or coincidental replacement with the same random name
	// must never be removed; cleanup belongs to the original held inode.
	sentinel := []byte("unrelated replacement file")
	if e = os.WriteFile(filepath.Join(dir, stage.temp), sentinel, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := commitTelegramExport(context.Background(), stage, src.record.CacheSize); e == nil {
		t.Fatal("published into replaced destination path")
	}
	removeTelegramExportOwned(stage)
	if _, e = os.Lstat(filepath.Join(moved, stage.temp)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("private staged bytes leaked in renamed parent", e)
	}
	if got, e := os.ReadFile(filepath.Join(dir, stage.temp)); e != nil || !bytes.Equal(got, sentinel) {
		t.Fatal("unrelated replacement was touched", got, e)
	}
	for _, p := range []string{filepath.Join(dir, "copy.wav"), filepath.Join(moved, "copy.wav")} {
		if _, e = os.Lstat(p); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("unexpected published file", p, e)
		}
	}
}

func TestTelegramExportMovedParentCanceledJobCleansRoot(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	base := t.TempDir()
	dir := filepath.Join(base, "selected")
	moved := filepath.Join(base, "renamed")
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	if !a.beginTelegramExport(src, a.tg.client, target) {
		t.Fatal(a.msg)
	}
	waitTelegramExportStage(t, a.telegramExportJob)
	if e = os.Rename(dir, moved); e != nil {
		t.Skipf("filesystem prevents directory rename while rooted: %v", e)
	}
	if e = os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	a.cancelTelegramExport()
	finishTelegramExportTest(t, a)
	assertNoTelegramExportTemp(t, moved)
	assertNoTelegramExportTemp(t, dir)
	if _, e = os.Lstat(filepath.Join(moved, "copy.wav")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("cancel published copy", e)
	}
}

func TestTelegramExportShutdownWaitBounded(t *testing.T) {
	a := newApp("")
	ctx, cancel := context.WithCancel(context.Background())
	a.telegramExportJob = &telegramExportJob{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	start := time.Now()
	a.stopTelegramExport()
	elapsed := time.Since(start)
	if elapsed < telegramCopyShutdownWait || elapsed > telegramCopyShutdownWait+3*time.Second {
		t.Fatal("shutdown wait not bounded", elapsed)
	}
	if ctx.Err() == nil || a.telegramExportJob != nil {
		t.Fatal("stuck job not canceled/detached")
	}
}

// Portable CI success test: the mocked account provides an existing
// silent WAV. No Player is created or started, no real TDLib call occurs.
func TestTelegramExportExactBytesNoPlaybackDevice(t *testing.T) {
	a, f, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	want, e := os.ReadFile(src.path)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	target, e := telegramExportTarget(src, filepath.Join(dir, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	requests := len(f.requests)
	if !a.beginTelegramExport(src, a.tg.client, target) {
		t.Fatal(a.msg)
	}
	finishTelegramExportTest(t, a)
	got, e := os.ReadFile(target.path)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatal("rooted exact copy", len(got), len(want), e, a.msg)
	}
	if len(f.requests) != requests || a.player != nil || a.Last != "" {
		t.Fatal("export performed request or playback")
	}
	assertNoTelegramExportTemp(t, dir)
}

func TestTelegramExportCapturedSourceIdentityRejectsSameMetadataReplacement(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(src.path)
	if e != nil {
		t.Fatal(e)
	}
	originalTime := src.info.ModTime()
	old := src.path + ".old"
	if e = os.Rename(src.path, old); e != nil {
		t.Skipf("filesystem refused source rename: %v", e)
	}
	if e = os.WriteFile(src.path, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(src.path, originalTime, originalTime); e != nil {
		t.Fatal(e)
	}
	// The previous catalog's exact size and mtime still match. A
	// path-based lazy identity could wrongly accept this replacement.
	if cachedTGRecordPath(a.dir, src.record) != src.path {
		t.Skip("filesystem cannot reproduce cached timestamp exactly")
	}
	current, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	if sameTelegramExportSource(src, current) || telegramExportSourceValid(src) {
		t.Fatal("captured identity followed replaced path")
	}
	target, e := telegramExportTarget(src, filepath.Join(t.TempDir(), "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e := stageTelegramExport(context.Background(), src, target); !errors.Is(e, errTelegramCopyCache) {
		t.Fatal("stale source staged", e)
	}
	assertNoTelegramExportTemp(t, target.parent)
}

func TestTelegramExportCapturedParentIdentityRejectsReplacementBeforeStage(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	base := t.TempDir()
	parent := filepath.Join(base, "selected")
	moved := filepath.Join(base, "original")
	if e = os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	target, e := telegramExportTarget(src, filepath.Join(parent, "copy.wav"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(parent, moved); e != nil {
		t.Skipf("filesystem refused parent rename: %v", e)
	}
	if e = os.Mkdir(parent, 0700); e != nil {
		t.Fatal(e)
	}
	if telegramExportParentValid(target) {
		t.Fatal("captured parent identity followed replacement")
	}
	if _, e := stageTelegramExport(context.Background(), src, target); !errors.Is(e, errTelegramCopyFolder) {
		t.Fatal("copy staged in replacement directory", e)
	}
	assertNoTelegramExportTemp(t, parent)
	assertNoTelegramExportTemp(t, moved)
}
func TestTelegramExportCapturedCacheRootRejectsSameFileAlias(t *testing.T) {
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	base := filepath.Join(a.dir, "telegram", "cache")
	moved := base + ".old"
	if e = os.Rename(base, moved); e != nil {
		t.Skipf("filesystem refused cache rename: %v", e)
	}
	if e = os.MkdirAll(filepath.Dir(src.path), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Link(filepath.Join(moved, src.record.CacheRel), src.path); e != nil {
		t.Skipf("filesystem does not support hardlinks: %v", e)
	}
	current, e := a.captureTelegramExport(key)
	if e != nil {
		t.Fatal(e)
	}
	if !os.SameFile(current.info, src.info) {
		t.Fatal("fixture is not same inode")
	}
	if os.SameFile(current.cacheInfo, src.cacheInfo) || sameTelegramExportSource(src, current) || telegramExportSourceValid(src) {
		t.Fatal("captured cache-root identity followed replacement")
	}
}
