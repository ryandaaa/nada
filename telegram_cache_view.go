package main

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

type telegramCacheReviewJob struct {
	cancel   context.CancelFunc
	result   chan telegramCacheReviewCompletion
	canceled bool
}
type telegramCacheReviewCompletion struct {
	report telegramCacheReviewResult
	err    error
}
type telegramCacheReviewState struct {
	cacheReviewEpoch   uint64
	cacheReviewJob     *telegramCacheReviewJob
	cacheReview        *telegramCacheReviewResult
	cacheReviewRescan  bool
	cacheReviewMessage string
	cacheReviewList    ui.ListState
}

func (a *app) startTelegramCacheReview() {
	t := &a.tg
	if t.cacheReviewJob != nil {
		return
	}
	t.cacheReviewRescan = false
	input, err := makeTelegramCacheReviewInput(a.dir, t.accountID, t.cacheReviewEpoch, t.catalog, a.songs)
	if err != nil {
		t.cacheReviewMessage = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &telegramCacheReviewJob{cancel: cancel, result: make(chan telegramCacheReviewCompletion, 1)}
	t.cacheReviewJob = j
	t.cacheReviewMessage = ""
	t.cacheReview = nil
	go func() {
		r, e := scanTelegramCacheReview(ctx, input)
		j.result <- telegramCacheReviewCompletion{r, e}
	}()
}
func (a *app) cancelTelegramCacheReview() {
	t := &a.tg
	t.cacheReviewRescan = false
	if j := t.cacheReviewJob; j != nil && !j.canceled {
		j.canceled = true
		j.cancel()
	}
}
func (a *app) invalidateTelegramCacheReview() {
	t := &a.tg
	t.cacheReviewEpoch++
	if t.cacheReview != nil || t.cacheReviewJob != nil || a.page == telegramCachePage {
		t.cacheReview = nil
		t.cacheReviewMessage = "Cache changed. Updating review…"
		if j := t.cacheReviewJob; j != nil && !j.canceled {
			j.canceled = true
			j.cancel()
		}
		t.cacheReviewRescan = a.page == telegramCachePage
	}
}
func (a *app) pollTelegramCacheReview() {
	t := &a.tg
	if j := t.cacheReviewJob; j != nil {
		select {
		case r := <-j.result:
			j.cancel()
			t.cacheReviewJob = nil
			if !j.canceled && r.err == nil && r.report.Account == t.accountID && r.report.Epoch == t.cacheReviewEpoch {
				t.cacheReview = &r.report
				t.cacheReviewList = ui.ListState{}
				t.cacheReviewMessage = ""
			} else if !j.canceled && r.err != nil {
				t.cacheReviewMessage = "Could not review the local Telegram cache."
			} else if j.canceled && !t.cacheReviewRescan {
				t.cacheReviewMessage = "Cache review canceled."
			}
		default:
		}
	}
	if t.cacheReviewRescan && t.cacheReviewJob == nil && a.page == telegramCachePage {
		a.startTelegramCacheReview()
	}
}
func (a *app) openTelegramCacheReview() {
	a.nav(telegramCachePage)
	if j := a.tg.cacheReviewJob; j != nil && j.canceled {
		a.tg.cacheReviewRescan = true
		return
	}
	a.startTelegramCacheReview()
}
func (a *app) confirmTelegramCacheCopy(key string) {
	if a.page != telegramCachePage {
		a.openTelegramCacheReview()
	}
	a.tg.cacheConfirmKey = key
	a.tg.cacheRemoveMessage = ""
}

func (s screen) telegramCacheView() {
	c := s.c
	t := &s.tg
	ui.Column(c).Grow(1).Basis(0).Padding(22, 32, 12).Gap(14).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			s.head("Cached Telegram audio")
			ui.Spacer(c)
			s.action("Telegram", func() { s.nav("Telegram") })
			if t.cacheReviewJob != nil {
				if t.cacheReviewJob.canceled {
					s.text("Stopping…").TextColor(s.mut)
				} else {
					s.action("Cancel review", s.cancelTelegramCacheReview)
				}
			} else {
				s.action("Refresh list", s.startTelegramCacheReview)
			}
		})
		s.text("Validated local copies in your indexed Telegram sources. Telegram messages remain untouched.").FontSize(13).TextColor(s.mut)
		if t.cacheRemoveMessage != "" {
			s.text(t.cacheRemoveMessage).TextColor(s.mut)
		}
		if j := t.cacheRemove; j != nil {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				label := "Verifying local copy…"
				if j.phase == "delete" {
					label = "Removing local copy…"
				}
				s.text(label).Grow(1).TextColor(s.mut)
				if j.phase == "resolve" {
					s.action("Cancel removal", s.cancelCacheRemoval)
				}
			})
		}
		if k := t.cacheConfirmKey; k != "" && t.cacheRemove == nil {
			title := s.songs[k].Title
			ui.Column(c).Gap(8).Background(s.soft).Radius(14).Padding(14).Children(func() {
				s.text("Remove local copy of " + title + "?").Font("Onest Bold")
				ui.Text(c, "Other tracks using this file may need to download again. The Telegram message and your library references are not removed.").Font("Onest").FontSize(13).TextColor(s.mut)
				ui.Row(c).Gap(8).Children(func() {
					s.action("Cancel", s.cancelCacheRemoval)
					s.option("Remove local copy", true, func() { s.beginCacheRemoval(k) })
				})
			})
		}
		r := t.cacheReview
		if t.cacheReviewJob != nil {
			s.text("Checking downloaded copies…").TextColor(s.mut)
			c.After(150 * time.Millisecond)
			return
		}
		if t.cacheReviewMessage != "" {
			s.text(t.cacheReviewMessage).TextColor(s.mut)
		}
		if r == nil {
			return
		}
		files, tracks := "files", "tracks"
		if len(r.Rows) == 1 {
			files = "file"
		}
		if r.CachedTracks == 1 {
			tracks = "track"
		}
		s.text(fmt.Sprintf("%d local %s, %s across %d indexed %s", len(r.Rows), files, healthSize(r.TotalBytes), r.CachedTracks, tracks)).Font("Onest Bold").TextColor(s.ink)
		if r.Rejected > 0 {
			s.text(fmt.Sprintf("%d stale or unverified cache references excluded.", r.Rejected)).FontSize(12).TextColor(s.mut)
		}
		if len(r.Rows) == 0 {
			s.text("No validated downloaded audio copies.").TextColor(s.mut)
			return
		}
		ui.List(c, &t.cacheReviewList, len(r.Rows), func(i int) {
			row := r.Rows[i]
			if len(row.Tracks) == 0 {
				return
			}
			v := row.Tracks[0]
			b := ui.Row(c.Key("cache:"+v.Key)).Height(64).Gap(14).AlignItems(ui.Center).Padding(0, 8).Radius(10)
			if b.Hovered() {
				b.Background(s.soft)
			}
			b.Children(func() {
				ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
					s.text(v.Title).Font("Onest Bold")
					sub := v.Artist
					if len(row.Tracks) > 1 {
						sub = fmt.Sprintf("%d indexed tracks share this copy", len(row.Tracks))
					}
					if sub != "" {
						s.text(sub).FontSize(12).TextColor(s.mut)
					}
				})
				s.text(healthSize(row.Size)).FontSize(13).TextColor(s.mut)
				if !t.catalogReadOnly && t.cacheRemove == nil {
					ui.Row(c.Key("remove:"+v.Key)).Height(36).Radius(16).Background(s.soft).Padding(0, 12).Center().Cursor(ui.CursorPointer).Focusable().Label("Remove cached " + v.Title).OnClick(func() { s.confirmTelegramCacheCopy(v.Key) }).Children(func() { s.text("Remove copy").FontSize(12) })
				}
			})
		}).Grow(1).Basis(0)
	})
}
