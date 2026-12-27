package app

import (
	"fmt"
	"nada/internal/assets"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Only this transient presentation state is new. The original TDLib
// authorization state and encrypted catalog remain the source of truth.
type telegramOnboardingState struct {
	active, closing, authPending, showSecret, channelChoice       bool
	sourceAdded, sourceSaved, finished, showHash, showDatabaseKey bool
	country                                                       string
	sentPhone                                                     string
	canResend                                                     bool
	resendAt                                                      time.Time
	authExtra                                                     string
	authSerial                                                    uint64
	authResend                                                    bool
}

func (a *app) telegramOnboardingVisible() bool {
	t := &a.tg
	return a.page == "Telegram" && !a.mini && !a.immersive &&
		(t.client != nil && (t.state != "Ready" || t.active) || t.client == nil && telegramSupported())
}

func (a *app) exitTelegramOnboarding() {
	t := &a.tg
	a.clearTelegramSetupDraft()
	t.input, t.chat, t.sentPhone = "", "", ""
	t.showSecret, t.showHash, t.showDatabaseKey, t.active = false, false, false, false
	if t.client != nil && t.state != "Ready" && !t.closing {
		// Closing is not logout: the authentication database and key remain.
		t.closing = true
		t.client.request("close", "close", nil)
	}
	a.nav("Library")
	a.refresh()
}

type telegramStep struct {
	key, title string
	progress   float32
}

func (a *app) telegramOnboardingStep() telegramStep {
	t := &a.tg
	if t.closing {
		return telegramStep{"credentials", "Closing Telegram.", .23}
	}
	if t.client == nil {
		if t.setupOpen {
			return telegramStep{"credentials", "Connect your app.", .23}
		}
		return telegramStep{"welcome", "Your music, from Telegram.", .08}
	}
	switch t.state {
	case "WaitPhoneNumber":
		return telegramStep{"phone", "Enter your phone number.", .43}
	case "WaitCode", "WaitEmailCode":
		return telegramStep{"code", "Enter the code.", .62}
	case "WaitEmailAddress":
		return telegramStep{"phone", "Enter your email address.", .43}
	case "WaitPassword":
		return telegramStep{"password", "Two-step verification.", .77}
	case "Ready":
		if t.accountID == 0 {
			return telegramStep{"credentials", "Checking your account.", .82}
		}
		if t.sourceAdded || t.finished {
			return telegramStep{"done", "You’re connected.", 1}
		}
		return telegramStep{"source", "Where is your music?", .90}
	case "Connecting", "WaitTdlibParameters", "Closing", "LoggingOut":
		return telegramStep{"credentials", "Connecting Telegram.", .31}
	default:
		return telegramStep{"credentials", "Check Telegram.", .31}
	}
}

func telegramPhoneNumber(prefix, raw string) (string, bool) {
	v := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	if !strings.HasPrefix(v, "+") {
		if prefix == "Other" || prefix == "" {
			return "", false
		}
		if prefix == "+62" {
			v = strings.TrimPrefix(v, "0")
		}
		v = prefix + v
	}
	if len(v) < 8 || len(v) > 16 || v[1] == '0' {
		return "", false
	}
	for _, r := range v[1:] {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return v, true
}
func (a *app) submitTelegramAuth() {
	t := &a.tg
	if t.client == nil || t.closing || t.authPending {
		return
	}
	v := t.input
	var kind string
	var data object
	switch t.state {
	case "WaitPhoneNumber":
		phone, ok := telegramPhoneNumber(t.country, v)
		if !ok {
			t.note = "Enter a valid phone number."
			return
		}
		t.sentPhone = phone
		kind, data = "setAuthenticationPhoneNumber", object{"phone_number": phone}
	case "WaitCode":
		if strings.TrimSpace(v) == "" {
			t.note = "Enter the login code."
			return
		}
		kind, data = "checkAuthenticationCode", object{"code": strings.TrimSpace(v)}
	case "WaitPassword":
		if v == "" {
			t.note = "Enter your Telegram password."
			return
		}
		kind, data = "checkAuthenticationPassword", object{"password": v}
	case "WaitEmailAddress":
		if strings.TrimSpace(v) == "" {
			t.note = "Enter your email address."
			return
		}
		kind, data = "setAuthenticationEmailAddress", object{"email_address": strings.TrimSpace(v)}
	case "WaitEmailCode":
		if strings.TrimSpace(v) == "" {
			t.note = "Enter the email code."
			return
		}
		kind, data = "checkAuthenticationEmailCode", object{"code": object{"@type": "emailAddressAuthenticationCode", "code": strings.TrimSpace(v)}}
	default:
		return
	}
	t.authPending = true
	t.authResend = false
	t.authSerial++
	t.authExtra = fmt.Sprintf("auth:%d", t.authSerial)
	t.input, t.note = "", ""
	t.client.request(kind, t.authExtra, data)
}
func (a *app) resendTelegramAuthCode(now time.Time) {
	t := &a.tg
	if t.client == nil || t.closing || t.authPending || !t.canResend || now.Before(t.resendAt) ||
		(t.state != "WaitCode" && t.state != "WaitEmailCode") {
		return
	}
	t.authPending, t.canResend, t.authResend = true, false, true
	t.authSerial++
	t.authExtra = fmt.Sprintf("auth:%d", t.authSerial)
	t.input, t.note = "", ""
	t.client.request("resendAuthenticationCode", t.authExtra, object{"reason": nil})
}
func (s screen) onboardingButton(label string, primary, disabled bool, fn func()) {
	bg, fg := s.soft, s.ink
	if primary {
		bg, fg = s.ink, s.paper
	}
	row := ui.Row(s.c.Key("onboard-button:" + label)).FillWidth().Height(53).Radius(27).Background(bg).
		AlignItems(ui.Center).Justify(ui.Center).Label(label).Focusable().Disabled(disabled)
	if disabled {
		row.Opacity(.60)
	} else {
		row.Cursor(ui.CursorPointer).OnClick(fn)
		if row.Hovered() && !primary {
			row.Background(s.bg)
		}
	}
	row.Children(func() { ui.Text(s.c, label).Font("Onest Bold").FontSize(15).TextColor(fg) })
}
func (s screen) onboardingLink(label string, disabled bool, fn func()) {
	row := ui.Row(s.c.Key("onboard-link:" + label)).Height(32).AlignItems(ui.Center).Justify(ui.Center).
		Label(label).Focusable().Disabled(disabled)
	if disabled {
		row.Opacity(.6)
	} else {
		row.Cursor(ui.CursorPointer).OnClick(fn)
	}
	row.Children(func() { ui.Text(s.c, label).Font("Onest").FontSize(13).TextColor(s.mut) })
}
func (s screen) onboardingField(id, label, placeholder string, value *string, secret, focus bool) ui.Element {
	s.text(label).Font("Onest Bold").FontSize(13)
	field := ui.TextInput(s.c.Key("onboard:"+id), value).Label(label).Placeholder(placeholder).Font("Onest").FontSize(16).
		FillWidth().Height(51).Radius(14).Padding(0, 16).BorderWidth(0).Background(s.soft).TextColor(s.ink)
	if secret {
		field.Password()
	}
	if focus {
		field.AutoFocus()
	}
	if field.Submitted() {
		if id == "email" || id == "code" {
			s.submitTelegramAuth()
		}
		if id == "source" && s.tg.addExtra == "" && s.tg.syncJob == nil {
			s.telegramAddSource(s.tg.chat)
		}
	}
	return field
}
func (s screen) onboardingSecret(id, label, placeholder string, value *string, reveal *bool, disabled bool) {
	c := s.c
	s.text(label).Font("Onest Bold").FontSize(13)
	ui.Row(c).Gap(0).Height(51).Radius(14).Background(s.soft).AlignItems(ui.Center).Padding(0, 8, 0, 14).Children(func() {
		field := ui.TextInput(c.Key("onboard:"+id), value).Label(label).Placeholder(placeholder).Font("Onest").FontSize(16).
			Grow(1).Basis(0).Height(49).BorderWidth(0).Background(s.soft).TextColor(s.ink).Disabled(disabled)
		if !*reveal {
			field.Password()
		}
		if id == "password" {
			field.AutoFocus()
			if field.Submitted() {
				s.submitTelegramAuth()
			}
		}
		icon, label := "Show secret", "Show "+label
		if *reveal {
			icon, label = "Hide secret", "Hide "+strings.TrimPrefix(label, "Show ")
		}
		row := ui.Row(c.Key("onboard-reveal:"+id)).Size(36, 36).Center().Radius(18).Label(label).Focusable().Disabled(disabled).
			Cursor(ui.CursorPointer).OnClick(func() { *reveal = !*reveal })
		if row.Hovered() {
			row.Background(s.bg)
		}
		row.Children(func() { ui.Icon(c, assets.Symbols[icon]).Size(18, 18).TextColor(s.mut) })
	})
}
func (s screen) onboardingMessage(v string) {
	if v != "" {
		ui.Text(s.c, v).Font("Onest").FontSize(15).TextColor(s.mut).FillWidth()
	}
}
func (s screen) onboardingChoice(label, symbol string, selected bool, fn func()) {
	c := s.c
	row := ui.Row(c.Key("onboard-source:"+label)).FillWidth().Height(56).Radius(14).Padding(0, 15).Gap(12).
		Background(s.soft).AlignItems(ui.Center).Label(label).Focusable().AccessSelected(selected).Cursor(ui.CursorPointer).OnClick(fn)
	if selected {
		row.Border(2, ui.Hex("#7199c9"))
	}
	row.Children(func() {
		ui.Icon(c, assets.Symbols[symbol]).Size(20, 20).TextColor(s.ink)
		s.text(label).Font("Onest Bold").FontSize(14).Grow(1)
		if selected {
			ui.Icon(c, assets.Symbols["Check"]).Size(21, 21).TextColor(s.ink)
		} else {
			ui.Column(c).Size(17, 17).Radius(9).Border(1.5, s.mut)
		}
	})
}
func (s screen) telegramOnboarding() {
	c, t := s.c, &s.tg
	step := s.telegramOnboardingStep()
	w, h := c.Size()
	narrow := w < 875
	outer := float32(12)
	sidePad := float32(36)
	gap := float32(105)
	if narrow {
		sidePad = 24
		gap = 28
	}
	formW := float32(420)
	if narrow {
		formW = 310
	}
	artW := min(float32(440), (w - 2*outer - 2*sidePad - formW - gap), max(160, (h-168)*.936))
	if artW < 145 {
		artW = 145
	}
	accent := ui.Hex("#2c527d")
	if s.Dark {
		accent = ui.Hex("#b8d6ff")
	}
	ui.Column(c).Fill().Background(s.bg).Padding(outer).Children(func() {
		ui.Column(c).Fill().Background(s.paper).Radius(26).Clip().Padding(22, sidePad, 14).Children(func() {
			ui.Row(c).Height(42).Gap(25).AlignItems(ui.Center).Children(func() {
				ui.Image(c, assets.Wordmark).Size(87, 30).TextColor(s.ink).Label("Nada")
				ui.Spacer(c)
				bar := ui.Row(c.Key("onboard-progress")).Height(9).MaxWidth(630).Grow(6).Basis(0).Radius(5).Background(s.soft).Label("Connection progress")
				progress := step.progress
				if !c.Preferences().ReduceMotion {
					progress = bar.Animate("fill", progress, 250*time.Millisecond)
				}
				bar.Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * progress, H: r.H}, accent, 5) })
				ui.Spacer(c)
				s.button("Close", "", false, s.exitTelegramOnboarding)
			})
			ui.Row(c).Grow(1).Basis(0).Gap(gap).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Image(c, telegramOnboardingIllustration(step.key, s.Dark)).Size(artW, artW*470/440).Radius(28).Fit(ui.Contain).Shrink(0)
				ui.Column(c).Width(formW).Shrink(0).AlignItems(ui.Stretch).Children(func() {
					// Only the form scrolls at minimum window height or high interface scale.
					ui.Scroll(c.Key("onboard-form:" + step.key)).MaxHeight(max(180, h-150)).FillWidth().Children(func() {
						ui.Column(c).FillWidth().Gap(16).Padding(0, 5, 5, 0).Children(func() {
							size := float32(46)
							if narrow {
								size = 34
							}
							if step.key == "welcome" {
								size += 10
							}
							title := step.title
							if step.key == "welcome" {
								title = "Your music,\nfrom Telegram."
							}
							ui.Text(c, title).Font("Onest Bold").FontSize(size).TextColor(s.ink).FillWidth()
							s.telegramOnboardingForm(step)
						})
					})
				})
			})
			ui.Row(c).Height(42).AlignItems(ui.Center).Children(func() {
				if t.client == nil && t.setupOpen {
					s.button("Onboarding back", "Back", false, func() {
						s.clearTelegramSetupDraft()
						t.note = ""
						t.showSecret = false
						t.showHash = false
						t.showDatabaseKey = false
					})
				}
				ui.Spacer(c)
				if t.setupOpen {
					ui.Icon(c, assets.Symbols["Lock"]).Size(14, 14).TextColor(s.mut)
					s.text("Stored on this device").TextColor(s.mut).FontSize(12).Margin(0, 0, 0, 7)
				}
			})
		})
	})
}

