# Development checkpoint

## Milestone 20 · 0.3.8
- Incremental recursive local folder watcher, optional in Settings: five-second polling, one worker, signature cache, cancellable/coalesced refresh, inaccessible-folder recovery without mass deletion.
- Local metadata/artwork overrides with one-track and bulk editing, reset to raw metadata, bounded validated copies and write-failure rollback.
- Smart playlists: recently indexed, most playback starts, never played, recently played. History is local; existing plays before this version are not fabricated.
- ReplayGain Track/Album based on existing tags, missing-tag unity, conservative missing-peak handling; peak-limited effective volume.
- Sleep timer (15/30/45/60/90 minutes, end of track, off); seek hover time and seek while paused/restored; undo per-track removal; persistent queue-cleared state and volume.
- Home removes empty filler cards. Existing native shell preserved.
- Validation: synthetic silent tagged FLAC/Ogg/MP3, silent PCM, native headless UI tests and screenshots. Physical GNOME/actual audio output not available. Gapless/crossfade not implemented: MyGo EOF callback is too late for sample-contiguous transition; need custom continuous decoder or a carefully managed second player and explicit tests.
- Next: library navigation by albums/artists, keyboard shortcuts/command palette, M3U import/export, useful queue/history refinements. Investigate true audio transitions after the safe features. No package shipped for this checkpoint.

## Milestone 21 · 0.3.9
- Artist and album browsing: grouped by album artist/name, disc/track order, native virtualized tiles with bounded local artwork, group search/track inspection/play.
- M3U / M3U8 import/export: local indexed tracks only, bounded parser, relative/absolute paths, safe destination handling, dedup and skipped-entry counts; native chooser UI requires desktop verification.
- Ctrl+K command palette with command/track search, keyboard selection and no accidental playback. Focus-aware transport/navigation/volume shortcuts; local 2,000-start listening timeline grouped by date, clear confirmation.
- Playback speed 0.5–2×, optional pitch preservation and stereo pan; MPRIS Rate range and nonblocking callback dispatch. Tested actual MyGo parameter values, not physical audio output. The isolated DBus session could not start due the sandbox socket restriction; MPRIS Rate has not been verified with a real bus.
- Next: improve repeat/queue/shuffle semantics, add lossless user-owned playlist backup and useful playback refinements; actual crossfade only if carefully tested. MyGo has no native gapless/device picker/EQ API.

## Milestone 22 · 0.3.10
- Real queue semantics: repeat Off/All/One with legacy migration, persisted shuffle permutation, current-cycle upcoming tracks, queue clear/removal undo preserving later edits, reorder, previous restarts after 3s.
- Experimental opt-in crossfade using real two-stream complementary gains and async pre-open, cancellation guards, natural EOF promotion without restart. Verified with MyGo mixer clock and silent streams; no physical acoustic test, no true gapless claim. Restrictions: normal speed, no repeat/shuffle/sleep, local or cached long-enough tracks.
- Optional waveform from decoded local PCM with bounded background analysis/cache. Current-track seek/other-track preview.
- Local LRC/TXT import and sidecar, timed offset adjustment, follow/manual scroll and seek; no fetching lyrics. File actions in track menu.
- Next: genuine DSP EQ if feasible (no fake UI), further operational hardening and local library portability; then Telegram incremental indexing/cache where safe.

## Milestone 23 · 0.3.11
- Real optional five-band PCM equalizer, bitrate-independent source-rate filters and safe headroom with decoder buffer latency. Measured response, actual stream and live parameter tests. Off by default; no physical acoustic verification.
- Categorized native Settings tabs, shortcuts reference and library controls. Portable .nadabackup local merge/export excludes audio/Telegram/history and uses safe root-relative matching; explicit preview, non-destructive import, rollback tests.
- OS Open With, selected local file opening/queue, bounded standalone-file references and single-instance focus/handoff. Native file dialogs/IPC require real desktop verification.
- Telegram explicit saved sources, bounded incremental pagination, account-bound encrypted metadata catalog, valid cache reuse, exact-message resolve/download on Play, cancellation. Synthetic protocol tests only; no real account login, no streaming. TDLib encrypted message DB enabled as required for search.
- Expanded MPRIS property projection for rate, volume, repeat, shuffle, unique TrackID and seek checks. Pure tests; real D-Bus still blocked by sandbox socket access.
- Next: performance/stability hardening, safe state recovery and library caching, then evaluate feasible genuinely gapless pipeline. Do not overclaim Spotify equivalence or physical audio; retain local-only philosophy.

