package app

import (
	"context"
	"nada/internal/assets"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTelegramExportVisibleCancel(t *testing.T) {
	assets.RegisterFonts()
	a, _, key, _ := cachedTelegramExportFixture(t)
	src, err := a.captureTelegramExport(key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &telegramExportJob{source: src, client: a.tg.client, ctx: ctx, cancel: cancel, result: make(chan telegramExportCompletion), done: make(chan struct{})}
	a.telegramExportJob = fake
	defer func() { a.telegramExportJob = nil }()
	tt := ui.NewTester(a.view, 1520, 960)
	if !tt.HasText("Saving local copy…") {
		t.Fatal(tt.Texts())
	}
	click19(t, tt, "Cancel local copy")
	if !fake.canceled || ctx.Err() == nil {
		t.Fatal("cancel not triggered")
	}
	if !tt.HasText("Canceling local copy…") {
		t.Fatal(tt.Texts())
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	a.telegramExportJob = &telegramExportJob{source: src, client: a.tg.client, ctx: ctx2, cancel: cancel2, result: make(chan telegramExportCompletion), done: make(chan struct{})}
	a.toggleMini()
	tt.SetSize(420, 220)
	tt.Frame()
	if !tt.HasText("Saving local copy…") {
		t.Fatal(tt.Texts())
	}
	click19(t, tt, "Cancel local copy")
	if ctx2.Err() == nil {
		t.Fatal("mini cancel didn't cancel")
	}
}
