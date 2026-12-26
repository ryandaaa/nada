# nada

Native desktop player built with Go and MyGo. Current source milestone: 0.3.21. Onest is embedded. The sidebar wordmark and launcher initial are custom SVG outlines.

![Nada home](docs/screens/18-Light.png)

## Debian 13 amd64

For a local Debian package you already have, run `sudo apt install ./nada_VERSION_amd64.deb`. Source checks do not publish packages or releases. Launch Nada from GNOME or run `nada`. The first scan uses ~/Music. Add up to eight folders using the Library folder button, Settings → Library, or a directory argument. The first configured folder remains the primary source; removing one removes library membership, not files. A single optional watcher indexes changes and private per-folder metadata caches speed up startup; Refresh re-reads tags.

If building from a checkout, install Go 1.27.3 or later and run

```sh
go mod verify
go test ./...
go build -o nada .
./nada "$HOME/Music"
```

Run `sh packaging/debian.sh` on Debian to build the package in dist. The Linux desktop backend uses GTK 3. Playback uses PulseAudio or ALSA. No web engine is used for the UI.

## Listening

- Categorized Settings for Appearance, Playback, Library, Privacy and Shortcuts. Native command palette can jump to Playback settings.
- Experimental five-band equalizer (80 Hz, 250 Hz, 1 kHz, 4 kHz, 10 kHz, ±12 dB, Flat/Bass/Vocal/Treble). Actual per-stream PCM biquad filters, conservative headroom, bit-exact disabled bypass, live changes after the decoder buffer. Off by default.
- Library backup (.nadabackup): import/export a bounded local portable document with playlists/descriptions/likes and local metadata/artwork/imported lyrics. Merge preserves existing data, matches indexed files by unique root-relative path across configured sources, skips and reports ambiguous matches, and previews the merge. Audio, Telegram data, history and absolute library root are excluded.
- Explicit Open files, desktop Open With and single-instance handoff support. Up to 256 explicitly chosen standalone local tracks can be retained outside the watched music folders. Native desktop file dialogs and IPC still need physical verification.


- Mature queue: repeat Off/All/One, persisted shuffle permutation without repeats within a cycle, original queue order retained on unshuffle, reorder only upcoming tracks, clear and undo without losing later additions. Off stops after the final track. Previous restarts the current track after three seconds. Save queue creates a static playlist from the current plus available upcoming tracks in actual playback order, without restarting playback or altering the queue; already played and repeat wraps are excluded.
- A–B practice loop: temporarily mark a track-relative start/end in the expanded waveform, replay a real native decoder segment (minimum 250ms), clear on outside seek, skip, repeat or sleep activation. Works paused and at 0.75x in native clock tests; not persisted.
- Explicit Telegram offline download, real byte/speed progress and cancellation; selecting the same track for play promotes that transfer, and stale completions never autoplay. Full download only, no progressive streaming.
- Save a structured search as a custom smart playlist. The rule updates with your library; playback and M3U export take a snapshot. Portable Nada backup preserves the rule without media or account data.
- Additional local codecs: AIFF/AIFC integer PCM (8/16/24/32-bit mono/stereo, NONE/twos/sowt) and ALAC/FLAC in nonfragmented M4A. Unsupported AAC/Opus and compressed AIFC are not advertised as supported; invalid new-format files are skipped and cached by stat.
- Unicode-aware search: multiword terms, quoted phrases and metadata filters such as `artist:"Name"`, `genre:ambient`, `year:2025`, `format:flac`, `source:telegram`, `liked:yes`.
- On-demand Library health review: bounded SHA-256 and size checks distinguish exact duplicate files from possible artist/title matches; no deletion or media modification.
- Experimental opt-in gapless lossless playback: 2–12 compatible local WAV/FLAC tracks, one continuous decoded PCM timeline at 1×. Track-relative seek, history and queue edits remain independent; incompatible formats, DSP, shuffle/repeat and sleep timers use normal transitions. Physical audio output not yet verified.
- Experimental crossfade (Off by default, 2–10 seconds) overlaps two actual streams with complementary gains and promotes the already playing next track. Only local or cached, sufficiently long tracks at 1×, repeat/shuffle/sleep off; normal transitions otherwise. Not sample-exact gapless.
- Optional real decoded waveform in the Now Playing/Track details panel. Expand on demand; local/cached audio only, bounded analysis and cache. Seek the current track or preview another without playback.
- Local lyrics support timed LRC and plain TXT sidecars or import a user-selected file; sync delay adjustment in 250 ms increments, follow toggle, and click to seek timed lines. No online lyric requests.
- Track menu includes metadata edit, copy track name/path and show in folder for available local/cached files.


