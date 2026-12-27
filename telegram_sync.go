package main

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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// TDLib searchChatMessages returns foundChatMessages with a next cursor
// (zero at exhaustion); each request is capped at 100, and a shorter page
// may still have a continuation. See:
// https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1search_chat_messages.html
// https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1found_chat_messages.html
const (
	tgPageSize           = 100
	tgPagesPerRun        = 5
	tgMaxSources         = 16
	tgMaxRecords         = 20000
	tgCatalogLimit       = 24 << 20
	tgCatalogMagic       = "NADATGC1"
	tgExtraPrefix        = "nada:tg:"
	tgMaxTDID      int64 = (1 << 53) - 1
)

type tdSyncLocal struct {
	Path         string
	Complete     bool  `json:"is_downloading_completed"`
	CanBeDeleted bool  `json:"can_be_deleted"`
	Downloaded   int64 `json:"downloaded_size"`
}

type tdSyncFile struct {
	ID           int
	Size         int64
	ExpectedSize int64 `json:"expected_size"`
	Local        tdSyncLocal
	Remote       struct {
		ID       string
		UniqueID string `json:"unique_id"`
	}
}

type tdSyncContent struct {
	Type  string `json:"@type"`
	Audio struct {
		Title, Performer string
		Duration         int
		FileName         string `json:"file_name"`
		MIMEType         string `json:"mime_type"`
		Audio            tdSyncFile
	}
}

type tdSyncMessage struct {
	ID      int64
	ChatID  int64 `json:"chat_id"`
	Content tdSyncContent
}

type telegramSource struct {
	ID            int64
	Name          string
	Newest        int64
	OlderFrom     int64
	OlderComplete bool
	// If a newer refresh hits its page limit before reaching Newest,
	// resume the saved gap before advancing the high-water mark.
	RefreshFrom int64
	RefreshHigh int64
}

type telegramRecord struct {
	ChatID, MessageID int64
	Track             track
	Size              int64
	UniqueID          string
	RemoteHTTP        bool
	CacheRel          string
	CacheSize         int64
	CacheModified     int64
}

type telegramCatalog struct {
	AutoRefreshMinutes int `json:"autoRefreshMinutes,omitempty"`
	Account            int64
	Sources            []telegramSource
	Records            map[string]telegramRecord
}

type telegramSyncJob struct {
	source  int64
	mode    string // initial, refresh, older
	from    int64
	high    int64
	before  int64
	pages   int
	added   int
	updated int
	extra   string
}

type telegramSyncState struct {
	telegramCacheRemovalState
	telegramCacheReviewState
	telegramAutoState
	accountID           int64
	catalog             telegramCatalog
	syncJob             *telegramSyncJob
	syncQueue           []int64
	serial              uint64
	accountExtra        string
	addExtra            string
	addLabel            string
	addID               int64
	playExtra           string
	playKey             string
	playFileID          int
	downloadOnly        bool
	transferProgress    telegramTransferProgress
	catalogReadOnly     bool
	removeSourceConfirm int64
}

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

func (a *app) telegramReady() {
	t := &a.tg
	if t.client == nil || t.state != "Ready" || t.accountID != 0 || t.accountExtra != "" {
		return
	}
	t.accountExtra = t.syncExtra("account")
	t.note = "Checking the connected account…"
	t.client.request("getMe", t.accountExtra, nil)
}

func (a *app) telegramBindAccount(id int64) {
	t := &a.tg
	if id <= 0 || id > tgMaxTDID {
		t.note = "Telegram did not return a valid account identifier."
		return
	}
	a.cancelTelegramExport()
	t.accountID = id
	catalog, err := loadTGCatalog(a.dir, t.key, id)
	t.catalog = catalog
	// Reopening an existing account restores its saved sources directly.
	if len(catalog.Sources) > 0 || err != nil {
		t.active = false
	}
	t.catalogReadOnly = err != nil
	t.files = map[string]int{} // TDLib numeric file IDs are session-scoped
	t.cache = map[string]string{}
	t.tracks = map[string]track{}
	for k, record := range catalog.Records {
		t.tracks[k] = record.Track
		if path := cachedTGRecordPath(a.dir, record); path != "" {
			t.cache[k] = path
		}
	}
	a.mergeTG()
	t.note = fmt.Sprintf("%d saved sources, %d indexed tracks. Refresh when ready.", len(catalog.Sources), len(catalog.Records))
	if err != nil {
		t.note = "Saved encrypted catalog could not be opened. Existing file retained; changes are session-only."
	}
	a.scheduleTelegramAuto(time.Now())
}

