package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const maxOnlineArtBytes = 16 << 20
const maxArtSearchBytes = 1 << 20

type artFetcher func(context.Context, string) []byte

// These fields belong to the app/main thread. Workers capture immutable
// contexts and generation numbers, never read mutable settings directly.
type onlineArtState struct {
	artContext    context.Context
	artCancel     context.CancelFunc
	sceneCancel   context.CancelFunc
	artGeneration uint64
	artStopped    bool
	artFetch      artFetcher   // injectable in tests; nil uses HTTPS transport
	artDispatch   func(func()) // injectable in tests; nil uses main dispatcher
}

func (a *app) onlineArtSession() (context.Context, uint64, artFetcher, func(func()), bool) {
	if a.NoOnlineArt || a.artStopped || a.dir == "" {
		return nil, 0, nil, nil, false
	}
	if a.artContext == nil {
		a.artContext, a.artCancel = context.WithCancel(context.Background())
		a.artGeneration++
	}
	fetch := a.artFetch
	if fetch == nil {
		fetch = getArtContext
	}
	dispatch := a.artDispatch
	if dispatch == nil {
		dispatch = mygo.RunOnMain
	}
	return a.artContext, a.artGeneration, fetch, dispatch, true
}
func (a *app) onlineArtCurrent(ctx context.Context, generation uint64) bool {
	return ctx != nil && ctx.Err() == nil && !a.NoOnlineArt && !a.artStopped && generation == a.artGeneration
}
func (a *app) cancelOnlineScene() {
	if a.sceneCancel != nil {
		a.sceneCancel()
		a.sceneCancel = nil
	}
}
func (a *app) stopOnlineArt() {
	a.cancelOnlineScene()
	if a.artCancel != nil {
		a.artCancel()
		a.artCancel = nil
	}
	a.artContext = nil
	a.artGeneration++
	a.artStopped = true
	a.remoteStock = [len(stockIDs)]ui.ImageSource{}
	a.remoteTint = [len(stockIDs)]ui.Color{}
	a.requested = [len(stockIDs)]bool{}
	// Never retain a remote scene in a previous-image crossfade after
	// the privacy setting has changed.
	a.sceneKey = ""
	a.scene, a.prior = nil, nil
	a.sceneFallback = false
}
func (a *app) setOnlineArt(enabled bool) {
	if !enabled {
		a.NoOnlineArt = true
		a.stopOnlineArt()
		a.refresh()
		return
	}
	if !a.NoOnlineArt && !a.artStopped {
		return
	}
	a.stopOnlineArt()
	a.NoOnlineArt = false
	a.artStopped = false
	a.refresh()
}

// Only internal deterministic filenames; never follow path traversal.
func artCacheName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name
}
func artCacheDir(dir string, create bool) (string, os.FileInfo, error) {
	if dir == "" {
		return "", nil, errors.New("no artwork cache directory")
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && create {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return "", nil, err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", nil, errors.New("unsafe artwork cache root")
	}
	path := filepath.Join(dir, "scenes")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && create {
		if err = os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", nil, err
		}
		st, err = os.Lstat(path)
	}
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", nil, errors.New("unsafe artwork cache directory")
	}
	return path, st, nil
}
func readArtCache(ctx context.Context, dir, name string) []byte {
	if ctx.Err() != nil || !artCacheName(name) {
		return nil
	}
	parent, _, err := artCacheDir(dir, false)
	if err != nil {
		return nil
	}
	path := filepath.Join(parent, name)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxOnlineArtBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(st, actual) || actual.Size() > maxOnlineArtBytes {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, maxOnlineArtBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxOnlineArtBytes || ctx.Err() != nil {
		return nil
	}
	return b
}
func writeArtCache(ctx context.Context, dir, name string, data []byte) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !artCacheName(name) || len(data) == 0 || len(data) > maxOnlineArtBytes {
		return errors.New("invalid artwork cache data")
	}
	parent, initial, err := artCacheDir(dir, true)
	if err != nil {
		return err
	}
	path := filepath.Join(parent, name)
	safeTarget := func() bool {
		st, e := os.Lstat(path)
		return errors.Is(e, os.ErrNotExist) || e == nil && st.Mode().IsRegular()
	}
	if !safeTarget() {
		return errors.New("unsafe artwork cache file")
	}
	f, err := os.CreateTemp(parent, "art-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	_, current, err := artCacheDir(dir, false)
	if err != nil || !os.SameFile(initial, current) || !safeTarget() {
		return errors.New("artwork cache changed")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	return stateDirectorySync(parent)
}

func fetchOnlineArt(ctx context.Context, fetch artFetcher, address string) []byte {
	if ctx.Err() != nil || fetch == nil {
		return nil
	}
	b := fetch(ctx, address)
	if ctx.Err() != nil || len(b) > maxOnlineArtBytes {
		return nil
	}
	return b
}
