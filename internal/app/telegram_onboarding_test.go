package app

import (
	"encoding/json"
	"nada/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func onboardFake(t *testing.T, dir string) (*app, *syntheticTG) {
	t.Helper()
	a := newApp(dir)
	f := &syntheticTG{}
	a.tg = tgState{telegramOnboardingState: telegramOnboardingState{active: true, country: "+62"}, state: "WaitPhoneNumber", key: syntheticTGKey(), client: &tdClient{send: func(_ uintptr, raw string) {
		var req object
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Fatal(err)
		}
		f.requests = append(f.requests, req)
	}}}
	a.nav("Telegram")
	return a, f
}
func onboardState(t *testing.T, a *app, state string, codeInfo string) {
	t.Helper()
	v := `{"@type":"updateAuthorizationState","authorization_state":{"@type":"authorizationState` + state + `"` + codeInfo + `}}`
	var e tdEvent
	if err := json.Unmarshal([]byte(v), &e); err != nil {
		t.Fatal(err)
	}
	a.handleTD(e)
}
func TestTelegramOnboarding48(t *testing.T) {
	a, f := onboardFake(t, t.TempDir())
	a.tg.input = "bad"
	a.submitTelegramAuth()
	if len(f.requests) != 0 || a.tg.note == "" {
		t.Fatal("invalid phone sent")
	}
	a.tg.input = "081200000000"
	a.submitTelegramAuth()
	req := f.last(t, "setAuthenticationPhoneNumber")
	if req["phone_number"] != "+6281200000000" || a.tg.input != "" || !a.tg.authPending {
		t.Fatal("phone request wrong")
	}
	a.submitTelegramAuth()
	if len(f.requests) != 1 {
		t.Fatal("duplicate auth request")
	}
	onboardState(t, a, "WaitCode", `,"code_info":{"phone_number":"+6281200000000","next_type":{"@type":"authenticationCodeTypeSms"},"timeout":60}`)
	if a.tg.authPending || !a.tg.canResend || a.telegramOnboardingStep().key != "code" {
		t.Fatal("wrong OTP state")
	}
	a.resendTelegramAuthCode(time.Now())
	if len(f.requests) != 1 {
		t.Fatal("early resend")
	}
	a.resendTelegramAuthCode(time.Now().Add(time.Minute * 2))
	resend := f.last(t, "resendAuthenticationCode")
	a.handleTD(tdEvent{Type: "ok", Extra: resend["@extra"].(string)})
	if a.tg.authPending || a.tg.canResend {
		t.Fatal("resend remains active")
	}
	a.tg.input = "12345"
	a.submitTelegramAuth()
	if f.last(t, "checkAuthenticationCode")["code"] != "12345" {
		t.Fatal("wrong code")
	}
	a.handleTD(tdEvent{Type: "error", Extra: f.last(t, "checkAuthenticationCode")["@extra"].(string), Code: 400})
	if a.tg.authPending || a.tg.note == "" {
		t.Fatal("auth retry blocked")
	}
	a.tg.input = "12345"
	a.submitTelegramAuth()
	oldExtra := f.last(t, "checkAuthenticationCode")["@extra"].(string)
	onboardState(t, a, "WaitPassword", "")
	a.handleTD(tdEvent{Type: "error", Extra: oldExtra, Code: 400})
	if a.tg.note != "" {
		t.Fatal("old auth error leaked to new step")
	}
	a.tg.input = " fixture password "
	a.submitTelegramAuth()
	if f.last(t, "checkAuthenticationPassword")["password"] != " fixture password " || a.tg.input != "" {
		t.Fatal("password altered or retained")
	}
	onboardState(t, a, "Ready", "")
	req = f.last(t, "getMe")
	a.handleTelegramSync(tdEvent{Type: "user", Extra: req["@extra"].(string), ID: 42})
	if a.tg.accountID != 42 || a.telegramOnboardingStep().key != "source" || !a.telegramOnboardingVisible() {
		t.Fatal("source picker missing")
	}
	// Source picker is opt-in; reaching it must never query chats.
	for _, r := range f.requests {
		if r["@type"] == "createPrivateChat" || r["@type"] == "searchPublicChat" || r["@type"] == "getChat" {
			t.Fatal("source queried before action")
		}
	}
	a.telegramAddSource("https://t.me/+synthetic_fixture")
	req = f.last(t, "checkChatInviteLink")
	a.handleTelegramSync(tdEvent{Type: "error", Extra: req["@extra"].(string), Code: 400})
	if a.telegramOnboardingStep().key != "source" || a.tg.sourceAdded {
		t.Fatal("invalid source reported as done")
	}
	a.telegramAddSaved()
	req = f.last(t, "createPrivateChat")
	a.handleTelegramSync(tdEvent{Type: "chat", Extra: req["@extra"].(string), ID: 42, Title: "Fixture"})
	if !a.tg.sourceAdded || !a.tg.sourceSaved || a.telegramOnboardingStep().key != "done" {
		t.Fatal("source success missing", a.tg.note)
	}
	f.last(t, "searchChatMessages")
	count := len(f.requests)
	a.exitTelegramOnboarding()
	if len(f.requests) != count || a.page != "Library" || a.tg.accountID != 42 || a.tg.client == nil {
		t.Fatal("exit signed out or abandoned completed account")
	}
	catalog, e := loadTGCatalog(a.dir, a.tg.key, 42)
	if e != nil || len(catalog.Sources) != 1 {
		t.Fatal("source not persisted", e)
	}
}
func TestTelegramOnboardingCancelAndRestore48(t *testing.T) {
	a, f := onboardFake(t, t.TempDir())
	a.tg.input = "fixture"
	a.exitTelegramOnboarding()
	if !a.tg.closing || a.tg.input != "" || a.page != "Library" || f.last(t, "close")["@type"] != "close" {
		t.Fatal("safe cancellation failed")
	}
	onboardState(t, a, "Ready", "")
	if len(f.requests) != 1 {
		t.Fatal("late Ready processed after cancel")
	}
	onboardState(t, a, "Closed", "")
	if a.tg.client != nil {
		t.Fatal("client retained after close")
	}
	b, g := onboardFake(t, t.TempDir())
	onboardState(t, b, "Ready", "")
	r := g.last(t, "getMe")
	b.handleTelegramSync(tdEvent{Type: "user", Extra: r["@extra"].(string), ID: 42})
	b.telegramAddSaved()
	r = g.last(t, "createPrivateChat")
	b.handleTelegramSync(tdEvent{Type: "chat", Extra: r["@extra"].(string), ID: 42, Title: "Fixture"})
	c, h := onboardFake(t, b.dir)
	onboardState(t, c, "Ready", "")
	r = h.last(t, "getMe")
	c.handleTelegramSync(tdEvent{Type: "user", Extra: r["@extra"].(string), ID: 42})
	if c.telegramOnboardingVisible() || len(c.tg.catalog.Sources) != 1 || len(h.requests) != 1 {
		t.Fatal("existing account did not restore directly")
	}
}
func TestTelegramOnboardingEmailAndPhone48(t *testing.T) {
	for _, v := range []struct{ prefix, input, want string }{
		{"+62", "0812 0000 0000", "+6281200000000"}, {"Other", "+358 12 3456789", "+358123456789"},
		{"+62", "+1 (202) 555-0100", "+12025550100"}, {"Other", "1234567890", ""}, {"+62", "++123", ""},
	} {
		got, ok := telegramPhoneNumber(v.prefix, v.input)
		if got != v.want || ok != (v.want != "") {
			t.Fatalf("%+v -> %q %v", v, got, ok)
		}
	}
	a, f := onboardFake(t, t.TempDir())
	onboardState(t, a, "WaitEmailAddress", "")
	a.tg.input = "fixture@example.invalid"
	a.submitTelegramAuth()
	if f.last(t, "setAuthenticationEmailAddress")["email_address"] != "fixture@example.invalid" {
		t.Fatal("email step lost")
	}
	onboardState(t, a, "WaitEmailCode", "")
	a.tg.input = "12345"
	a.submitTelegramAuth()
	if f.last(t, "checkAuthenticationEmailCode")["code"].(map[string]any)["code"] != "12345" {
		t.Fatal("email code lost")
	}
}
func TestTelegramOnboardingNative48(t *testing.T) {
	if !telegramSupported() {
		t.Skip("no Telegram backend")
	}
	assets.RegisterFonts()
	for _, dark := range []bool{false, true} {
		a := newApp(t.TempDir())
		a.Dark = dark
		a.ThemeMode = ""
		a.nav("Telegram")
		tt := ui.NewTester(a.view, 1360, 880)
		name := "light"
		if dark {
			name = "dark"
		}
		capture := func(k string) {
			tt.Advance(300 * time.Millisecond)
			if dir := os.Getenv("NADA_ONBOARDING_SCREEN"); dir != "" {
				snapshot(t, tt, filepath.Join(dir, "48-"+name+"-"+k+".png"))
			}
		}
		capture("welcome")
		click19(t, tt, "Connect Telegram")
		if !a.tg.setupOpen {
			t.Fatal("missing credential screen", tt.Texts())
		}
		a.tg.setupID = "12345"
		a.tg.setupHash = fakeSetupHash
		tt.Frame()
		capture("credentials")
		click19(t, tt, "Show Telegram API hash")
		if !a.tg.showHash {
			t.Fatal("hash reveal failed")
		}
		click19(t, tt, "Hide Telegram API hash")
		if a.tg.showHash {
			t.Fatal("hash remained visible")
		}
		click19(t, tt, "Onboarding back")
		if a.tg.setupOpen || a.tg.setupHash != "" {
			t.Fatal("unsaved draft not cleared")
		}
		// Exercise all states with no network, credentials, or actual Telegram account.
		b, f := onboardFake(t, t.TempDir())
		b.Dark = dark
		b.ThemeMode = ""
		tt = ui.NewTester(b.view, 1360, 880)
		capture("phone")
		b.tg.input = "081200000000"
		tt.Frame()
		click19(t, tt, "Send code")
		f.last(t, "setAuthenticationPhoneNumber")
		onboardState(t, b, "WaitCode", "")
		tt.Frame()
		capture("code")
		b.tg.input = "12345"
		tt.Frame()
		click19(t, tt, "Verify code")
		f.last(t, "checkAuthenticationCode")
		onboardState(t, b, "WaitPassword", "")
		tt.Frame()
		capture("password")
		b.tg.input = "fixture"
		tt.Frame()
		click19(t, tt, "Unlock account")
		f.last(t, "checkAuthenticationPassword")
		onboardState(t, b, "Ready", "")
		r := f.last(t, "getMe")
		b.handleTelegramSync(tdEvent{Type: "user", Extra: r["@extra"].(string), ID: 42})
		tt.Frame()
		capture("source")
		click19(t, tt, "Telegram channel")
		if _, ok := tt.Find("Channel link or ID"); !ok {
			t.Fatal("channel field not shown")
		}
		b.tg.chat = "-100123"
		tt.Frame()
		capture("channel")
		click19(t, tt, "Add source")
		r = f.last(t, "getChat")
		b.handleTelegramSync(tdEvent{Type: "chat", Extra: r["@extra"].(string), ID: -100123, Title: "Fixture"})
		tt.Frame()
		capture("done")
		click19(t, tt, "Back to Nada")
		if b.page != "Library" {
			t.Fatal("failed to return")
		}
	}
}
func TestTelegramOnboardingCompact48(t *testing.T) {
	if !telegramSupported() {
		t.Skip("no Telegram backend")
	}
	assets.RegisterFonts()
	a := newApp(t.TempDir())
	a.nav("Telegram")
	tt := ui.NewTester(a.view, 780, 610)
	click19(t, tt, "Connect Telegram")
	a.tg.setupExisting = true
	tt.Frame()
	if dir := os.Getenv("NADA_ONBOARDING_SCREEN"); dir != "" {
		snapshot(t, tt, filepath.Join(dir, "48-compact.png"))
	}
	for _, label := range []string{"Telegram API ID", "Telegram API hash", "Existing Telegram database key", "Save and connect"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("compact setup missing", label, strings.Join(tt.Texts(), " "))
		}
	}
}