## Milestone 24 · 0.3.12
- Durable local state: strict bounded JSON reads, private fsynced staged writes, previous validated generation, quarantine and visible recovery warning; refuses to overwrite when both copies are invalid. Directory fsync is not available on all platforms.
- Persistent root-bound metadata index: unchanged files skip metadata decoding across restarts; explicit Refresh bypasses the cache. Cache validates file stats and paths, not content hashes; same-size/same-mtime edits require Refresh.
- Transactional playback: selecting a bad or cancelled remote file leaves the playing track and queue intact until a new source actually starts. Resume position is relative to the saved track.
- Background artwork extraction coalesces latest requests; stale results cannot replace the current/inspected track art.
- Gapless engine experiment only: two compatible WAV/FLAC lossless streams concatenate exact decoded frames at their boundary; seek and EOF behavior verified through a single MyGo player. No user-facing gapless toggle or full queue integration in this milestone. MP3 is excluded. Physical audio remains unverified.
- Validation: full test suite, Go vet, module integrity, native build, targeted race tests. Actual native recovery screen in both themes. No package shipped.
- Next: bounded compatible gapless runs with track-relative timeline and guarded transport, or defer to safe fallback if integration is not trustworthy.


## Milestone 25 · 0.3.13
- Opt-in compatible lossless gapless runs (2–12 consecutive local WAV/FLAC tracks with matching decoded sample rate and channels, known frame length, bounded total duration). One real MyGo player and contiguous PCM decoder; no added samples or lossy-padding claims.
- Track-relative transport, artwork, lyrics, waveform, saved position, history and media-control mapping follow audible player clock, not decoder read-ahead. Queue edits or incompatible playback mode changes detach safely into the current standalone track while preserving pause, position and history; decoder failures stop rather than credit unplayed tracks.
- Off by default; incompatible files/modes fall back, including crossfade, EQ, ReplayGain, speed changes, repeat/shuffle and sleep. Runs longer than twelve tracks have a normal transition at the run boundary, and MP3/OGG/Telegram are not claimed gapless.
- Exact PCM unit tests across three joins with real WAV/FLAC; native timed-null player tests of natural boundaries, seek, resume, queue edits, final-track replay, mode changes and fallback. 132 top-level tests passed, 11 optional/environment-dependent skipped. 14 targeted gapless race tests, Go vet, module verification and native build passed. Physical output device still requires verification.
- Next: library health duplicate review, metadata sequence editing, and further usability/operational testing.


## Milestone 26 · 0.3.14
- Local metadata overrides now include album artist, disc number and track number. Single-track edits can clear fields (including numeric zero); bulk edits preserve individual track numbers, and blank fields do not overwrite. Album grouping/sequence updates immediately. Portable backup v1 additive schema, safe merges, and original media remains untouched.
- On-demand Library health review: exact size+SHA-256 matches separated from possible artist/title matches; hard-link aliases distinguished, missing/unreadable/unstable files reported, no deletion or media modification. Local indexed files only, cancellable one-worker scan bounded to 50k files, 4 GiB read budget, 512 MiB individual candidate. Partial results labeled. Nothing is uploaded or retained as a hash database.
- Native diagnostic page via Settings > Library, inspect tracks without autoplay, reveal paths, light/dark. Changing the library or metadata invalidates the snapshot; leaving mid-scan cancels it.
- Full suite 140 top-level tests and 21 targeted race tests passed; Go vet, module verification and native build passed. Actual native headless screenshots. No package shipped.
- Next: Telegram transfer progress/offline downloads with explicit scope, search improvements, and large-library performance work.


