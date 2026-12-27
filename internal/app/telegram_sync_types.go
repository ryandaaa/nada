package app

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
