package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type tdClient struct {
	id      uintptr
	send    func(uintptr, string)
	receive func(uintptr, float64) string
	destroy func(uintptr)
}
type object = map[string]any
type tgState struct {
	client                         *tdClient
	state, input, chat, note, want string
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
	Code  int
	ID    int64
	Local struct {
		Path     string
		Complete bool `json:"is_downloading_completed"`
	}
	Messages []struct {
		ID      int64
		Content struct {
			Audio struct {
				Title, Performer string
				Duration         int
				FileName         string `json:"file_name"`
				Audio            struct {
					ID   int
					Size int64
				}
			}
		}
	}
}

func (a *app) connect() {
	t := &a.tg
	api, e := strconv.Atoi(os.Getenv("NADA_API_ID"))
	key, ke := base64.StdEncoding.DecodeString(os.Getenv("NADA_DB_KEY"))
	if e != nil || api <= 0 || os.Getenv("NADA_API_HASH") == "" || ke != nil || len(key) != 32 {
		t.note = "Set NADA_API_ID, NADA_API_HASH and NADA_DB_KEY first. See README."
		return
	}
	if a.dir == "" {
		t.note = "Configuration directory unavailable."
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
	*t = tgState{client: cl, state: "Connecting", api: api, hash: os.Getenv("NADA_API_HASH"), key: os.Getenv("NADA_DB_KEY"), files: map[string]int{}, cache: map[string]string{}, tracks: map[string]track{}}
	go func() {
		defer cl.destroy(cl.id)
		for {
			raw := cl.receive(cl.id, 1)
			if raw == "" {
				continue
			}
			var ev tdEvent
			if json.Unmarshal([]byte(raw), &ev) != nil {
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
	t := &a.tg
	cl := t.client
	switch ev.Type {
	case "error":
		if ev.Extra == t.want {
			a.msg = "Audio download failed. Open Telegram settings to retry."
			t.want = ""
		}
		t.note = fmt.Sprintf("Telegram error %d. Check the current step and retry.", ev.Code)
		return
	case "updateAuthorizationState":
		t.state = strings.TrimPrefix(ev.Authorization.Type, "authorizationState")
		t.input = ""
		t.note = ""
		switch t.state {
		case "WaitTdlibParameters":
			dir := filepath.Join(a.dir, "telegram")
			cl.request("setTdlibParameters", "params", object{"api_id": t.api, "api_hash": t.hash, "database_directory": dir, "files_directory": filepath.Join(dir, "cache"), "database_encryption_key": t.key, "use_file_database": true, "use_message_database": false, "system_language_code": "en", "device_model": "Nada Desktop", "application_version": "0.3.5"})
		case "Closed":
			a.disconnect()
		}
	case "user":
		if ev.Extra == "self" {
			cl.request("createPrivateChat", "saved", object{"user_id": ev.ID, "force": false})
		}
	case "chat":
		if ev.Extra == "saved" || ev.Extra == "selected" {
			t.search(ev.ID)
		}
	case "foundChatMessages", "messages":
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
		t.note = fmt.Sprintf("%d audio tracks indexed this session.", len(t.tracks))
	case "file":
		if k := ev.Extra; t.files[k] > 0 && ev.Local.Complete && ev.Local.Path != "" {
			t.cache[k] = ev.Local.Path
			if k == t.want {
				t.want = ""
				a.msg = ""
				a.start(k)
			}
		}
	}
}
func (t *tgState) search(id int64) {
	t.client.request("searchChatMessages", strconv.FormatInt(id, 10), object{"chat_id": id, "limit": 100, "filter": object{"@type": "searchMessagesFilterAudio"}})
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
	a.cancelCrossfade()
	a.invalidateCollections()
	a.metadataDraft = metadataDraft{}
	a.cached = false
	if strings.HasPrefix(a.Last, "tg:") {
		a.close()
		a.Last = ""
		a.artwork = nil
	}
	a.paths = slices.DeleteFunc(a.paths, func(k string) bool {
		if strings.HasPrefix(k, "tg:") {
			delete(a.songs, k)
			return true
		}
		return false
	})
	a.tg = tgState{}
	a.source = ""
	a.syncShuffleOrder()
}
func (s screen) telegram() {
	t := &s.tg
	c := s.c
	s.head("Telegram")
	s.text("Read-only access to your personal audio. Choose a source after signing in.").TextColor(s.mut)
	if t.note != "" {
		s.text(t.note)
	}
	if t.client == nil {
		s.action("Connect Telegram", s.connect)
		return
	}
	switch t.state {
	case "WaitPhoneNumber", "WaitCode", "WaitPassword", "WaitEmailAddress", "WaitEmailCode":
		prompt := map[string]string{"WaitPhoneNumber": "Phone with country code", "WaitCode": "Login code", "WaitPassword": "Two-step password", "WaitEmailAddress": "Email", "WaitEmailCode": "Email code"}[t.state]
		field := ui.TextInput(c, &t.input).Font("Onest").Background(s.soft).TextColor(s.ink).Placeholder(prompt).Height(44)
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
		s.action("Index Saved Messages", func() { t.client.request("getMe", "self", nil) })
		ui.Row(c).Gap(12).Children(func() {
			ui.TextInput(c, &t.chat).Font("Onest").Placeholder("Chat ID or @channel").Grow(1).Background(s.soft).TextColor(s.ink)
			s.action("Index channel", func() {
				name := strings.TrimSpace(t.chat)
				if strings.HasPrefix(name, "@") {
					t.client.request("searchPublicChat", "selected", object{"username": strings.TrimPrefix(name, "@")})
				} else if id, e := strconv.ParseInt(name, 10, 64); e == nil {
					t.search(id)
				} else {
					t.note = "Use a numeric chat ID or @channel."
				}
			})
		})
		s.text("Up to 100 recent audio messages per source. Playback downloads the selected file.")
		s.action("Sign out", func() { t.client.request("logOut", "logout", nil) })
	default:
		s.text(t.state)
	}
	if t.state != "Ready" {
		s.action("Disconnect", func() { t.client.request("close", "close", nil) })
	}
}