## Milestone 27 · 0.3.15
- Unicode-aware compiled search: AND terms, quoted phrases, artist/album/albumartist/genre/year/format/source/liked filters in library, playlists, collections and command palette. Literal unknown prefixes; bounded input and field validation.
- O(N+M) playlist Add Songs and bulk picker membership/commit, once-per-track normalized sorting with stable ordinal ties, optimized artist/album index, cached upcoming queue, command search results and visible list keys.
- Exact-byte SHA-256 validation cache for known settings generations; still strictly validates unfamiliar data and newly generated state. Compact JSON. Small private transport.json position/volume checkpoint (16 KiB max), exact primary-byte generation and Last identity binding, streamed hash, atomic write, stale/corrupt sidecar ignored, blocked state protected. First/changed track uses full durable save, periodic clock and volume avoid rewriting full library.
- Measured on shared EPYC 7763 VM, synthetic 50k tracks, median of three one-iteration runs: Add Songs 12.437s to 22.1ms; title sort 1.995s to 61.2ms; picker membership 11.33s to 7.11ms; cold collections 1.025s to 270ms. Full state save baseline 1.987s/420MB allocated, compact validated full path 0.685s/210MB; separate sidecar fixture 12.7ms/38KB, not a claim about physical hardware. Warm virtualized native list frame ~16ms. Rich collection search miss now slower than old literal-only search (133ms vs 84ms), room for improvement.
- 156 top-level tests passed; 11 optional/environment-dependent skips. 24 focused race tests passed, Go vet, module integrity and native build passed. Actual native search screenshot. No package.
- Next: asynchronous coalesced full-state writer and explicit Telegram offline transfers/progress; keep rollback-critical actions synchronous.


## Milestone 28 · 0.3.16
- Native UI uses one background state writer, immutable deep snapshots, coalesced pending full/transport writes, monotonic results, durable barrier for metadata, portable backup, lyrics and graceful shutdown. Full-save failure gates later sidecars; errors remain visible, and critical rollback still waits for actual disk result. Tests repeatedly exercise coalescing, shutdown, alias isolation and rollback. Synthetic heavy snapshot cost about 12ms at 10k and 51ms at 50k (all entries have metadata overrides); expensive full decode/fsync happens off UI. Explicit critical saves can still wait for durability.
- Telegram explicit Download for offline from track details/menu, keeping local playback intact. User may promote the same in-flight transfer to Play; a different uncached Play takes priority. One selected transfer at a time, cancel and tagged-completion guard. Real TDLib updateFile bytes/expected size/speed displayed, no fake progress; only a complete matching response and validated cache path make audio playable. Same-account cache reuse, no permanent pinning or streaming claim. No account login or actual remote download in validation; synthetic TDLib events and silent WAV fixtures only.
- 167 top-level tests passed, 11 focused race tests passed, Go vet/module integrity/native build passed. Native headless light/dark transfer progress screenshots. No package.
- Next: A–B repeat practice controls, optional account-scoped saved-source refresh, and further library/desktop usability testing.


## Milestone 29 · 0.3.17
- Native A–B practice loop using MyGo SetLoopRange: start/end markers at track-relative positions, minimum 250ms, actual decoder loop and seek, pause preserved, 0.75x real null-clock wrap verified. Controls live in expanded waveform plus command palette, visible A–B footer indicator only while set. Range clears on outside seek, track replacement, shuffle/repeat change or sleep activation; detaches gapless safely and suppresses crossfade. Not persisted. No physical audio output test.
- Per-account encrypted Telegram preference for automatic metadata refresh (15/30/60 minutes, off by default). Only explicit saved sources, only connected while Nada is open; bounded existing page protocol, no automatic audio download/discovery. Defers while transfer busy and pauses between sources; cancellation/stale responses guarded, same-account setting restored, other accounts remain off. No actual account/network test; deterministic synthetic TDLib fixtures.
- Telegram management no longer shows a useless general search field.
- Full exact source suite: 175 top-level tests passed, 8 targeted race tests passed, Go vet, module integrity and native build passed. Native headless A–B and Telegram preference screenshots, using silent fixture. No package.
- Next: saved-query smart playlists with portable backup rules, additional genuinely supported PCM/ALAC formats, then platform build verification.