func (a *app) telegramCanRequest() bool {
	t := &a.tg
	if t.client == nil || t.state != "Ready" || t.accountID == 0 {
		t.note = "Connect Telegram and wait for account verification."
		return false
	}
	return true
}

func (a *app) telegramAddSaved() {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.addExtra != "" || t.syncJob != nil {
		t.note = "A source request is already running."
		return
	}
	t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), "Saved Messages", 0
	t.client.request("createPrivateChat", t.addExtra, object{"user_id": t.accountID, "force": false})
}

func (a *app) telegramAddSource(name string) {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.addExtra != "" || t.syncJob != nil {
		t.note = "A source request is already running."
		return
	}
	normalized, err := telegramSourceInput(name)
	if err != nil {
		t.note = err.Error()
		return
	}
	raw := name
	name = normalized
	if strings.HasPrefix(name, "https://t.me/+") {
		t.addExtra, t.addLabel, t.addID = t.syncExtra("invite"), "Private channel", 0
		if t.chat == raw {
			t.chat = ""
		}
		t.client.request("checkChatInviteLink", t.addExtra, object{"invite_link": name})
		return
	}
	if strings.HasPrefix(name, "@") {
		username := strings.TrimPrefix(name, "@")
		if username == "" || len(username) > 64 || strings.IndexFunc(username, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
		}) >= 0 {
			t.note = "Enter a valid @channel username."
			return
		}
		t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), name, 0
		t.client.request("searchPublicChat", t.addExtra, object{"username": username})
	} else if id, err := strconv.ParseInt(name, 10, 64); err == nil && validTGChat(id) {
		t.addExtra, t.addLabel, t.addID = t.syncExtra("source"), name, id
		t.client.request("getChat", t.addExtra, object{"chat_id": id})
	} else {
		t.note = "Use a channel link, @username or chat ID."
	}
}

func (a *app) telegramAcceptSource(id int64, title string) {
	t := &a.tg
	label, expected := t.addLabel, t.addID
	t.addExtra, t.addLabel, t.addID = "", "", 0
	if !validTGChat(id) || expected != 0 && expected != id {
		t.note = "Telegram returned an unexpected chat identifier."
		return
	}
	if source := t.catalog.source(id); source == nil {
		if len(t.catalog.Sources) >= tgMaxSources {
			t.note = "Saved source limit reached."
			return
		}
		name := cleanTGText(title, 300)
		if name == "" || label == "Saved Messages" {
			name = cleanTGText(label, 300)
		}
		t.catalog.Sources = append(t.catalog.Sources, telegramSource{ID: id, Name: name})
		t.note = "Source saved."
		saved := a.telegramPersist()
		if t.active {
			t.sourceAdded, t.sourceSaved = true, saved
			t.chat = ""
		}
	} else if t.active {
		t.sourceAdded, t.sourceSaved = true, !t.catalogReadOnly
		t.chat = ""
	}
	a.telegramRefreshSource(id, false)
}

func (a *app) telegramRefreshAll() {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.syncJob != nil || t.addExtra != "" || len(t.syncQueue) > 0 {
		t.note = "A source request is already running."
		return
	}
	for _, source := range t.catalog.Sources {
		t.syncQueue = append(t.syncQueue, source.ID)
	}
	a.telegramNextSource()
}

func (a *app) telegramNextSource() {
	t := &a.tg
	if len(t.syncQueue) == 0 || t.autoRunning && (t.want != "" || t.cacheRemove != nil) {
		return
	}
	id := t.syncQueue[0]
	t.syncQueue = t.syncQueue[1:]
	a.telegramRefreshSource(id, false)
}

