<div align="center">
  <img src="packaging/nada.svg" width="76" alt="Nada icon" />
  <h1>Nada</h1>
  <p><strong>Your library. Your music.</strong></p>
  <p>A native, local-first desktop music player.</p>
  <p><sub>0.3.34 &nbsp; | &nbsp; Go / MyGo</sub></p>
  <p><a href="https://github.com/ryandaaa/nada/releases/tag/v0.3.34"><strong>Download</strong></a> &nbsp;&nbsp; <a href="#listening">Listening</a> &nbsp;&nbsp; <a href="#library">Library</a> &nbsp;&nbsp; <a href="#telegram">Telegram</a> &nbsp;&nbsp; <a href="#build-from-source">Build</a></p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screens/Showcase-Home-Dark.jpg" />
    <img src="docs/screens/Showcase-Home-Light.jpg" width="100%" alt="Nada home with sample playlists, recent songs and navigation" />
  </picture>
  <sub>Native MyGo headless render with fictitious metadata and bundled photographs.</sub>
</div>

Nada is built in Go with MyGo, without a bundled web engine. Keep your own music files, play them offline and organize them the way you like. A Telegram account is optional, not a requirement.

**Current source milestone: 0.3.34.** Desktop preview packages are published for Linux, Windows and macOS. Physical audio and desktop compatibility on every target are not yet verified.

## Get started

