<h1 align="center">nada</h1>
<p align="center">A native desktop music player for your own library.</p>

<p align="center">
  <a href="#get-started">Get started</a> &nbsp; <a href="#listening">Listening</a> &nbsp; <a href="#library">Library</a> &nbsp; <a href="#optional-telegram-source">Telegram</a> &nbsp; <a href="#verification">Verification</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screens/Showcase-Home-Dark.jpg">
    <img alt="Nada native desktop music player, headless toolkit render" src="docs/screens/Showcase-Home-Light.jpg" width="100%">
  </picture>
</p>

Built in Go with MyGo. Its interface is native, not a bundled web engine. Local playback needs no online account. New profiles use local artwork only.

**Current source milestone: 0.3.34.** The screenshots use fictitious metadata and bundled photographs. Source checks remain separate from the explicit desktop release workflow. Hosted GTK/X11 smoke verified native launch, mini resize (1218×785 → 420×220), restoring the original window and normal close. GNOME Wayland behavior still needs a physical test.

## Get started

[**Download Nada 0.3.34**](https://github.com/ryandaaa/nada/releases/tag/v0.3.34) from GitHub Releases.

| Desktop | Format |
| --- | --- |
| Linux x86-64 / ARM64 | Debian package, RPM, AppImage, portable tar.gz |
| Windows x86-64 | Portable ZIP with the GUI executable |
| macOS Intel / Apple Silicon | Native application bundle ZIP |

Linux builds require host GTK 3, graphics and audio libraries; the AppImage is not fully self-contained (mark it executable with `chmod +x Nada-*.AppImage`). Windows is unsigned, and macOS 13 or newer is required by the builds; the bundle is ad-hoc signed but not notarized. These are preview packages; physical desktop/audio-device testing is still required. Each release includes SHA256SUMS.txt.

For a local Debian package you already have, use `sudo apt install ./nada_VERSION_amd64.deb` (replace the filename with your package). For a source checkout, install Go as specified in `go.mod`:

```sh
go mod verify
go test ./...
go build -o nada ./cmd/nada
./nada "$HOME/Music"
```

On Debian, `sh packaging/debian.sh` creates a local package in `dist` when you explicitly run it. The separate desktop release workflow packages the explicitly requested version after source checks pass; it never replaces an existing published release. Linux uses GTK 3 and PulseAudio or ALSA. The GitHub source CI checks Linux amd64/arm64, Windows amd64 and macOS Intel/Apple Silicon. The source checks also run focused native core tests on standard Windows/macOS runners for this public repository. Cross-builds alone are not proof of runtime behavior on every desktop.

## Source layout

- `cmd/nada`: the executable entry point.
- `internal/app`: application state, library and queue, playback coordination, Telegram sessions, and native desktop views. These share the private application model and stay in one package.
- `internal/media`: audio container validation/decoders and ReplayGain.
- `internal/localfile`: bounded local reads and file identity checks used across the app.
- `internal/telegram`: Telegram link parsing and validation.
- `internal/assets`: embedded typefaces, logos, SVG icons, cover fixtures, and license notices.
- `packaging`, `scripts`, and `.github/workflows`: package builders, smoke tests, and CI.

Go's same-package tests sit with the code under `internal/` so they can test private state without exporting implementation details. Run the whole suite with `go test ./...` from the repository root. Start with [the development map](docs/DEVELOPMENT.md) to find the relevant feature.

## Listening

<table>
  <tr>
    <td width="50%"><img src="docs/screens/Showcase-NowPlaying-Dark.jpg" alt="Now Playing panel"></td>
    <td width="50%"><img src="docs/screens/31-Source-Spectrum.jpg" alt="Immersive playback with measured source spectrum"></td>
  </tr>
</table>

- Queue with Repeat Off/All/One, persistent shuffle order, drag reorder, Clear and Undo. Save the current and remaining queue as a static playlist without restarting playback.
- ReplayGain Track/Album uses existing tags and a peak cap. Five-band PCM equalizer (80 Hz, 250 Hz, 1 kHz, 4 kHz, 10 kHz, ±12 dB), presets, stereo pan, pitch-preserving speed 0.5×–2×, volume and mute.
- Experimental opt-in lossless gapless playback for 2–12 compatible local WAV/FLAC tracks, one continuous decoded PCM timeline at 1×. Optional 2–10 second crossfade overlaps two actual streams, where eligible. Incompatible formats, transport modes or DSP use ordinary transitions.
- Waveform analysis from the local decoded track, on demand. A–B practice loop marks a track-relative segment (minimum 250 ms) and repeats real decoded audio. Optional local cue markers in the expanded waveform support precise save, rename, seek and remove (up to 16 per track, no automatic playback). They work even when long audio exceeds waveform-analysis limits, retain old labels after a file changes, and refuse stale/offline/unknown active-source seeks. File stat signatures are not content hashes; cues are local-only and omitted from portable backups. Local timed LRC and plain TXT lyrics with import, offset, follow and click-to-seek. Manual LRCLIB search sends only the entered title/artist to the service; choose a matching result before fetching and saving lyrics privately for offline use. Immersive fullscreen lyrics can be toggled, follow the active line, support plain text, and seek when timed.
- Mini player keeps the same session in a compact native window, with optional keep-above request, seek, volume, transport and restore. Actual WM behavior depends on the desktop. Immersive view and optional 24-band source spectrum derived from decoded PCM after EQ. It is not a physical output meter. Sleep timer (minute presets or end-of-track). 
- Linux MPRIS service exposes transport, track metadata, seek/rate, repeat/shuffle, volume and capability state when a session bus is available. Hosted Linux CI verifies metadata through an actual isolated D-Bus service; desktop widget interaction remains unverified. Explicit seek emits a track-relative MPRIS Seeked signal.

<p align="center"><img src="docs/screens/34-Mini-Player-Dark.jpg" alt="Compact mini player" width="420"></p>

<p align="center"><img src="docs/screens/36-Markers-Dark.jpg" alt="Optional cue markers in expanded waveform" width="100%"></p>

<p align="center"><img src="docs/screens/Fullscreen-Lyrics-Dark.jpg" alt="Synchronized lyrics in the immersive fullscreen player" width="100%"></p>

[Manual LRCLIB search](docs/screens/LRCLIB-Search-Light.jpg) is available in the Lyrics panel.

Playback capabilities depend on formats and active settings. Actual physical DAC/output quality and all desktop window-manager combinations have not been verified. Use the operating system to choose an audio device.

## Library

In the editor, manual MusicBrainz lookup can fill a single track’s title, artist, album, album artist, year, genre and known sequence numbers. Select a recording/release and review the local draft before saving. Optionally fetch its front cover from Cover Art Archive. Only explicitly entered title/artist or selected release identity is sent; no audio uploads, unattended bulk lookup, or original media changes. Double-click the main song row to play (single-click still opens details).

<table>
  <tr>
    <td width="50%"><img src="docs/screens/Showcase-Library-Light.jpg" alt="Library and sortable tracks"></td>
    <td width="50%"><img src="docs/screens/30-Smart-Playlist-Dark.jpg" alt="Smart playlist with a saved rule"></td>
  </tr>
</table>

- Add up to eight music folders through Library or Settings, or open explicit local files. Single incremental watcher, private per-folder metadata cache and manual Refresh. Unavailable folders preserve last valid metadata and playback references. A changed physical location must be explicitly accepted; original files and playlist references are not deleted. Conservative signatures can require reconfirmation after a re-mount.
- Browse artists, albums (album artist/disc/track order), folders and genres. Search words, quoted phrases and field filters such as `artist:"Name"`, `genre:ambient`, `year:2025`, `format:flac`, `source:telegram`, `liked:yes`, `duration:>=5m` and `plays:>=10` (playback starts, not time heard). Save a structured search as a dynamic smart playlist.
- Local formats: MP3, FLAC, Ogg Vorbis, WAV, AIFF/AIFC integer PCM (8/16/24/32-bit mono/stereo) and ALAC/FLAC in nonfragmented M4A. Pathological MP4 timing headers are rejected before integer overflow in the upstream parser. AAC, Opus, compressed AIFC, and generic video MP4 are not supported by this build. Scan diagnostics reports recognized unsupported extensions and supported-name files that cannot be read/decoded; the latter are not asserted to have a specific codec. Offline folders are excluded from current totals. Up to 500 review rows with exact aggregate counts from completed scans.
- Liked songs, local history (up to 2,000 playback starts), Recently added, Most played, Never played and Recently played. No listening analytics are sent by Nada.
- Edit title, artist, album, album artist, disc/track, genre, year and artwork in Track details; batch edit shared fields. Overrides stay in Nada, not in the original audio files.
- Import/export local M3U/M3U8 to indexed tracks. Portable `.nadabackup` preview and merge of playlist rules/references, likes, local metadata/artwork and imported lyrics. Unique root-relative matches only; ambiguous matches are skipped and reported. No audio, Telegram data, history or absolute library root in the backup.
- Library health review distinguishes exact duplicates (bounded SHA-256 and size) from possible artist/title matches. No automatic deletion.
- State saves preserve the previous validated generation; recover corrupt settings with a visible warning. A compact generation-bound checkpoint saves transport, and coalesced full-state snapshots avoid repeated large writes on the UI thread.

## Interface

<table>
  <tr>
    <td width="50%"><img src="docs/screens/Showcase-Playlist-Light.jpg" alt="Playlist cover and sortable songs"></td>
    <td width="50%"><img src="docs/screens/26-Metadata-Dark.jpg" alt="Track details and metadata editor"></td>
  </tr>
</table>

Onest is embedded. Choose System, Light or Dark, an artwork-derived canvas or calm static pastel presets, and interface scale from 75–200% (limited by window size). Native title bar behavior depends on the desktop. Light secondary text is slightly deeper, with the sidebar heading adjusted against actual pastel contrast.

Click a track to inspect it without interrupting playback, or use its row's play control to begin. Playlist covers and title scroll away; search and sortable headers stay at the top. Per-view sorting is recalled during the session, so a library sort does not change a playlist’s original order. Duplicate a static or smart playlist from its existing options menu without copying media or changing the queue. The Playlists heading opens a responsive virtualized overview, with name/description search and native hover-to-play. Home stays compact; its All playlists link appears only when more lists are hidden. Use the pencil to rename a playlist, and the cover picker to set and reposition an image. Cover bitmap sources are downscaled proportionally and cached with a 48 MiB pixel-budget / 24-row LRU cap. The overview uses a separate bounded 512px thumbnail-source cache (24 MiB / 48 rows, one visible-row worker), for a combined retained source-pixel bound of 72 MiB, not total process-memory/GPU textures. For library-owned audio, Nada rechecks trusted physical root identity before and after decoder opening, including gapless inputs and crossfade adoption, rather than waiting for the next folder poll. This mitigates stale mount paths, not an adversarial swap away and back between checks. Local covers, lyrics, metadata artwork and state reads are limited to validated regular files; final symlinks and unsafe/nonregular file types are rejected. Queue and track details share the right-side panel. Desktop Open With and local file-drop import are available; physical desktop dialogs and drag/drop still need verification.

| Shortcut | Action |
| --- | --- |
| Ctrl K | Command palette |
| Ctrl F | Search music |
| Space / Ctrl Space | Play or pause |
| Ctrl Shift ← / → | Previous / next track |
| Alt ← / → | Seek 10 seconds |
| Ctrl ↑ / ↓ | Volume |
| Ctrl M | Mute / unmute |
| Ctrl J / L | Queue / Now Playing |
| Ctrl , | Settings |
| F11 | Immersive mode |
| Ctrl Shift M | Mini player |
| Ctrl Q | Quit |
| Ctrl Z | Undo removal |

Use Command instead of Ctrl where appropriate on macOS.

### Artwork privacy

New profiles are local-only. Embedded art and six bundled photographs work without network access. Opt-in online artwork can send artist and title to iTunes Search and a numeric seed to Picsum. Switching back to Local only cancels pending requests and clears remote in-memory artwork; requests already sent cannot be retracted.

## Optional Telegram source

A native illustrated onboarding guides first-time connections through the application credentials, Telegram authentication, optional two-step verification and source selection. Existing saved credentials and encrypted catalogs are reused; established accounts with saved sources return directly to source management.

This is experimental. Local playback requires no Telegram account. The connector loads TDLib dynamically on Linux and macOS. The Debian and RPM packages recommend a compatible distribution TDLib (Debian 13: libtdjson1.8.38; Fedora: tdlib >= 1.8.38). Install the local .deb using APT, or the RPM using DNF, and the package manager can install TDLib automatically. AppImage, portable and macOS builds use an installed TDLib; Windows Telegram remains unavailable.

Open Settings → Library → Manage Telegram → Connect Telegram. The default build requires your own Telegram app ID and hash once, from https://my.telegram.org/apps. Enter them in Nada; a fresh database key is generated automatically. Nada saves the credentials and key in `telegram-setup/credentials.json` in its private local configuration directory (Unix permissions 0700/0600), not a system password vault. Keep this directory private: the key allows access to the encrypted database. Existing environment-variable setups still work, and existing Telegram databases require their original key; Nada will not silently create a replacement. A distribution can supply its own registered Telegram application identity at build time, allowing direct phone/OTP onboarding, but default public builds do not ship an app identity.

Advanced legacy environment overrides (optional):

| Name | Value |
|---|---|
| NADA_TDJSON | Absolute path to a trusted libtdjson.so or libtdjson.dylib, if outside the system library path |
| NADA_API_ID | Your numeric Telegram app ID |
| NADA_API_HASH | Your Telegram app hash |
| NADA_DB_KEY | A stable base64 string encoding 32 random bytes, generated once with openssl rand -base64 32 |

If using environment overrides, keep the key and API credentials in your local password manager. Never put credentials or configuration files in source control. TDLib uses the key for its database. Downloaded media and Nada state are ordinary files. Signing out is not a secure wipe. Session data and cache live under the Nada config directory in telegram/.

Authenticate and explicitly add Saved Messages, a numeric chat ID, an @channel, a public channel link, or a private message link (t.me/c/…). Private invite links are checked only for an already accessible permanent chat. Nada never joins a channel or requests membership automatically. Remove source removes the local encrypted source and track index, not messages, memberships, or downloaded audio files; playlist/like/history references are retained for re-adding the source. Active playback from the removed source stops, while unrelated playback remains. Nada stores selected source IDs and metadata in an account-bound encrypted local catalog, using a key derived from the configured NADA_DB_KEY. TDLib's own encrypted message database must be enabled for audio search; only user-selected sources are indexed by Nada. Refresh all or a source manually to fetch newer audio metadata, or turn on account-specific auto-refresh (15/30/60 minutes, off by default, only while connected and Nada is open); Load older continues bounded pagination (up to five 100-message pages per operation, sixteen sources and 20,000 catalog records). No automatic account-wide chat discovery or audio download from refresh; only explicitly saved sources are checked. Previously indexed metadata is restored after the same account reconnects. For playback, Nada resolves the exact indexed chat/message and downloads the entire selected file via TDLib; valid cached files are reused, with containment/size/mtime validation. Review cache lists validated downloaded copies and their logical file sizes, grouped by local file. Confirm Remove copy to request TDLib local file removal; Nada verifies the exact message/file identity and that the copy is no longer present, protects active playback, and preserves Telegram messages and library metadata. Other aliases may need to download again. Cached copies are not pinned and this list is not total TDLib disk usage. Save local copy explicitly copies verified cached Telegram audio to a destination you choose, preserving bytes and extension (up to 512 MiB, supported safe header/extension, no overwrite; destination filesystem must support a safe hard link). The copy remains after sign-out. No download, conversion, automatic import or playback; a watched folder may index it normally. Account/cache changes cancel an outstanding copy. Rare blocked OS I/O or a process crash can leave an attempt-owned private .part file; Nada does not scan or delete unrelated destination files. This is not progressive streaming. No external URL audio playback, upload, remote deletion or read acknowledgement. The owner verified real login and access to Saved Messages on Debian. All protocol edge cases, including private link resolution and removal, use synthetic fixtures; private invite resolution still awaits owner testing. Nada's ordinary local settings/listening history are not part of the encrypted Telegram catalog. Sign out before changing accounts.

## Verification

`go test -race ./...` runs the Go checks. Source CI also runs the pinned official Go vulnerability scanner (`go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`); it checks published Go vulnerability data, not arbitrary security flaws. Optional environment variables enable additional tests.

- NADA_RENDER points to an existing directory for native headless renders. The screenshot fixture uses fictitious metadata and a one-second silent WAV. FIXTURES may point to the three sample photos named with prefixes 15196, 15005 and 14419. No music is included.
- NADA_TEST_AUDIO points to a directory containing exactly four silent test files (MP3, FLAC, Ogg Vorbis and WAV); additional codec tests generate their own temporary silent fixtures with FFmpeg when available. Use a virtual audio output for tests.
- NADA_TDJSON enables the TDLib startup test without credentials.
- NADA_TEST_DBUS=1 enables the MPRIS test inside an isolated session bus. For example, run `dbus-run-session -- env NADA_TEST_DBUS=1 go test -run TestMPRIS ./internal/app`.

<p align="center"><img src="docs/screens/Playlist-Overview-Light.jpg" alt="Native playlist overview" width="100%"></p>

[Milestone gallery](docs/screens) contains historical renders. 06-Light and 06-Dark show the current wordmark. Cover photos in the demo are from Unsplash [night](https://images.unsplash.com/photo-1519608487953-e999c86e7455), [road](https://images.unsplash.com/photo-1500530855697-b586d89ba3ee) and [forest](https://images.unsplash.com/photo-1441974231531-c6227db76b6e). Interface icons: [Lucide](https://lucide.dev/) (ISC, Feather-derived icons MIT), bundled locally with notices in internal/assets/licenses/lucide.txt. The Nada wordmark and monogram are unchanged. Font and dependency notices are in internal/assets/fonts/OFL.txt and internal/assets/licenses/.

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