func (a *app) telegramRefreshSource(id int64, older bool) {
	if !a.telegramCanRequest() {
		return
	}
	t := &a.tg
	if t.syncJob != nil || t.addExtra != "" {
		t.note = "A source request is already running."
		return
	}
	src := t.catalog.source(id)
	if src == nil {
		t.note = "Choose a saved audio source first."
		return
	}
	job := &telegramSyncJob{source: id, before: src.Newest, high: src.Newest}
	switch {
	case older:
		if src.OlderComplete || src.OlderFrom == 0 {
			t.note = "No older page is available."
			return
		}
		job.mode, job.from = "older", src.OlderFrom
	case src.Newest == 0 && !src.OlderComplete:
		job.mode = "initial"
	default:
		job.mode, job.from = "refresh", src.RefreshFrom
		job.high = max(job.high, src.RefreshHigh)
	}
	t.syncJob = job
	a.telegramRequestPage()
}

func (a *app) telegramRequestPage() {
	t := &a.tg
	job := t.syncJob
	if job == nil || t.client == nil || t.state != "Ready" || t.accountID == 0 {
		return
	}
	job.extra = t.syncExtra("page")
	t.note = fmt.Sprintf("Indexing audio metadata (%d/%d pages)…", job.pages+1, tgPagesPerRun)
	t.client.request("searchChatMessages", job.extra, object{
		"chat_id": job.source, "query": "", "from_message_id": job.from,
		"offset": 0, "limit": tgPageSize, "filter": object{"@type": "searchMessagesFilterAudio"},
	})
}

func (a *app) telegramRememberCache(key string, record *telegramRecord, local tdSyncLocal) bool {
	if !local.Complete || local.Path == "" {
		return false
	}
	rel, info, ok := checkedTGCache(a.dir, local.Path, record.Size)
	if !ok {
		return false
	}
	prior := a.tg.catalog.Records[key]
	record.CacheRel, record.CacheSize, record.CacheModified = rel, info.Size(), info.ModTime().UnixNano()
	a.tg.cache[key] = filepath.Clean(local.Path)
	if prior.CacheRel != record.CacheRel || prior.CacheSize != record.CacheSize || prior.CacheModified != record.CacheModified {
		a.invalidateTelegramCacheReview()
	}
	return true
}

func (a *app) telegramApplyAudio(m tdSyncMessage) (key string, accepted, added, updated bool) {
	t := &a.tg
	v := m.Content.Audio
	if t.catalog.source(m.ChatID) == nil || !validTGMessage(m.ID) || m.Content.Type != "messageAudio" ||
		!validTGFileID(v.Audio.ID) || v.Audio.Size < 0 {
		return "", false, false, false
	}
	key = telegramTrackKey(m.ChatID, m.ID)
	old, exists := t.catalog.Records[key]
	if !exists && len(t.catalog.Records) >= tgMaxRecords {
		return "", false, false, false
	}
	name := cleanTGText(v.Title, 300)
	if name == "" {
		name = cleanTGText(v.FileName, 300)
	}
	if name == "" {
		name = "Telegram audio"
	}
	remoteID := strings.ToLower(v.Audio.Remote.ID)
	record := telegramRecord{
		ChatID: m.ChatID, MessageID: m.ID, Size: v.Audio.Size,
		UniqueID:   cleanTGText(v.Audio.Remote.UniqueID, 512),
		RemoteHTTP: strings.HasPrefix(remoteID, "http://") || strings.HasPrefix(remoteID, "https://"),
		Track: track{Title: name, Artist: cleanTGText(v.Performer, 300), Album: "Telegram",
			Length: time.Duration(max(0, min(v.Duration, 86400))) * time.Second},
	}
	// Retain a previous cache only when its recorded media identity has
	// not changed and its file passes validation again.
	oldID := t.files[key]
	sameMedia := record.UniqueID != "" && old.UniqueID == record.UniqueID ||
		record.UniqueID == "" && old.UniqueID == "" && old.Track == record.Track && (oldID == 0 || oldID == v.Audio.ID)
	if exists && sameMedia && (old.Size == record.Size || record.Size == 0) {
		if path := cachedTGRecordPath(a.dir, old); path != "" {
			record.CacheRel, record.CacheSize, record.CacheModified = old.CacheRel, old.CacheSize, old.CacheModified
			t.cache[key] = path
		}
	}
	if record.CacheRel == "" {
		delete(t.cache, key)
	}
	a.telegramRememberCache(key, &record, v.Audio.Local)
	t.catalog.Records[key] = record
	if j := a.telegramExportJob; j != nil && j.source.key == key {
		a.cancelTelegramExportIfStale()
	}
	t.files[key] = v.Audio.ID
	t.tracks[key] = record.Track
	return key, true, !exists, exists && old != record
}

