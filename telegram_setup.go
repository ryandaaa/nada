package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A distribution may set its own registered application identity at build
// time. Public source and default builds do not contain credentials.
var telegramAppID, telegramAppHash string

type telegramSetup struct {
	APIID int    `json:"api_id"`
	Hash  string `json:"api_hash"`
	Key   string `json:"database_key"`
}

var errTelegramSetupMissing = errors.New("Telegram setup required")

func validTelegramIdentity(id, hash string) (int, string, bool) {
	i, err := strconv.ParseInt(strings.TrimSpace(id), 10, 32)
	hash = strings.TrimSpace(hash)
	raw, hashErr := hex.DecodeString(hash)
	return int(i), hash, err == nil && i > 0 && hashErr == nil && len(raw) == 16
}

func validTelegramKey(s string) bool {
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(b) == 32 && base64.StdEncoding.EncodeToString(b) == s
}

func telegramSetupPath(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("Telegram configuration directory unavailable")
	}
	return filepath.Join(dir, "telegram-setup", "credentials.json"), nil
}

func telegramSetupDirectory(path string, create bool) error {
	dir := filepath.Dir(path)
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		return errors.New("Telegram setup directory is not private")
	}
	return nil
}

func readTelegramSetup(dir string) (telegramSetup, error) {
	path, err := telegramSetupPath(dir)
	if err != nil {
		return telegramSetup{}, err
	}
	if err = telegramSetupDirectory(path, false); errors.Is(err, os.ErrNotExist) {
		return telegramSetup{}, errTelegramSetupMissing
	} else if err != nil {
		return telegramSetup{}, err
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return telegramSetup{}, errTelegramSetupMissing
	}
	if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		return telegramSetup{}, errors.New("Telegram setup file is not private or regular")
	}
	raw, err := readBoundedRegularFile(path, 4096)
	var v telegramSetup
	if err != nil || json.Unmarshal(raw, &v) != nil {
		return telegramSetup{}, errors.New("Could not read Telegram setup")
	}
	_, _, ok := validTelegramIdentity(strconv.Itoa(v.APIID), v.Hash)
	if !ok || !validTelegramKey(v.Key) {
		return telegramSetup{}, errors.New("Invalid Telegram setup; no new key was generated")
	}
	return v, nil
}

// Never silently replace an existing database key. Existing configurations
// made with the old environment variables need the exact same key.
func telegramExistingDatabase(dir string) (bool, error) {
	if dir == "" {
		return false, errors.New("Telegram configuration directory unavailable")
	}
	path := filepath.Join(dir, "telegram")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("Invalid existing Telegram database directory")
	}
	d, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer d.Close()
	names, err := d.Readdirnames(1)
	if err != nil && len(names) == 0 {
		if errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		// EOF is the ordinary empty directory case.
		if !errors.Is(err, io.EOF) {
			return false, err
		}
	}
	return len(names) > 0, nil
}

func createTelegramSetup(dir, id, hash, previousKey string) (telegramSetup, error) {
	api, hash, ok := validTelegramIdentity(id, hash)
	if !ok {
		return telegramSetup{}, errors.New("Enter a valid API ID and API hash")
	}
	if saved, err := readTelegramSetup(dir); err == nil {
		// Never replace setup or change the key underneath the existing DB.
		if saved.APIID != api || !strings.EqualFold(saved.Hash, hash) ||
			previousKey != "" && previousKey != saved.Key {
			return telegramSetup{}, errors.New("A different Telegram setup already exists")
		}
		return saved, nil
	} else if !errors.Is(err, errTelegramSetupMissing) {
		return telegramSetup{}, err
	}
	hasDB, err := telegramExistingDatabase(dir)
	if err != nil {
		return telegramSetup{}, err
	}
	key := strings.TrimSpace(previousKey)
	if key == "" {
		if hasDB {
			return telegramSetup{}, errors.New("Enter the existing database key to preserve your Telegram data")
		}
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return telegramSetup{}, errors.New("Could not generate database key")
		}
		key = base64.StdEncoding.EncodeToString(b)
	}
	if !validTelegramKey(key) {
		return telegramSetup{}, errors.New("Invalid database key")
	}
	v := telegramSetup{APIID: api, Hash: hash, Key: key}
	path, err := telegramSetupPath(dir)
	if err != nil {
		return telegramSetup{}, err
	}
	if err = telegramSetupDirectory(path, true); err != nil {
		return telegramSetup{}, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".setup-*")
	if err != nil {
		return telegramSetup{}, err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(v); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return telegramSetup{}, err
	}
	// Atomic no-clobber publication; a second process can't overwrite keys.
	if err = os.Link(f.Name(), path); err != nil {
		return telegramSetup{}, errors.New("Could not save private Telegram setup")
	}
	return v, nil
}

