package app

import (
	"time"
)

func (a *app) cancelTelegramPlayback() {
	a.pendingPlayback = nil
	if !a.tg.downloadOnly {
		a.cancelTelegramTransfer()
	}
}
func (a *app) cancelTelegramTransfer() {
	a.pendingPlayback = nil
	t := &a.tg
	id := t.playFileID
	downloading := t.want != "" && t.want == t.playKey && validTGFileID(id)
	a.resetTelegramTransfer()
	if downloading && t.client != nil {
		t.client.request("cancelDownloadFile", t.syncExtra("cancel"), object{"file_id": id, "only_if_pending": false})
	}
}

// A user signing out or disconnecting must not trigger another metadata
// page when an already-sent request finishes. The stale tagged response
// will be consumed without changing the catalog or sending more requests.
func (a *app) cancelTelegramSync() {
	a.cancelTelegramExport()
	a.cancelCacheRemoval()
	a.cancelTelegramCacheReview()
	a.stopTelegramAutoWatch()
	t := &a.tg
	t.autoRunning = false
	t.autoNext = time.Time{}
	t.syncJob, t.syncQueue = nil, nil
	t.accountExtra, t.addExtra, t.addLabel, t.addID = "", "", "", 0
}