func (a *app) telegramFinishPage(next int64, stop, stalled bool) {
	t := &a.tg
	job := t.syncJob
	src := t.catalog.source(job.source)
	if src == nil {
		t.syncJob = nil
		t.syncQueue = nil
		a.telegramAutoFinished(time.Now())
		return
	}
	if !stalled {
		switch job.mode {
		case "initial":
			if stop || job.pages >= tgPagesPerRun {
				src.Newest, src.OlderFrom, src.OlderComplete = job.high, next, next == 0
			}
		case "older":
			src.OlderFrom, src.OlderComplete = next, next == 0
		case "refresh":
			if stop {
				src.Newest, src.RefreshFrom, src.RefreshHigh = job.high, 0, 0
			} else {
				src.RefreshFrom, src.RefreshHigh = next, job.high
			}
		}
	}
	if !stop && !stalled && job.pages < tgPagesPerRun {
		job.from = next
		a.telegramRequestPage()
		return
	}
	t.syncJob = nil
	a.mergeTG()
	t.note = fmt.Sprintf("Indexed %d audio tracks (%d new, %d updated).", len(t.catalog.Records), job.added, job.updated)
	switch {
	case stalled && len(t.catalog.Records) >= tgMaxRecords:
		t.note += " Local catalog track limit reached."
	case stalled:
		t.note += " Stopped at an invalid pagination cursor; retry to continue."
	case !stop && job.pages >= tgPagesPerRun:
		if job.mode == "refresh" {
			t.note += " More new tracks remain; refresh again to continue."
		} else {
			t.note += " Older tracks remain; use Load older."
		}
	}
	a.telegramPersist()
	if len(t.syncQueue) > 0 {
		a.telegramNextSource()
	} else {
		a.telegramAutoFinished(time.Now())
	}
}

func (a *app) telegramHandlePage(ev tdEvent) {
	t := &a.tg
	job := t.syncJob
	if job == nil || ev.Extra != job.extra {
		return
	}
	if ev.Type != "foundChatMessages" && ev.Type != "messages" || len(ev.Messages) > tgPageSize {
		t.note = "Unexpected Telegram audio-index response."
		t.syncJob, t.syncQueue = nil, nil
		a.telegramAutoFinished(time.Now())
		a.mergeTG()
		a.telegramPersist()
		return
	}
	for _, m := range ev.Messages {
		if m.ChatID != job.source {
			t.note = "Telegram returned audio for an unexpected source; refresh stopped."
			t.syncJob, t.syncQueue = nil, nil
			a.telegramAutoFinished(time.Now())
			a.mergeTG()
			a.telegramPersist()
			return
		}
	}
	job.pages++
	reached := false
	minID := int64(0)
	for _, m := range ev.Messages {
		if m.ChatID != job.source || !validTGMessage(m.ID) || m.Content.Type != "messageAudio" {
			continue
		}
		if minID == 0 || m.ID < minID {
			minID = m.ID
		}
		job.high = max(job.high, m.ID)
		if job.mode == "refresh" && m.ID <= job.before {
			reached = true
		}
		_, accepted, added, updated := a.telegramApplyAudio(m)
		if accepted {
			if added {
				job.added++
			}
			if updated {
				job.updated++
			}
		}
	}
	next := ev.NextFrom
	if ev.Type == "messages" && next == 0 && len(ev.Messages) > 0 {
		// Old TDLib result types omit a cursor. Deduplicate the inclusive
		// boundary and stop if it cannot make progress.
		next = minID
	}
	stalled := next < 0 || next > tgMaxTDID || next > 0 && job.from > 0 && next >= job.from
	stop := next == 0 || reached || len(t.catalog.Records) >= tgMaxRecords
	if len(t.catalog.Records) >= tgMaxRecords {
		// Don't advance the high-water mark across tracks we could not
		// store. Report the bound clearly, and preserve indexed entries.
		stalled = true
	}
	a.telegramFinishPage(next, stop, stalled)
}

