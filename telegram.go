package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type tdClient struct {
	progressFile atomic.Int64
	id           uintptr
	send         func(uintptr, string)
	receive      func(uintptr, float64) string
	destroy      func(uintptr)
}
type object = map[string]any
type tgState struct {
	telegramSyncState
	client                         *tdClient
	state, input, chat, note, want string
	setupOpen, setupExisting       bool
	setupID, setupHash, setupKey   string
	files                          map[string]int
	cache                          map[string]string
	tracks                         map[string]track
	api                            int
	hash, key                      string
}

func (t *tdClient) request(kind, extra string, data object) {
	if data == nil {
		data = object{}
	}
	data["@type"] = kind
	data["@extra"] = extra
	b, _ := json.Marshal(data)
	t.send(t.id, string(b))
}

type tdEvent struct {
	Type          string `json:"@type"`
	Extra         string `json:"@extra"`
	Authorization struct {
		Type string `json:"@type"`
	} `json:"authorization_state"`
	Code          int
	ID            int64
	Title         string
	ChatID        int64 `json:"chat_id"`
	AccessibleFor int   `json:"accessible_for"`
	Size          int64
	Local         tdSyncLocal
	File          tdSyncFile
	Content       tdSyncContent
	Messages      []tdSyncMessage
	NextFrom      int64 `json:"next_from_message_id"`
}

func (a *app) connect() {
	t := &a.tg
	if t.client != nil {
		return
	}
	if !telegramSupported() {
		t.note = "Telegram is unavailable on this build."
		return
	}
	v, err := telegramConnectionSetup(a.dir)
	if errors.Is(err, errTelegramSetupMissing) {
		// A registered distribution identity enables phone-only onboarding.
		if id, hash, ok := validTelegramIdentity(telegramAppID, telegramAppHash); ok &&
			os.Getenv("NADA_API_ID") == "" && os.Getenv("NADA_API_HASH") == "" && os.Getenv("NADA_DB_KEY") == "" {
			hasDB, dbErr := telegramExistingDatabase(a.dir)
			if dbErr == nil && !hasDB {
				v, err = createTelegramSetup(a.dir, strconv.Itoa(id), hash, "")
				if err == nil {
					a.connectTelegramWith(v)
					return
				}
			}
		}
		a.beginTelegramSetup()
		return
	}
	if err != nil {
		t.note = err.Error()
		return
	}
	a.connectTelegramWith(v)
}

func (a *app) connectTelegramWith(v telegramSetup) {
	t := &a.tg
	if t.client != nil {
		return
	}
	var e error
	if a.dir == "" {
		t.note = "Configuration directory unavailable."
		return
	}
	if _, e = telegramExistingDatabase(a.dir); e != nil {
		t.note = e.Error()
		return
	}
	if e = os.MkdirAll(filepath.Join(a.dir, "telegram"), 0700); e != nil {
		t.note = e.Error()
		return
	}
	cl, e := openTD()
	if e != nil {
		t.note = e.Error()
		return
	}
	a.cancelTelegramExport()
	*t = tgState{client: cl, state: "Connecting", api: v.APIID, hash: v.Hash, key: v.Key, files: map[string]int{}, cache: map[string]string{}, tracks: map[string]track{}}
	go func() {
		defer cl.destroy(cl.id)
		var lastProgress time.Time
		var lastProgressID int
		for {
			raw := cl.receive(cl.id, 1)
			if raw == "" {
				continue
			}
			var ev tdEvent
			if json.Unmarshal([]byte(raw), &ev) != nil {
				continue
			}
			if ev.Type == "updateFile" {
				id := ev.File.ID
				if id <= 0 || int64(id) != cl.progressFile.Load() {
					continue
				}
				now := time.Now()
				if id == lastProgressID && now.Sub(lastProgress) < 150*time.Millisecond && !ev.File.Local.Complete {
					continue
				}
				lastProgress, lastProgressID = now, id
				mygo.RunOnMain(func() {
					if a.tg.client == cl && a.updateTelegramTransfer(ev.File, now) {
						a.refresh()
					}
				})
				continue
			}
			if ev.Type != "updateAuthorizationState" && ev.Extra == "" {
				continue
			}
			mygo.RunOnMain(func() {
				if a.tg.client == cl {
					a.handleTD(ev)
					a.refresh()
				}
			})
			if ev.Authorization.Type == "authorizationStateClosed" {
				return
			}
		}
	}()
}
func (a *app) handleTD(ev tdEvent) {
	if ev.Type == "updateFile" {
		a.updateTelegramTransfer(ev.File, time.Now())
		return
	}
	if a.handleTelegramSync(ev) {
		return
	}
	t := &a.tg
	cl := t.client
	switch ev.Type {
	case "error":
		if ev.Extra == t.want {
			a.telegramPlaybackFail("Audio download failed. Open Telegram settings to retry.")
		}
		t.note = fmt.Sprintf("Telegram error %d. Check the current step and retry.", ev.Code)
		return
	case "updateAuthorizationState":
		t.state = strings.TrimPrefix(ev.Authorization.Type, "authorizationState")
		if t.state != "Ready" {
			a.cancelTelegramExport()
		}
		t.input = ""
		t.note = ""
		switch t.state {
		case "WaitTdlibParameters":
			dir := filepath.Join(a.dir, "telegram")
			cl.request("setTdlibParameters", "params", object{"api_id": t.api, "api_hash": t.hash, "database_directory": dir, "files_directory": filepath.Join(dir, "cache"), "database_encryption_key": t.key, "use_file_database": true, "use_message_database": true, "use_chat_info_database": true, "use_secret_chats": false, "system_language_code": "en", "device_model": "Nada Desktop", "application_version": "0.3.33"})
		case "Ready":
			a.telegramReady()
		case "Closed":
			a.disconnect()
		}
	case "foundChatMessages", "messages":
		if t.client != nil {
			return
		}
		for _, m := range ev.Messages {
			v := m.Content.Audio
			if v.Audio.ID == 0 {
				continue
			}
			name := v.Title
			if name == "" {
				name = v.FileName
			}
			k := "tg:" + ev.Extra + ":" + strconv.FormatInt(m.ID, 10)
			t.files[k] = v.Audio.ID
			t.tracks[k] = track{Title: name, Artist: v.Performer, Album: "Telegram", Length: time.Duration(v.Duration) * time.Second}
		}
		a.mergeTG()
	}
}