// Explicit legacy environment configuration remains supported. Incomplete
// settings never silently fall back to another account or database key.
func telegramConnectionSetup(dir string) (telegramSetup, error) {
	id, hash, key := strings.TrimSpace(os.Getenv("NADA_API_ID")), strings.TrimSpace(os.Getenv("NADA_API_HASH")), strings.TrimSpace(os.Getenv("NADA_DB_KEY"))
	saved, err := readTelegramSetup(dir)
	if err == nil {
		// A partial legacy environment may still match the saved setup;
		// reject conflicting keys or app identities instead of changing them.
		if id != "" && id != strconv.Itoa(saved.APIID) || hash != "" && !strings.EqualFold(hash, saved.Hash) || key != "" && key != saved.Key {
			return telegramSetup{}, errors.New("Telegram environment conflicts with the saved setup")
		}
		return saved, nil
	}
	if !errors.Is(err, errTelegramSetupMissing) {
		return telegramSetup{}, err
	}
	api, hash, ok := validTelegramIdentity(id, hash)
	if ok && validTelegramKey(key) {
		return telegramSetup{api, hash, key}, nil
	}
	return telegramSetup{}, errTelegramSetupMissing
}

func (a *app) clearTelegramSetupDraft() {
	t := &a.tg
	t.setupOpen, t.setupExisting = false, false
	t.setupID, t.setupHash, t.setupKey = "", "", ""
}

func (a *app) beginTelegramSetup() {
	t := &a.tg
	hasDB, err := telegramExistingDatabase(a.dir)
	if err != nil {
		t.note = err.Error()
		return
	}
	t.setupOpen = true
	t.setupExisting = hasDB
	t.setupID = strings.TrimSpace(os.Getenv("NADA_API_ID"))
	t.setupHash = strings.TrimSpace(os.Getenv("NADA_API_HASH"))
	t.setupKey = strings.TrimSpace(os.Getenv("NADA_DB_KEY"))
	if t.setupID == "" && t.setupHash == "" {
		t.setupID, t.setupHash = telegramAppID, telegramAppHash
	}
	t.note = ""
}

func (a *app) saveTelegramSetup() {
	t := &a.tg
	v, err := createTelegramSetup(a.dir, t.setupID, t.setupHash, t.setupKey)
	if err != nil {
		t.note = err.Error()
		return
	}
	a.clearTelegramSetupDraft()
	a.connectTelegramWith(v)
}

func (s screen) telegramSetupView() {
	c, t := s.c, &s.tg
	ui.Column(c).Gap(10).MaxWidth(540).Children(func() {
		ui.TextInput(c.Key("telegram-api-id"), &t.setupID).Label("Telegram API ID").Placeholder("API ID").Font("Onest").Background(s.soft).TextColor(s.ink).Height(44).Radius(12).AutoFocus()
		ui.TextInput(c.Key("telegram-api-hash"), &t.setupHash).Label("Telegram API hash").Placeholder("API hash").Password().Font("Onest").Background(s.soft).TextColor(s.ink).Height(44).Radius(12)
		if t.setupExisting || t.setupKey != "" {
			ui.TextInput(c.Key("telegram-db-key"), &t.setupKey).Label("Existing Telegram database key").Placeholder("Existing database key").Password().Font("Onest").Background(s.soft).TextColor(s.ink).Height(44).Radius(12)
		}
		s.text("Saved in your private local configuration.").FontSize(12).TextColor(s.mut)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			s.action("Get API credentials", func() {
				if s.win == nil {
					return
				}
				if err := mygo.Shell.OpenExternal("https://my.telegram.org/apps"); err != nil {
					t.note = fmt.Sprintf("Could not open Telegram: %v", err)
				}
			})
			s.action("Cancel", func() { s.clearTelegramSetupDraft(); t.note = "" })
			s.option("Save and connect", true, s.saveTelegramSetup)
		})
	})
}