## Milestone 30 · 0.3.18
- Custom smart playlists from valid structured search queries (Save search or command palette), dynamically recompute after metadata, likes or library changes, editable rule/name/cover, cannot manually append/remove/reorder entries. Play and M3U export use concrete snapshots. Portable backup v1 additive smart-query field, validates and preserves rules, renames same-name static/smart conflicts instead of converting, idempotent imports even before indexing. Original audio files unchanged.
- Additional real codecs: standard-library bounded AIFF/AIFC integer PCM parser (8/16/24/32-bit mono/stereo, NONE/twos/sowt), MyGo ALAC/FLAC in nonfragmented M4A. Actual decoded frame counts, seek, waveform and app playback tested with FFmpeg-generated silent fixtures. MP4 movie box bounds and codec validated before metadata/decode through opened file; unsupported AAC, invalid/compressed AIFF candidates omitted from playable index and stat-cached (reported skipped). Generic video MP4 indexing, AAC, Opus, HE-AAC not advertised; no new external decoder dependency.
- Exact source suite 189 top-level tests passed; 20 focused codec/smart/backup race tests and 21 separate state/gapless race tests passed. Go vet, module integrity and native build passed. Exact source cross-build 5/5 Linux amd64/arm64, Windows amd64 GUI, macOS amd64/arm64, all Go 1.27.3 CGO=0 and verified executable headers. Not run on foreign platforms, no signing, bundles, installers or package publication.
- Native smart playlist light/dark screenshots. Next: optional real source spectrum, folder/genre navigation, source-only GitHub Actions checks.


