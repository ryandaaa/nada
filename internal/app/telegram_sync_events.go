package app

import (
	"fmt"
	"strings"
	"time"
)

func (a *app) handleTelegramSync(ev tdEvent) bool {
	if !strings.HasPrefix(ev.Extra, tgExtraPrefix) {
		return false
	}
	t := &a.tg
	switch {
	case ev.Extra == t.accountExtra && t.accountExtra != "":
		t.accountExtra = ""
		if ev.Type == "user" && t.state == "Ready" && t.accountID == 0 {
			a.telegramBindAccount(ev.ID)
		} else {
			t.note = "Could not verify the connected Telegram account. Retry account check."
		}
	case ev.Extra == t.addExtra && t.addExtra != "":
		if strings.HasPrefix(t.addExtra, tgExtraPrefix+"invite:") {
			// Invite previews are not permission to join or download.
			// Only an already accessible permanent chat can be added.
			t.addExtra, t.addID = "", 0
			if ev.Type != "chatInviteLinkInfo" || t.state != "Ready" || t.accountID == 0 ||
				ev.ChatID >= 0 || !validTGChat(ev.ChatID) || ev.AccessibleFor != 0 {
				t.addLabel = ""
				t.note = "Join this channel in Telegram first, then add its link."
				return true
			}
			t.addExtra, t.addID = t.syncExtra("source"), ev.ChatID
			t.client.request("getChat", t.addExtra, object{"chat_id": ev.ChatID})
		} else if ev.Type == "chat" && t.state == "Ready" && t.accountID != 0 {
			a.telegramAcceptSource(ev.ID, ev.Title)
		} else {
			t.addExtra, t.addLabel, t.addID = "", "", 0
			t.note = "Could not resolve that explicit Telegram source."
		}
	case t.syncJob != nil && ev.Extra == t.syncJob.extra:
		if ev.Type == "error" {
			t.note = fmt.Sprintf("Telegram metadata refresh stopped (%d). Indexed tracks retained; retry manually.", ev.Code)
			t.syncJob, t.syncQueue = nil, nil
			a.telegramAutoFinished(time.Now())
			a.mergeTG()
			a.telegramPersist()
		} else if t.state == "Ready" && t.accountID != 0 {
			a.telegramHandlePage(ev)
		}
	case t.cacheRemove != nil && ev.Extra == t.cacheRemove.extra:
		a.handleCacheRemoval(ev)
	case ev.Extra == t.playExtra && t.playExtra != "":
		a.telegramHandlePlayback(ev)
	}
	return true
}