// A numeric File ID is obtained from a fresh search response or by resolving
// the exact indexed chat/message after reconnect. No media download starts
// until playback asks for that track.
func (a *app) telegramPlaybackPath(key string) (string, bool) {
	return a.requestTelegramTransfer(key, false)
}
func (a *app) requestTelegramTransfer(key string, offline bool) (string, bool) {
	t := &a.tg
	if t.cacheRemove != nil {
		a.msg = "Wait for the selected local cache removal to finish."
		return "", false
	}
	record, exists := t.catalog.Records[key]
	if !exists || t.accountID == 0 {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "Reconnect the Telegram account and refresh this source."
		return "", false
	}
	if path := a.telegramCachedPath(key); path != "" {
		return path, true
	}
	if !a.telegramCanRequest() {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "Reconnect Telegram to download this audio."
		return "", false
	}
	if record.RemoteHTTP {
		if !offline {
			a.pendingPlayback = nil
		}
		a.msg = "This audio points to an external URL; Nada only plays Telegram files."
		return "", false
	}
	if t.want != "" {
		if t.want == key {
			// Keep the selected request and its exact tagged response;
			// explicit Play upgrades offline caching to playback.
			if !offline {
				t.downloadOnly = false
			}
			return "", false
		}
		if offline {
			a.msg = "Finish or cancel the current Telegram download first."
			return "", false
		}
		// Explicit Play of another uncached source wins over offline cache.
		intent := a.pendingPlayback
		a.cancelTelegramTransfer()
		a.pendingPlayback = intent
	}
	t.want, t.playKey, t.downloadOnly = key, key, offline
	t.transferProgress = telegramTransferProgress{}
	if id := t.files[key]; validTGFileID(id) {
		a.telegramRequestDownload(id)
	} else {
		t.playExtra, t.playFileID = t.syncExtra("resolve"), 0
		a.msg = ""
		t.client.request("getMessage", t.playExtra, object{"chat_id": record.ChatID, "message_id": record.MessageID})
	}
	return "", false
}

func (a *app) telegramRequestDownload(id int) {
	t := &a.tg
	if t.client == nil || t.want == "" || t.want != t.playKey || !validTGFileID(id) {
		return
	}
	t.playExtra, t.playFileID = t.syncExtra("download"), id
	t.client.progressFile.Store(int64(id))
	t.transferProgress = telegramTransferProgress{total: t.catalog.Records[t.playKey].Size}
	a.msg = ""
	// Synchronous returns only on success, failure or cancellation; no
	// partial file is ever treated as playable.
	t.client.request("downloadFile", t.playExtra, object{
		"file_id": id, "priority": 16, "offset": 0, "limit": 0, "synchronous": true,
	})
}

func (a *app) telegramPlaybackFail(message string) {
	if !a.tg.downloadOnly {
		a.pendingPlayback = nil
	}
	a.resetTelegramTransfer()
	a.msg = message
}

func (a *app) telegramHandlePlayback(ev tdEvent) {
	t := &a.tg
	key := t.playKey
	if key == "" || t.want != key || ev.Extra != t.playExtra {
		return
	}
	record, exists := t.catalog.Records[key]
	if !exists || t.accountID == 0 {
		a.telegramPlaybackFail("This Telegram audio is no longer indexed.")
		return
	}
	if ev.Type == "error" {
		a.telegramPlaybackFail(fmt.Sprintf("Telegram audio request failed (%d). Refresh the source and retry.", ev.Code))
		return
	}
	if t.playFileID == 0 {
		if ev.Type != "message" || ev.ChatID != record.ChatID || ev.ID != record.MessageID ||
			ev.Content.Type != "messageAudio" {
			a.telegramPlaybackFail("Telegram returned an unexpected audio message.")
			return
		}
		_, accepted, _, _ := a.telegramApplyAudio(tdSyncMessage{ID: ev.ID, ChatID: ev.ChatID, Content: ev.Content})
		if !accepted {
			a.telegramPlaybackFail("This Telegram audio is no longer available.")
			return
		}
		a.mergeTG()
		persisted := a.telegramPersist()
		if a.telegramCachedPath(key) != "" {
			a.completeTelegramTransfer(key, persisted)
		} else if id := t.files[key]; validTGFileID(id) {
			a.telegramRequestDownload(id)
		} else {
			a.telegramPlaybackFail("Could not resolve the Telegram file identifier.")
		}
		return
	}
	if ev.Type != "file" || ev.ID != int64(t.playFileID) || !ev.Local.Complete ||
		record.Size > 0 && ev.Size > 0 && ev.Size != record.Size {
		a.telegramPlaybackFail("Telegram did not return a complete matching audio file.")
		return
	}
	if record.Size == 0 && ev.Size > 0 {
		record.Size = ev.Size
	}
	if !a.telegramRememberCache(key, &record, ev.Local) {
		a.telegramPlaybackFail("Downloaded file is missing or outside Nada's Telegram cache.")
		return
	}
	t.catalog.Records[key] = record
	if j := a.telegramExportJob; j != nil && j.source.key == key {
		a.cancelTelegramExportIfStale()
	}
	persisted := a.telegramPersist()
	a.completeTelegramTransfer(key, persisted)
}

