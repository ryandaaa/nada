package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"nada/internal/media"
	"os"
	"time"
)

type track struct {
	AlbumArtist          string
	Disc, Number         int
	Gain                 media.ReplayGain
	Genre                string
	Year                 int
	Quality              [3]string
	Title, Artist, Album string
	Length               time.Duration
}
type playlist struct {
	SmartQuery  string `json:",omitempty"`
	Name, Cover string
	Songs       []string
	Offset      float64
}
type settings struct {
	CueMarkers map[string]cueTrackMarkers `json:",omitempty"`
	spectrumSettings
	equalizerSettings
	crossfadeSettings
	gaplessSettings
	RepeatMode   string
	ShuffleOrder []string
	playbackSettings
	Descriptions                map[string]string
	MetadataOverrides           map[string]metadataOverride
	DisableFolderWatch          bool
	ReplayGainMode              string
	Stats                       map[string]listenStat
	History                     []listenEvent
	LyricImports                map[string]string
	LyricOffsets                map[string]int
	QueueCleared                bool
	LooseFiles                  []string
	Zoom                        float32
	PanelWidth                  float32
	LastList                    string
	ThemeMode                   string
	CanvasMode                  string
	NoOnlineArt                 bool
	Root                        string
	AdditionalRoots             []string `json:",omitempty"`
	Dark, Slim, Shuffle, Repeat bool
	Volume                      float64
	Likes                       map[string]bool
	Lists                       []playlist
	Recent, Queue               []string
	Last                        string
	Position                    time.Duration
}
type app struct {
	lrclibState
	playlistToolsState
	cueMarkerState
	telegramExportState
	miniPlayerState
	spectrumPlaybackState
	smartPlaylistState
	abLoopState
	appStateWriter
	queueViewCache
	searchEpoch uint64
	statsEpoch  uint64
	libraryHealthState
	artworkLoader
	stateStore stateStore
	audioEQ    *equalizerControl
	crossfadeState
	gapless         *gaplessPlayback
	queueEpoch      uint64
	pendingPlayback *playbackIntent
	uiState
	lyrics       []line
	lyricsTimed  bool
	lyricManual  bool
	lyricMessage string
	tint         ui.Color
	trackKey     visibleTrackKey
	visibleKeys  []string
	cached       bool
	tg           tgState
	source       string
	publish      func()
	mediaSeeked  func(time.Duration)
	immersive    bool
	artwork      ui.ImageSource
	lastSave     time.Time
	settings
	dir, page, query, msg, draft, pick string
	win                                *mygo.Window
	songs                              map[string]track
	paths                              []string
	list                               ui.ListState
	player                             *audio.Player
	file                               *os.File
	playerSource                       os.FileInfo // identity captured from the actual stream descriptor
	playlistCovers                     playlistCoverCache
	generation                         int
	watcher                            *libraryWatcher
	explicitTracks                     map[string]track
	explicitTrackInfo                  map[string]os.FileInfo
	openingFiles                       bool
	pendingOpen                        []string
	pendingOpenPlay                    bool
	scanning                           bool
	unsupportedAudio                   int
	scanDiagnostics                    libraryScanDiagnostics
	libraryRootStatuses                []libraryRootStatus
}