- Browse Folders and Genres, or Artists and Albums, grouped by artist/album artist (so identically named albums by different artists stay separate); albums use disc/track order when tagged. Search collections or open a group and play its visible tracks. Local artwork only.
- Import local M3U/M3U8 playlists from Home or New playlist. Export a playlist from its menu. Relative, absolute and local file URI paths are matched only to indexed local tracks. Network URLs and Telegram entries are never fetched or exported; unavailable and duplicate counts are reported.
- Ctrl+K opens a native searchable command palette, Ctrl+F opens Search, Space (outside text fields) or Ctrl+Space toggles playback, Ctrl+Shift+Left/Right changes tracks, Alt+Left/Right seeks 10 seconds, Ctrl+Up/Down adjusts volume, Ctrl+M mutes, Ctrl+J opens Queue, Ctrl+L opens Now Playing, Ctrl+, opens Settings, F11 toggles immersive mode and Ctrl+Z undoes a recent removal. On macOS the corresponding Command shortcuts are supported.
- Listening history preserves up to 2,000 playback starts, grouped by local date, with search and an explicit clear action. It is not a listening-time metric.
- Playback speed from 0.5× to 2×, optional pitch preservation, stereo pan with center reset; MPRIS Rate reflects actual playback rate. Use the operating system to choose an audio output; a device picker is not implemented.


- Configured music folders are checked every five seconds by a single incremental scanner; unchanged files are not decoded again. Disable automatic watching in Settings. Offline folders retain the last valid metadata and playlist/queue references; offline tracks remain visible but are skipped for playback. Reconnect the original location, or explicitly confirm a replacement if its identity changed. No audio files are moved or deleted.
- Home has local smart playlists: Recently added (first indexed), Most played (playback starts since this version), Never played and Recently played. No listening analytics leave Nada.
- Edit title, artist, album, album artist, disc number, track number, genre, year and artwork in the Track details panel. Multi-select to apply shared fields. Overrides are saved only in the local Nada config; original audio and images are untouched. Reset restores original tags.
- Playback settings support ReplayGain Track or Album (tag-based, with peak cap; no automatic analysis). Missing tags remain unchanged. Sleep timer has minute presets or end-of-track; hover over the seek bar for a timestamp. Undo is available after removing a track from a playlist or queue. Saved queue clearing, seek position and volume survive restart.

 
- Settings controls theme, interface scaling, and canvas color. Choose Artwork for an automatic cover-derived canvas or a static Mist, Sage, Lavender, Rose, Peach, or Sky preset. The main and playback surfaces stay neutral. Small windows cap zoom to keep controls accessible. Native title bar colors depend on desktop support.
- Selecting a track opens a separate Track details panel without interrupting playback. Now Playing scroll indicators are hidden, while wheel/trackpad and keyboard scrolling remain available. Library sources use a split dropdown with a keyboard-accessible list. Queue shares the right panel. Press Escape to exit fullscreen.
- Now Playing prefers embedded art. Without it, the panel selects one of six bundled photographs and can fetch a cached Picsum replacement by numeric ID. No track details are sent for panel photos. Local only keeps the bundled photos.
- New profiles use local artwork only. If you explicitly enable online artwork, fullscreen searches iTunes with artist/title and falls back to Picsum with a numeric seed. Images are cached locally. Switching to Local only cancels in-flight lookups and clears remote in-memory artwork; it cannot retract requests already sent. Existing preferences are preserved.

- Search matches title, artist, album, album artist, genre and structured filters. Local formats are MP3, FLAC, Ogg Vorbis, WAV, supported PCM AIFF/AIFC and lossless M4A (ALAC/FLAC). File names provide a fallback for missing tags.
- Click a title to inspect it, or its row number/play icon to play its visible collection. Repeat and shuffle follow the queue controls; repeat Off stops at the final track.
- Click + beside Playlists to create a list. Use + on a row to choose playlists, then Done to apply. Ctrl and Shift select multiple songs. Open the floating overflow menu at the pointer for queue actions. Minus removes a reference from the list or queue and leaves the file in place.
- Playlist cover and name scroll away, while search and sortable column headers pin to the top. Rename from the pencil next to the title. Use Cover on a playlist to select a PNG or JPEG. Drag the cover to reposition it. Keep the image at its original path.
- Click the artwork or expand control for immersive playback. Matching local files such as Track.flac and Track.lrc enable timed text. Click a line to seek.
- Favorites, playlists, queue, theme, volume and playback position are local. On Linux this state is stored in the Nada directory under XDG_CONFIG_HOME or ~/.config. State saves keep a previous validated generation and recover corrupt settings with a visible warning. A small generation-bound transport checkpoint persists position/volume without rewriting the entire library state. The native UI queues coalesced full-state snapshots to one background writer; transaction-critical metadata/backup/lyrics changes and graceful shutdown use a durable barrier. The desktop single-instance lock forwards later launches to the running window where supported.
- Linux exposes transport, track metadata, seek/rate, repeat/shuffle, volume and capability properties on org.mpris.MediaPlayer2.Nada when a session bus is available. A real desktop D-Bus session remains unverified in the sandbox.