// Tagged extras separate account, source, page and playback requests from
// unrelated TDLib responses. Old responses cannot change a new request,
// add another source, or begin playback after cancellation.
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

func (s screen) telegramSources() {
	t := &s.tg
	c := s.c
	if t.accountID == 0 {
		if t.accountExtra == "" {
			s.action("Retry account check", s.telegramReady)
		}
		return
	}
	busy := t.syncJob != nil || t.addExtra != "" || len(t.syncQueue) > 0
	if len(t.catalog.Sources) == 0 {
		s.text("No saved audio sources.").TextColor(s.mut)
		if busy {
			s.action("Cancel refresh", s.cancelTelegramRefresh)
		}
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		s.text("Saved sources").Font("Onest Bold").Grow(1)
		if !busy {
			s.action("Refresh all", s.telegramRefreshAll)
		} else {
			s.action("Cancel refresh", s.cancelTelegramRefresh)
		}
	})
	counts, cached := map[int64]int{}, map[int64]int{}
	for key, r := range t.catalog.Records {
		counts[r.ChatID]++
		if t.cache[key] != "" {
			cached[r.ChatID]++
		}
	}
	ui.Scroll(c).Grow(1).Basis(0).Gap(8).Children(func() {
		for _, src := range t.catalog.Sources {
			ui.Row(c.Key(fmt.Sprintf("telegram-source:%d", src.ID))).AlignItems(ui.Center).Gap(12).Padding(9, 0).Children(func() {
				ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
					s.text(src.Name).Font("Onest Bold")
					n := counts[src.ID]
					unit := "tracks"
					if n == 1 {
						unit = "track"
					}
					s.text(fmt.Sprintf("%d %s, %d cached", n, unit, cached[src.ID])).FontSize(12).TextColor(s.mut)
				})
				ui.Row(c).Wrap().Gap(8).Children(func() {
					if t.removeSourceConfirm == src.ID {
						s.telegramRemoveSourceRow(src)
						return
					}
					if !busy {
						label := "Refresh"
						if src.RefreshFrom != 0 {
							label = "Continue refresh"
						}
						s.action(label, func() { s.telegramRefreshSource(src.ID, false) })
						if src.OlderFrom != 0 && !src.OlderComplete {
							s.action("Load older", func() { s.telegramRefreshSource(src.ID, true) })
						}
						s.telegramRemoveSourceRow(src)
					}
				})
			})
		}
	})
}

// Called only by an explicit playback cancel/switch. Cancel an actual
// ongoing download, never delete a file/message. Invalidates tagged
// resolve/download responses before TDLib can return their completion.
func (a *app) cancelTelegramPlayback() {
	a.pendingPlayback = nil
	if !a.tg.downloadOnly {
		a.cancelTelegramTransfer()
	}
}
func (a *app) cancelTelegramTransfer() {
	a.pendingPlayback = nil
	t := &a.tg
	id := t.playFileID
	downloading := t.want != "" && t.want == t.playKey && validTGFileID(id)
	a.resetTelegramTransfer()
	if downloading && t.client != nil {
		t.client.request("cancelDownloadFile", t.syncExtra("cancel"), object{"file_id": id, "only_if_pending": false})
	}
}

// A user signing out or disconnecting must not trigger another metadata
// page when an already-sent request finishes. The stale tagged response
// will be consumed without changing the catalog or sending more requests.
func (a *app) cancelTelegramSync() {
	a.cancelTelegramExport()
	a.cancelCacheRemoval()
	a.cancelTelegramCacheReview()
	a.stopTelegramAutoWatch()
	t := &a.tg
	t.autoRunning = false
	t.autoNext = time.Time{}
	t.syncJob, t.syncQueue = nil, nil
	t.accountExtra, t.addExtra, t.addLabel, t.addID = "", "", "", 0
}
