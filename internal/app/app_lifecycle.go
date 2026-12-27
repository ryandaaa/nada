package app

func newApp(dir string) *app {
	a := &app{dir: dir, page: "Home", songs: map[string]track{}}
	a.Volume = .72
	a.NoOnlineArt = true
	a.settings, a.stateStore = loadStateStore(dir, a.settings)
	a.normalizeLibraryRootSettings()
	if a.GaplessEnabled {
		a.CrossfadeSeconds = 0
	}
	if a.stateStore.warning != "" {
		a.msg = a.stateStore.warning
	}

	if a.Likes == nil {
		a.Likes = map[string]bool{}
	}
	a.queueEmpty = a.QueueCleared
	a.syncShuffleOrder()
	return a
}
func (a *app) save() {
	a.prepareFullStateSave()
	if a.dir == "" {
		return
	}
	if w := a.ensureStateWriter(); w != nil {
		a.stateWriterLast, a.stateWriterLastKnown = a.Last, true
		a.noteStateWrite(w.submitFull(a.settings))
		return
	}
	a.saveFullDirect()
}
func (a *app) saveTransport() {
	if a.dir == "" {
		return
	}
	if a.player != nil {
		a.syncGapless()
		a.Position = a.trackPosition()
	}
	if w := a.ensureStateWriter(); w != nil {
		if !a.stateWriterLastKnown || a.stateWriterLast != a.Last {
			// New identities need a full generation before applying
			// relative transport checkpoints.
			cached := a.cached
			a.save()
			a.cached = cached
			return
		}
		a.noteStateWrite(w.submitTransport(a.Last, a.Position, a.Volume))
		return
	}
	if !a.stateStore.transportReady(a.Last) {
		cached := a.cached
		a.save()
		a.cached = cached
		return
	}
	if err := a.stateStore.saveTransport(a.dir, a.Last, a.Position, a.Volume); err != nil {
		a.msg = err.Error()
		a.stateWriteError = a.msg
	} else {
		a.stateWriteError = ""
	}
}