## Milestone 31 · 0.3.19
- Optional immersive source spectrum: seek-aware bounded 3-second PCM tap after EQ, actual 24 logarithmic FFT bands driven by heard source position. Pass-through PCM unchanged; real silence is zero, missing/stale data is hidden. Crossfade overlap, A–B and repeat-one suppress spectrum rather than claim a mixed/hardware meter. Source mono averaging, not physical speaker or DAC. Synthetic non-musical signal tests show measured peaks; 48 kHz FFT query ~0.234ms with zero per-query allocations after setup.
- Lazy folders/genres in Library Browse dropdown: logical relative parent path, same-basename branches distinct, outside root explicit group, normalized Unicode genre/unknown distinction, virtualized rows, no new sidebar clutter or remote folder discovery. Desktop native file-drop API wired for selected local audio import without autoplay or root replacement; physical drag from OS not yet verified.
- New profiles default to local-only artwork; existing preference retained. Bundled local immersive fallback when embedded art unavailable.
- Exact source validation after executor reattach: 202 top-level tests passed, 11 optional/environment skips, 49 focused race tests passed, Go vet, module verification and native build passed; five-platform source cross-build matrix verified. Screenshots actual headless native UI, test tone only.
- Source-only GitHub Actions workflow uses pinned verified actions, temporary silent FFmpeg fixtures, focused race check and 5 target cross-builds. No package, binary artifact upload, signing or release. Initial hosted source CI completed 6/6 ([run 51993145361](https://github.com/ryandaaa/nada/actions/runs/51993145361)); workflow YAML/shell syntax and commands validated locally.
- Next: explicit Telegram local cache review/removal and optional artwork network cancellation hardening.


## Milestone 32 · 0.3.20
- Telegram Review cache: cancellable, bounded account-specific review of validated local copies in indexed sources; deduplicate canonical paths and display actual logical sizes. Explicit confirmation precedes resolution of the exact fresh Telegram message/file, TDLib local deleteFile and absence verification. Busy, active playback, aliases, stale identity, unsafe paths and non-deletable copies are protected; untouched message, metadata and playlist/queue references. Other tracks sharing that cache may need to download again. No remote deletion or actual Telegram account test.
- Artwork privacy: new profiles local-only; explicit online preference enables iTunes artist/title and numeric Picsum requests, bounded HTTPS responses/cache, redirect constraints, no Referer, private atomic writes. Switching Local only cancels pending requests and clears remote in-memory display; cannot undo previously sent requests. Mock-only network tests.
- Exact source suite: 214 top-level tests passed, 11 optional/environment skips; 14 focused race tests passed. Go vet, module verification and native build passed. Native cache review/confirmation screenshots with synthetic fixtures. Hosted source CI 6/6 ([run 51994344906](https://github.com/ryandaaa/nada/actions/runs/51994344906)); no package or release.
- Next: multiple library folders and saved remaining queue snapshots; preserve offline folder references and portable matching.


## Milestone 33 · 0.3.21
- Multiple selected music folders (up to eight) with one serial incremental watcher, private per-root metadata caches, visible availability, removal without touching audio files, and primary compatibility. Retain offline tracks and playlist/queue/resume references; do not open unavailable roots. Root physical identity is trusted across live/cold scans, so an empty mountpoint after unplug is not interpreted as deletion. Changed location requires explicit confirmation bound to current identity; stale confirms, nested/alias roots, cancellation and cap (100k candidate audio files per root) are handled conservatively. A legacy cache with an unexpectedly empty protected folder is retained; physical signatures can require reconfirmation after remounts. Synthetic rename/empty-mount/reconnect fixtures tested; actual removable hardware not verified.
- Browse Folders preserves distinct logical roots. Portable backup only matches unique root-relative refs across roots; ambiguous collisions skipped and reported, not guessed. Library health safely scopes each available root, treats missing roots as partial, rejects aliases/nested symlinks. Offline rows clearly indicated; waveform, sidecars, artwork, M3U/file reveal and media capabilities are guarded.
- Save queue creates a static playlist from the available current + upcoming tracks in actual playback order, without already-played prefix/repeat wrap and without restarting the active stream. Inline name and validation, no duplicate-name overwrite, durable rollback on blocked save.
- Native layout sweep: 24 renders at 780×610, 1280×820 and 1920×1080, light/dark and requested zoom up to 200%; core accessible controls checked. Source root status and confirmation, queue save screenshots included. Headless native toolkit, not physical WM.
- Exact source suite: 240 top-level tests passed, 11 optional/environment skips; 82 focused race tests passed. Go vet, module verification, native build and five-platform source cross-build passed. A synthetic 50k four-root aggregate materialization benchmark measured ~419 ms / 47.6 MB; unchanged automatic polls bypass that extra work through a ~1.3 μs, zero-allocation publish gate (not total filesystem scan time).
- Hosted source CI 6/6 green ([run 51996535317](https://github.com/ryandaaa/nada/actions/runs/51996535317)), including an actual isolated D-Bus MPRIS metadata smoke test and all cross targets. Local sandbox refuses socket creation; GNOME physical desktop integration not verified. No package or release.
- Next: same-window mini player, numeric duration/play-start smart filters, refurbished README and gallery.


## Milestone 34 · 0.3.22
- Compact native mini player uses the same window/player, not a second playback engine. Enter via footer icon on wider layouts, Ctrl Shift M or command palette; preserve page/query/panel and current transport. Album art/title, seek preview, previous/play/pause/next, volume, optional explicit keep-above request and Restore/Escape. Compact Telegram transfer progress/cancel and offline/error feedback. Normal min size, content bounds and previous maximize/keep-above state restored through bounded transition, no repeated force-resize; compositor controls geometry. Mock geometry tests and actual headless toolkit transport/shortcut clicks passed, including same player identity/paused seek and 350×190 compact controls. Physical GNOME Wayland resize/topmost not verified.
- Structured duration/play-start comparisons: `duration:>=5m`, `duration:<90s`, `plays:0`, `plays:>=10`, exact/comparison operators with bounded integer s/m/h durations. Unknown duration excludes a match; absent plays = zero, values reflect actual starts, not listening time. Library, collections, command palette and saved smart rules invalidate caches after first-seen/play/history changes; old query semantics preserved. Synthetic 100k numeric filter ~5ms, zero additional allocations (isolated benchmark, not full library render).
- README reorganized into product overview, real native light/dark showcase and grouped setup/feature/verification sections. Gallery uses fictitious metadata and bundled local photos, not a user library.
- Exact source suite: 251 top-level tests passed, 11 optional/environment skips; 20 focused race tests passed (2 optional screenshots skipped), Go vet, module integrity, native build and five-platform source cross-build passed. No package or release.
- Next: direct verified local copy of Telegram cached audio, transparent scan diagnostics, hosted actual GTK launch/mini/restore test, optional local cue markers.
