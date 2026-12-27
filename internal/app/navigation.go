package app

import (
	"github.com/egoist/mygo/ui"
	"slices"
	"time"
)

func (a *app) nav(page string) {
	a.rememberViewSort(a.page)
	if a.mini {
		a.exitMini()
	}
	if page != telegramCachePage {
		a.cancelTelegramCacheReview()
		a.tg.cacheConfirmKey = ""
	}
	a.smartDraftRule = ""
	a.smartRuleEditing = false
	if page != libraryHealthPage {
		a.cancelHealthScan()
	}
	if a.immersive {
		a.full(false)
	}
	a.tg.input = ""
	if page != "Telegram" {
		a.tg.removeSourceConfirm = 0
		a.clearTelegramSetupDraft()
	}
	a.cached = false
	a.resetPage()
	a.page = page
	a.restoreViewSort(page)
	a.source = ""
	a.query = ""
	a.pick = ""
	a.msg = ""
	a.list = ui.ListState{}
}
func (a *app) like(k string) {
	a.searchEpoch++
	a.collectionsSearchKind = ""
	a.pop = k
	a.popAt = time.Now()
	if a.Likes[k] {
		delete(a.Likes, k)
	} else {
		a.Likes[k] = true
	}
	a.save()
}
func uniqueFront(k string, keys []string) []string {
	return append([]string{k}, slices.DeleteFunc(keys, func(v string) bool { return v == k })...)
}
