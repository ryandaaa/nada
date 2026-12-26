package main

// The native UI owns settings. A separate writer owns only deep snapshots
// and the stateStore value. Rollback-critical user actions explicitly await
// a barrier; ordinary playback/queue/theme changes never wait for disk.
type appStateWriter struct {
	writer                                 *stateWriter
	stateWriteRequested, stateWriteApplied uint64
	stateWriterLast                        string
	stateWriterLastKnown                   bool
	stateWriteError                        string
}

func (a *app) ensureStateWriter() *stateWriter {
	if a.writer == nil && a.win != nil && a.dir != "" {
		a.writer = newStateWriter(a.dir, a.stateStore)
		if a.stateStore.transportReady(a.Last) {
			a.stateWriterLast, a.stateWriterLastKnown = a.Last, true
		}
	}
	return a.writer
}
func (a *app) noteStateWrite(seq uint64) {
	if seq == 0 {
		a.stateWriteError = "Settings writer is closed."
		a.msg = a.stateWriteError
		return
	}
	a.stateWriteRequested = max(a.stateWriteRequested, seq)
}
func (a *app) applyStateWrite(r stateWriterResult) {
	if r.seq <= a.stateWriteApplied {
		return
	}
	a.stateWriteApplied = r.seq
	a.stateStore = r.store
	if r.err != nil {
		a.stateWriteError = r.err.Error()
		a.msg = a.stateWriteError
	} else {
		a.stateWriteError = ""
	}
}
func (a *app) pollStateWrites() {
	if a.writer == nil {
		return
	}
	if r, ok := a.writer.poll(); ok {
		a.applyStateWrite(r)
	}
}
func (a *app) stateWritesPending() bool {
	return a.writer != nil && (a.stateWriteRequested > a.stateWriteApplied || a.writer.busy())
}
func (a *app) prepareFullStateSave() {
	a.cached = false
	a.overviewMatchValid = false
	a.QueueCleared = a.queueEmpty
	if a.player != nil {
		a.syncGapless()
		a.Position = a.trackPosition()
	}
}

func (a *app) saveFullDirect() {
	if err := a.stateStore.save(a.dir, a.settings); err != nil {
		a.msg = err.Error()
		a.stateWriteError = a.msg
	} else {
		a.stateWriteError = ""
	}
}

func (a *app) saveSync() {
	a.prepareFullStateSave()
	if a.dir == "" {
		return
	}
	if w := a.ensureStateWriter(); w != nil {
		a.stateWriterLast, a.stateWriterLastKnown = a.Last, true
		r := w.saveSync(a.settings)
		a.noteStateWrite(r.seq)
		a.applyStateWrite(r)
		// A closed writer can return its prior sequence with a new error.
		if r.err != nil {
			a.msg = r.err.Error()
			a.stateWriteError = a.msg
		}
		return
	}
	a.saveFullDirect()
}

func (a *app) finishStateWrites() {
	a.saveSync()
	if a.writer != nil {
		a.applyStateWrite(a.writer.close())
		a.writer = nil
	}
}