func (s screen) telegramOnboardingForm(step telegramStep) {
	c, t := s.c, &s.tg
	switch step.key {
	case "welcome":
		s.onboardingMessage("Bring your saved tracks and channels into Nada.")
		s.onboardingMessage(t.note)
		s.onboardingButton("Connect Telegram", true, false, s.connect)
		s.onboardingButton("Not now", false, false, s.exitTelegramOnboarding)
	case "credentials":
		if t.client == nil && t.setupOpen {
			ui.Column(c).Gap(6).Children(func() { s.onboardingField("id", "Telegram API ID", "API ID", &t.setupID, false, true) })
			ui.Column(c).Gap(6).Children(func() { s.onboardingSecret("hash", "Telegram API hash", "API hash", &t.setupHash, &t.showHash, false) })
			if t.setupExisting || t.setupKey != "" {
				ui.Column(c).Gap(6).Children(func() {
					s.onboardingSecret("key", "Existing Telegram database key", "Database key", &t.setupKey, &t.showDatabaseKey, false)
				})
			}
			s.onboardingLink("Get API credentials", false, func() {
				if s.win != nil {
					if err := mygo.Shell.OpenExternal("https://my.telegram.org/apps"); err != nil {
						t.note = "Could not open Telegram API settings."
					}
				}
			})
			s.onboardingMessage(t.note)
			s.onboardingButton("Save and connect", true, false, s.saveTelegramSetup)
		} else {
			s.onboardingMessage(t.note)
			if t.state == "Ready" && t.accountID == 0 && t.accountExtra == "" {
				s.onboardingButton("Retry account check", true, false, s.telegramReady)
			} else {
				s.onboardingMessage("Please wait…")
			}
		}
	case "phone":
		if t.state == "WaitEmailAddress" {
			ui.Column(c).Gap(6).Children(func() { s.onboardingField("email", "Email address", "Email", &t.input, false, true) })
		} else {
			if t.country == "" {
				t.country = "+62"
			}
			s.text("Phone number").Font("Onest Bold").FontSize(13)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Select(c.Key("onboard-country"), &t.country, []string{"+62", "+1", "+44", "+60", "+65", "+91", "+81", "+49", "+33", "+61", "Other"}).Width(90).Height(51).Radius(14).Background(s.soft).TextColor(s.ink).Label("Country code")
				p := "Phone number"
				if t.country == "Other" {
					p = "+ country code and number"
				}
				field := ui.TextInput(c.Key("onboard-phone"), &t.input).Label("Phone number").Placeholder(p).Font("Onest").FontSize(16).Height(51).Radius(14).Padding(0, 14).BorderWidth(0).Background(s.soft).TextColor(s.ink).Grow(1).Disabled(t.authPending).AutoFocus()
				if field.Submitted() {
					s.submitTelegramAuth()
				}
			})
		}
		s.onboardingMessage(t.note)
		s.onboardingButton("Send code", true, t.authPending, s.submitTelegramAuth)
	case "code":
		if t.state == "WaitCode" && len(t.sentPhone) >= 5 {
			s.onboardingMessage("Sent to " + t.sentPhone[:min(3, len(t.sentPhone)-4)] + " •••• " + t.sentPhone[len(t.sentPhone)-4:] + ".")
		}
		ui.Column(c).Gap(6).Children(func() {
			s.onboardingField("code", "Login code", "Code", &t.input, false, true).FontSize(24).TextAlign(ui.Center).Disabled(t.authPending)
		})
		s.onboardingMessage(t.note)
		s.onboardingButton("Verify code", true, t.authPending, s.submitTelegramAuth)
		if t.canResend {
			remaining := time.Until(t.resendAt)
			if remaining > 0 {
				c.After(min(remaining, time.Second))
				s.onboardingLink(fmt.Sprintf("Resend code in %ds", int(remaining.Seconds())+1), true, func() {})
			} else {
				s.onboardingLink("Resend code", t.authPending, func() { s.resendTelegramAuthCode(time.Now()) })
			}
		}
	case "password":
		ui.Column(c).Gap(6).Children(func() {
			s.onboardingSecret("password", "Telegram password", "Password", &t.input, &t.showSecret, t.authPending)
		})
		s.onboardingMessage(t.note)
		s.onboardingButton("Unlock account", true, t.authPending, s.submitTelegramAuth)
	case "source":
		busy := t.addExtra != "" || t.syncJob != nil
		s.onboardingChoice("Saved Messages", "Bookmark", !t.channelChoice, func() {
			if !busy {
				t.channelChoice = false
				t.chat = ""
				t.note = ""
			}
		})
		s.onboardingChoice("Telegram channel", "Link", t.channelChoice, func() {
			if !busy {
				t.channelChoice = true
				t.note = ""
			}
		})
		if t.channelChoice {
			ui.Column(c).Gap(6).Children(func() {
				s.onboardingField("source", "Channel link or ID", "Channel link or ID", &t.chat, false, false).Disabled(busy)
			})
		}
		if busy {
			s.onboardingMessage("Adding source…")
		} else if t.note != "" && !strings.Contains(t.note, " saved sources, ") {
			s.onboardingMessage(t.note)
		}
		s.onboardingButton("Add source", true, busy, func() {
			if t.channelChoice {
				s.telegramAddSource(t.chat)
			} else {
				s.telegramAddSaved()
			}
		})
		s.onboardingLink("Choose later", busy, func() { t.finished = true; t.chat = ""; t.note = "" })
	case "done":
		if t.sourceAdded {
			switch {
			case !t.sourceSaved:
				s.onboardingMessage("Source added for this session. The local catalog could not be saved.")
			case t.syncJob != nil:
				s.onboardingMessage("Source added. Indexing your music…")
			default:
				s.onboardingMessage("Your music source has been added to Nada.")
			}
		} else {
			s.onboardingMessage("Add a music source whenever you’re ready.")
		}
		s.onboardingButton("Back to Nada", true, false, s.exitTelegramOnboarding)
	}
}