func (a *app) mergeTG() {
	a.cached = false
	for k, v := range a.tg.tracks {
		if _, ok := a.songs[k]; !ok {
			a.paths = append(a.paths, k)
		}
		a.setOriginalTrack(k, v)
	}
	a.rememberLibrary(time.Now())
	a.invalidateCollections()
}
func (a *app) disconnect() {
	a.cancelTelegramExport()
	a.cancelTelegramCacheReview()
	a.stopTelegramAutoWatch()
	a.cancelCrossfade()
	a.invalidateCollections()
	a.metadataDraft = metadataDraft{}
	a.cached = false
	if strings.HasPrefix(a.Last, "tg:") {
		a.close()
		a.Last = ""
		a.Position = 0
		a.lyrics = nil
		a.lyricsTimed = false
		a.tint = ui.Transparent
		a.artwork = nil
	}
	a.paths = slices.DeleteFunc(a.paths, func(k string) bool {
		if strings.HasPrefix(k, "tg:") {
			delete(a.songs, k)
			delete(a.metadataBase, k)
			return true
		}
		return false
	})
	if a.tg.client != nil {
		a.tg.client.progressFile.Store(0)
	}
	a.tg = tgState{}
	a.source = ""
	a.syncShuffleOrder()
	a.save()
}
func (s screen) telegram() {
	t := &s.tg
	c := s.c
	s.head("Telegram")
	if t.note != "" {
		s.text(t.note)
	}
	if t.client == nil {
		if t.setupOpen {
			s.telegramSetupView()
		} else if telegramSupported() {
			s.action("Connect Telegram", s.connect)
		} else {
			s.text("Telegram unavailable on this build").TextColor(s.mut)
		}
		return
	}
	switch t.state {
	case "WaitPhoneNumber", "WaitCode", "WaitPassword", "WaitEmailAddress", "WaitEmailCode":
		prompt := map[string]string{"WaitPhoneNumber": "Phone with country code", "WaitCode": "Login code", "WaitPassword": "Two-step password", "WaitEmailAddress": "Email", "WaitEmailCode": "Email code"}[t.state]
		field := ui.TextInput(c, &t.input).Font("Onest").Background(s.soft).TextColor(s.ink).Placeholder(prompt).Height(44).Radius(18).Padding(0, 14).BorderWidth(0)
		if t.state != "WaitPhoneNumber" && t.state != "WaitEmailAddress" {
			field.Password()
		}
		s.action("Continue", func() {
			v := t.input
			t.input = ""
			t.note = ""
			switch t.state {
			case "WaitPhoneNumber":
				t.client.request("setAuthenticationPhoneNumber", "auth", object{"phone_number": v})
			case "WaitCode":
				t.client.request("checkAuthenticationCode", "auth", object{"code": v})
			case "WaitPassword":
				t.client.request("checkAuthenticationPassword", "auth", object{"password": v})
			case "WaitEmailAddress":
				t.client.request("setAuthenticationEmailAddress", "auth", object{"email_address": v})
			case "WaitEmailCode":
				t.client.request("checkAuthenticationEmailCode", "auth", object{"code": object{"@type": "emailAddressAuthenticationCode", "code": v}})
			}
		})
	case "Ready":
		if t.accountID != 0 {
			ui.Row(c).Wrap().Gap(10).Children(func() { s.action("Add Saved Messages", s.telegramAddSaved) })
			ui.Row(c).Gap(12).Children(func() {
				ui.TextInput(c, &t.chat).Label("Telegram chat source").Font("Onest").Placeholder("Channel link, @username or chat ID").Grow(1).Height(42).Radius(21).Padding(0, 14).BorderWidth(0).Background(s.soft).TextColor(s.ink)
				s.action("Add source", func() { s.telegramAddSource(t.chat) })
			})
		}
		s.telegramAutoOptions()
		if t.accountID != 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				s.text("Downloaded audio").Grow(1).FontSize(13)
				s.action("Review cache", s.openTelegramCacheReview)
			})
		}
		s.telegramSources()
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			s.action("Sign out", func() { s.cancelTelegramTransfer(); s.cancelTelegramSync(); t.client.request("logOut", "logout", nil) })
		})

	default:
		s.text(t.state)
	}
	if t.state != "Ready" {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			s.action("Disconnect", func() { s.cancelTelegramTransfer(); s.cancelTelegramSync(); t.client.request("close", "close", nil) })
		})
	}
}