[**Download Nada 0.3.34**](https://github.com/ryandaaa/nada/releases/tag/v0.3.34) from GitHub Releases.

| Platform | Available builds |
| --- | --- |
| Debian / Ubuntu | DEB, x86-64 and ARM64 |
| Fedora | RPM, x86-64 and ARM64 |
| Other Linux | AppImage and portable tar.gz, x86-64 and ARM64 |
| Windows | Portable ZIP, x86-64 |
| macOS | Application ZIP, Intel and Apple Silicon |

Linux builds depend on host GTK 3, graphics and audio libraries. AppImage is not fully self-contained. Windows portable is unsigned. macOS 13+ bundles are ad-hoc signed, not notarized. Verify downloaded files using the release's SHA256SUMS.txt.

For Debian x86-64, install using APT:

```sh
sudo apt install ./nada_0.3.34_amd64.deb
```

## Listening

<table>
  <tr>
    <td width="50%"><img src="docs/screens/Showcase-NowPlaying-Dark.jpg" width="100%" alt="Now Playing panel" /><br /><sub>Now playing</sub></td>
    <td width="50%"><img src="docs/screens/Fullscreen-Lyrics-Dark.jpg" width="100%" alt="Fullscreen playback with synchronized lyrics" /><br /><sub>Immersive lyrics</sub></td>
  </tr>
</table>

- Persistent queue and shuffle, repeat, drag reorder, save queue as playlist, and undo.
- ReplayGain, five-band equalizer, speed and stereo balance; optional crossfade and experimental compatible WAV/FLAC gapless playback.
- Waveform, A–B loop, cue markers, sleep timer, mini player and fullscreen artwork.
- Plain and timed lyrics from local files, with manual LRCLIB lookup and click-to-seek.
- Linux MPRIS media controls, where a session bus is available.

## Library

<table>
  <tr>
    <td width="50%"><img src="docs/screens/Showcase-Library-Light.jpg" width="100%" alt="Music library with sortable tracks" /><br /><sub>Library</sub></td>
    <td width="50%"><img src="docs/screens/30-Smart-Playlist-Dark.jpg" width="100%" alt="Smart playlist with saved query" /><br /><sub>Smart playlists</sub></td>
  </tr>
</table>

- Browse songs, albums, artists, folders and genres. Add up to eight music folders with incremental indexing and watch unavailable folders without losing references.
- Search by text, field filters or duration and play counts; save your query as a dynamic playlist.
- Like songs, create playlists, import/export M3U, review duplicates and back up library references.
- Edit metadata locally, without rewriting audio files. Manual MusicBrainz and Cover Art Archive lookup are optional.
- Onest typography, light/dark themes, artwork-derived or pastel canvas colors, independent interface scaling.

**Supported local audio:** MP3, FLAC, Ogg Vorbis, WAV, supported integer PCM AIFF/AIFC, and ALAC/FLAC in nonfragmented M4A. AAC, Opus and generic video MP4 are not supported by this build. The actual codec matters, not only a filename extension.

## Telegram

Optional, experimental Telegram integration on Linux and macOS connects a user-selected account through TDLib. Windows Telegram support is unavailable. Debian and RPM packages recommend compatible distro TDLib.

Open Settings → Library → Manage Telegram → Connect Telegram. The default build needs your own API ID and hash from [my.telegram.org](https://my.telegram.org/apps), then phone authentication and any two-step verification. Add Saved Messages, a channel or another accessible source explicitly.

Nada syncs audio metadata from selected sources only. A requested track is downloaded entirely through TDLib and played from a validated local cache. This is **not progressive streaming**. Automatic metadata refresh is optional and off by default.

<details>
  <summary><strong>Telegram setup, cache and security details</strong></summary>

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

</details>

## Privacy and limits

New profiles use local artwork only. Online artwork, LRCLIB and MusicBrainz requests are either opt-in or initiated explicitly by the user. Nada does not upload audio files. Metadata edits, settings, library references and downloaded media remain ordinary private local files; the Telegram catalog is separately encrypted, but saved credentials and the key are sensitive local files, not an OS password vault.

Playback controls and decoding pass automated tests, but physical DAC/output quality, real-device playback and desktop/window-manager combinations still require user testing. The operating system selects the actual audio output device.

<details>
  <summary><strong>Playback behavior and format details</strong></summary>

- ReplayGain Track/Album uses existing tags and peak limiting. Five-band PCM equalizer (80 Hz–10 kHz, ±12 dB), stereo pan, pitch-preserving speed 0.5×–2×, volume and mute.
- Gapless is experimental, opt-in and limited to 2–12 compatible local WAV/FLAC tracks at 1×. Crossfade overlaps two eligible streams for 2–10 seconds. Unsupported combinations fall back to ordinary transitions.
- Waveform and optional 24-band source spectrum come from decoded PCM. The spectrum is not a physical output meter. A–B repeat requires at least 250 ms. Local cue markers support up to 16 per track and are omitted from portable backups; stale/offline sources are refused. File stat signatures are not content hashes.
- Local LRC and TXT lyrics support import, timing offset and follow. Manual LRCLIB search sends only the entered title/artist; choose a match before fetching and saving lyrics locally for offline use.
- The mini window shares the active player session. Keep-above is a desktop request, not a guarantee. Linux MPRIS exposes transport and track presentation metadata on the session bus.
- The scanner supports AIFF/AIFC integer PCM (8/16/24/32-bit mono/stereo) and nonfragmented M4A with ALAC or FLAC. Malformed MP4 timing is rejected before upstream conversion; compressed AIFC, AAC and generic MP4 video are not supported.

</details>

<details>
  <summary><strong>Library and interface details</strong></summary>

Folders are watched incrementally; unavailable roots keep last valid metadata and playback references. Changed physical root identities require explicit acceptance, including after remounts. Original audio and playlist references are not deleted. Local reads are bounded to regular files; final symlinks and unsafe/nonregular types are refused. Playback rechecks root identity before and after decoder opening, not as a guarantee against adversarial filesystem swaps.

Search supports quoted phrases and field filters: `artist:"Name"`, `genre:ambient`, `format:flac`, `source:telegram`, `liked:yes`, `duration:>=5m`, `plays:>=10`. Play counts measure starts, not listening time. Local history retains up to 2,000 starts; Nada sends no listening analytics.

The metadata editor saves overrides without changing source audio. Explicit MusicBrainz search sends entered title/artist; a selected release ID may be used for cover lookup. No background bulk lookup or audio uploads. Backup merge uses unique root-relative matches, skips ambiguous references and contains local metadata/artwork, lyric imports, playlists and likes, not audio, account data, history or absolute root paths. Library health distinguishes exact duplicate hashes/size from possible title/artist matches; it never deletes automatically. Settings keep a previous validated generation and display warnings when recovery is needed.

Single-click opens track details; double-click or the row play control begins playback. Playlist covers and titles scroll away; search and sortable headers stay at the top. Per-view sort is retained during the session. System/Light/Dark and artwork/static canvases are supported; UI scale is 75–200%, limited by the window. Picture caches are bounded, not a total process-memory or GPU cap. Physical dialogs and drag/drop are still separate acceptance work.

### Artwork privacy

Embedded art and six bundled photographs work offline. Opt-in online art may send artist/title to iTunes Search and a numeric seed to Picsum. Switching to Local only cancels pending requests and clears remote in-memory art; requests already sent cannot be retracted.

### Keyboard essentials

| Shortcut | Action |
| --- | --- |
| Ctrl K / Ctrl F | Command palette / search |
| Space / Ctrl Space | Play or pause |
| Ctrl Shift ← / → | Previous / next track |
| Alt ← / → | Seek ten seconds |
| Ctrl ↑ / ↓ / Ctrl M | Volume / mute |
| Ctrl J / Ctrl L | Queue / Now Playing |
| Ctrl , / Ctrl Q / Ctrl Z | Settings / quit / undo |
| F11 / Ctrl Shift M | Immersive / mini player |

Use Command instead of Ctrl where appropriate on macOS.

</details>

## Build from source

Install the Go version in [go.mod](go.mod), then run:

```sh
git clone https://github.com/ryandaaa/nada.git
cd nada
go mod verify
go test ./...
go build -o nada ./cmd/nada
./nada "$HOME/Music"
```

On Debian, `sh packaging/debian.sh` builds a local package in `dist/`. Source checks and the explicit release workflow are separate; existing releases are never replaced.

Read the [development map](docs/DEVELOPMENT.md) for source organization and [source CI workflow](.github/workflows/source-ci.yml) for checks.

<details>
  <summary><strong>Verification and test recipes</strong></summary>

Run `go test -race ./...`, `sh scripts/check-cross-build.sh`, or the pinned scanner `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`. The scanner checks published vulnerability data, not arbitrary security flaws.

Source CI runs synthetic silent fixtures, focused race tests, isolated MPRIS, Debian TDLib discovery, native Linux X11 smoke, five target cross-builds and selected native Windows/macOS core tests. Physical hardware remains separate.

- `NADA_RENDER`: existing directory for native headless renders. `FIXTURES` may contain sample images with prefixes 15196, 15005 and 14419.
- `NADA_TEST_AUDIO`: four silent MP3, FLAC, Ogg Vorbis and WAV files. FFmpeg creates temporary silent codec fixtures.
- `NADA_TDJSON`: TDLib startup test without credentials.
- `NADA_TEST_DBUS=1`: isolated MPRIS test: `dbus-run-session -- env NADA_TEST_DBUS=1 go test -run TestMPRIS ./internal/app`.

</details>

## Credits

Nada uses [MyGo](https://github.com/egoist/mygo), Onest, [Lucide](https://lucide.dev/), and optional TDLib, LRCLIB and MusicBrainz integrations. Font and dependency notices are in [internal/assets/fonts/OFL.txt](internal/assets/fonts/OFL.txt) and [internal/assets/licenses](internal/assets/licenses), including Lucide ISC/MIT notices. The [milestone gallery](docs/screens) contains native headless renders with synthetic metadata; no music is bundled for tests. No project-level license has been declared.

<details>
  <summary><strong>Bundled artwork sources (Unsplash)</strong></summary>

The bundled photographs are from Unsplash. Original sources follow.

- https://images.unsplash.com/photo-1441974231531-c6227db76b6e
- https://images.unsplash.com/photo-1464822759023-fed622ff2c3b
- https://images.unsplash.com/photo-1470770841072-f978cf4d019e
- https://images.unsplash.com/photo-1500530855697-b586d89ba3ee
- https://images.unsplash.com/photo-1518837695005-2083093ee35b
- https://images.unsplash.com/photo-1519608487953-e999c86e7455

</details>

## Rumpun Suite

Nada is part of an independent family of desktop applications with [Jelajah](https://github.com/ryandaaa/jelajah), [Tonton](https://github.com/ryandaaa/tonton) and [Baca](https://github.com/ryandaaa/baca).
