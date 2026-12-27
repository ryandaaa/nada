package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

func telegramTrackKey(chat, message int64) string {
	return "tg:" + strconv.FormatInt(chat, 10) + ":" + strconv.FormatInt(message, 10)
}

func validTGChat(id int64) bool    { return id != 0 && id >= -tgMaxTDID && id <= tgMaxTDID }
func validTGMessage(id int64) bool { return id > 0 && id <= tgMaxTDID }
func validTGFileID(id int) bool    { return id > 0 && int64(id) <= 2147483647 }

func cleanTGText(s string, limit int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
	runes := []rune(s)
	if len(runes) > limit {
		s = string(runes[:limit])
	}
	return s
}

func (c *telegramCatalog) source(id int64) *telegramSource {
	for i := range c.Sources {
		if c.Sources[i].ID == id {
			return &c.Sources[i]
		}
	}
	return nil
}

func newTGCatalog(account int64) telegramCatalog {
	return telegramCatalog{Account: account, Records: map[string]telegramRecord{}}
}

// Derive separate encryption and opaque account-filename keys from the
// existing 32-byte TDLib database key. Credentials/remote file IDs aren't
// written to this catalog, and catalogs cannot be loaded by another account.
func tgCatalogSecret(encoded string, account int64) (cipher.AEAD, string, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 || account <= 0 || account > tgMaxTDID {
		return nil, "", errors.New("invalid Telegram catalog key or account")
	}
	id := strconv.FormatInt(account, 10)
	derive := func(label string) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("Nada Telegram catalog v1/" + label + "/" + id))
		return mac.Sum(nil)
	}
	block, err := aes.NewCipher(derive("encryption"))
	if err != nil {
		return nil, "", err
	}
	gcm, err := cipher.NewGCM(block)
	return gcm, "catalog-" + hex.EncodeToString(derive("filename")[:16]) + ".bin", err
}

func tgCatalogPath(dir, encoded string, account int64) (cipher.AEAD, string, error) {
	if dir == "" {
		return nil, "", errors.New("Telegram configuration directory unavailable")
	}
	gcm, name, err := tgCatalogSecret(encoded, account)
	if err != nil {
		return nil, "", err
	}
	return gcm, filepath.Join(dir, "telegram", name), nil
}

func validateTGCatalog(c telegramCatalog, account int64) error {
	if c.Account != account || len(c.Sources) > tgMaxSources || len(c.Records) > tgMaxRecords || !validTGAutoMinutes(c.AutoRefreshMinutes) {
		return errors.New("invalid Telegram catalog")
	}
	seen := map[int64]bool{}
	for _, source := range c.Sources {
		if !validTGChat(source.ID) || seen[source.ID] || source.Newest < 0 || source.Newest > tgMaxTDID ||
			source.OlderFrom < 0 || source.OlderFrom > tgMaxTDID || source.RefreshFrom < 0 || source.RefreshFrom > tgMaxTDID ||
			source.RefreshHigh < 0 || source.RefreshHigh > tgMaxTDID {
			return errors.New("invalid saved Telegram source")
		}
		seen[source.ID] = true
	}
	for key, record := range c.Records {
		if !seen[record.ChatID] || !validTGMessage(record.MessageID) || key != telegramTrackKey(record.ChatID, record.MessageID) ||
			record.Size < 0 || record.CacheSize < 0 || len(record.CacheRel) > 4096 || len(record.UniqueID) > 1024 {
			return errors.New("invalid saved Telegram track")
		}
	}
	return nil
}