- Optional immersive source spectrum: real decoded PCM after EQ drives 24 frequency bands; unavailable or overlapping audio hides the meter rather than simulating it. This is not a physical output meter.

## Optional Telegram source

This is experimental. Local playback requires no Telegram account. The connector loads TDLib dynamically on Linux and macOS. TDLib is not bundled. For personal audio you are allowed to access, use your own API ID and hash from https://my.telegram.org and an installed TDLib JSON library. Configure the following in your local process environment.

| Name | Value |
|---|---|
| NADA_TDJSON | Absolute path to a trusted libtdjson.so or libtdjson.dylib, if outside the system library path |
| NADA_API_ID | Your numeric Telegram app ID |
| NADA_API_HASH | Your Telegram app hash |
| NADA_DB_KEY | A stable base64 string encoding 32 random bytes, generated once with openssl rand -base64 32 |

Keep the key and API credentials in your local password manager. Never put them in source control. TDLib uses the key for its database. Downloaded media and Nada state are ordinary files. Signing out is not a secure wipe. Session data and cache live under the Nada config directory in telegram/.

Open Library → Manage Telegram → Connect Telegram, authenticate, and explicitly add Saved Messages, a numeric chat ID or an @channel. Nada stores selected source IDs and metadata in an account-bound encrypted local catalog, using a key derived from the configured NADA_DB_KEY. TDLib's own encrypted message database must be enabled for audio search; only user-selected sources are indexed by Nada. Refresh all or a source manually to fetch newer audio metadata, or turn on account-specific auto-refresh (15/30/60 minutes, off by default, only while connected and Nada is open); Load older continues bounded pagination (up to five 100-message pages per operation, sixteen sources and 20,000 catalog records). No automatic account-wide chat discovery or audio download from refresh; only explicitly saved sources are checked. Previously indexed metadata is restored after the same account reconnects. For playback, Nada resolves the exact indexed chat/message and downloads the entire selected file via TDLib; valid cached files are reused, with containment/size/mtime validation. Review cache lists validated downloaded copies and their logical file sizes, grouped by local file. Confirm Remove copy to request TDLib local file removal; Nada verifies the exact message/file identity and that the copy is no longer present, protects active playback, and preserves Telegram messages and library metadata. Other aliases may need to download again. Cached copies are not pinned and this list is not total TDLib disk usage. This is not progressive streaming. No external URL audio playback, upload, remote deletion or read acknowledgement. Live login, pagination and download against a real Telegram account have not been verified; synthetic protocol fixtures cover the implementation. Nada's ordinary local settings/listening history are not part of the encrypted Telegram catalog. Sign out before changing accounts.

## Verification

`go test -race ./...` runs the Go checks. Optional environment variables enable additional tests.

- NADA_RENDER points to an existing directory for native headless renders. The screenshot fixture uses fictitious metadata and a one-second silent WAV. FIXTURES may point to the three sample photos named with prefixes 15196, 15005 and 14419. No music is included.
- NADA_TEST_AUDIO points to a directory containing exactly four silent test files (MP3, FLAC, Ogg Vorbis and WAV); additional codec tests generate their own temporary silent fixtures with FFmpeg when available. Use a virtual audio output for tests.
- NADA_TDJSON enables the TDLib startup test without credentials.
- NADA_TEST_DBUS=1 enables the MPRIS test inside an isolated session bus. For example, run `dbus-run-session -- env NADA_TEST_DBUS=1 go test -run TestMPRIS .`.

[Milestone gallery](docs/screens) contains historical renders. 06-Light and 06-Dark show the current wordmark. Cover photos in the demo are from Unsplash [night](https://images.unsplash.com/photo-1519608487953-e999c86e7455), [road](https://images.unsplash.com/photo-1500530855697-b586d89ba3ee) and [forest](https://images.unsplash.com/photo-1441974231531-c6227db76b6e). Font and dependency notices are in fonts/OFL.txt and licenses/.

## Offline artwork

The bundled photographs are from Unsplash. Original sources follow.

- https://images.unsplash.com/photo-1441974231531-c6227db76b6e
- https://images.unsplash.com/photo-1464822759023-fed622ff2c3b
- https://images.unsplash.com/photo-1470770841072-f978cf4d019e
- https://images.unsplash.com/photo-1500530855697-b586d89ba3ee
- https://images.unsplash.com/photo-1518837695005-2083093ee35b
- https://images.unsplash.com/photo-1519608487953-e999c86e7455

## Source CI

The [Source checks](.github/workflows/source-ci.yml) workflow runs native headless tests with generated silent fixtures, focused race checks, and unsigned source builds for Linux amd64/arm64, Windows amd64 GUI, and macOS amd64/arm64. No packages, uploaded binaries, or automatic releases. Run the cross-build locally with `sh scripts/check-cross-build.sh`. Foreign-platform runtime verification and signing are separate.