func loadTGCatalog(dir, encoded string, account int64) (telegramCatalog, error) {
	empty := newTGCatalog(account)
	gcm, path, err := tgCatalogPath(dir, encoded, account)
	if err != nil {
		return empty, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > tgCatalogLimit {
		return empty, errors.New("invalid Telegram catalog file")
	}
	f, err := os.Open(path)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, tgCatalogLimit+1))
	if err != nil || len(raw) > tgCatalogLimit || !strings.HasPrefix(string(raw[:min(len(raw), len(tgCatalogMagic))]), tgCatalogMagic) {
		return empty, errors.New("could not read Telegram catalog")
	}
	header := len(tgCatalogMagic) + gcm.NonceSize()
	if len(raw) < header+gcm.Overhead() {
		return empty, errors.New("invalid Telegram catalog")
	}
	plain, err := gcm.Open(nil, raw[len(tgCatalogMagic):header], raw[header:], []byte(tgCatalogMagic))
	if err != nil {
		return empty, errors.New("could not decrypt Telegram catalog")
	}
	var catalog telegramCatalog
	if err := json.Unmarshal(plain, &catalog); err != nil {
		return empty, errors.New("invalid Telegram catalog contents")
	}
	if err := validateTGCatalog(catalog, account); err != nil {
		return empty, err
	}
	if catalog.Records == nil {
		catalog.Records = map[string]telegramRecord{}
	}
	return catalog, nil
}

func saveTGCatalog(dir, encoded string, catalog telegramCatalog) error {
	if err := validateTGCatalog(catalog, catalog.Account); err != nil {
		return err
	}
	gcm, path, err := tgCatalogPath(dir, encoded, catalog.Account)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(catalog)
	if err != nil || len(plain)+gcm.NonceSize()+gcm.Overhead()+len(tgCatalogMagic) > tgCatalogLimit {
		return errors.New("Telegram catalog size limit reached")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	out := append([]byte(tgCatalogMagic), nonce...)
	out = gcm.Seal(out, nonce, plain, []byte(tgCatalogMagic))
	dir = filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return errors.New("Telegram catalog destination is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(dir, ".catalog-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(out); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Never trust a TDLib-supplied path or a saved relative path blindly.
// Allow only nonempty regular files beneath our selected cache directory,
// reject traversal and every nested symlink, and check expected size.
func checkedTGCache(dir, path string, expectedSize int64) (string, os.FileInfo, bool) {
	if dir == "" || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", nil, false
	}
	base, err := filepath.Abs(filepath.Join(dir, "telegram", "cache"))
	if err != nil {
		return "", nil, false
	}
	rel, err := filepath.Rel(base, filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil, false
	}
	if st, err := os.Lstat(base); err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", nil, false
	}
	current := base
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", nil, false
		}
		if current != filepath.Join(base, rel) && !info.IsDir() {
			return "", nil, false
		}
	}
	info, err := os.Lstat(current)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 ||
		expectedSize > 0 && info.Size() != expectedSize {
		return "", nil, false
	}
	return rel, info, true
}

func cachedTGRecordPath(dir string, record telegramRecord) string {
	if record.CacheRel == "" || filepath.IsAbs(record.CacheRel) || record.CacheSize <= 0 {
		return ""
	}
	path, err := filepath.Abs(filepath.Join(dir, "telegram", "cache", record.CacheRel))
	if err != nil {
		return ""
	}
	rel, info, ok := checkedTGCache(dir, path, record.CacheSize)
	if !ok || rel != record.CacheRel || info.ModTime().UnixNano() != record.CacheModified ||
		record.Size > 0 && info.Size() != record.Size {
		return ""
	}
	return path
}

func (a *app) telegramCachedPath(key string) string {
	t := &a.tg
	if t.accountID == 0 {
		return ""
	}
	record, ok := t.catalog.Records[key]
	if !ok {
		return ""
	}
	path := cachedTGRecordPath(a.dir, record)
	if path == "" {
		delete(t.cache, key)
	} else {
		t.cache[key] = path
	}
	return path
}

func (a *app) telegramPersist() bool {
	t := &a.tg
	if t.catalogReadOnly {
		t.note += " Saved catalog is read-only; changes are session-only."
		return false
	}
	if err := saveTGCatalog(a.dir, t.key, t.catalog); err != nil {
		t.note += " Could not save the encrypted local catalog."
		return false
	}
	return true
}

func (t *tgState) syncExtra(kind string) string {
	t.serial++
	return tgExtraPrefix + kind + ":" + strconv.FormatUint(t.serial, 10)
}
