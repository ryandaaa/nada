# Development map

Nada has one native application executable. The entry point in `cmd/nada`
calls `internal/app.Run`; independent, stateless code and bundled resources
live in their own packages. Dependencies point inward from the application.

| Area | Main files |
| --- | --- |
| Window and native view | `internal/app/main.go`, `app_lifecycle.go`, `navigation.go`, `view.go`, `home.go`, `panels.go`, `interaction.go`, `miniplayer.go` |
| Playback and queue | `internal/app/playback_session.go`, `player.go`, `queue_engine.go`, `gapless_decoder.go`, `gapless_playback.go`, `crossfade.go`, `equalizer.go`, `ab_loop.go`, `spectrum.go`, `waveform.go` |
| Format validation and normalization | `internal/media/additional_codecs.go`, `mp4_timing_guard.go`, `replaygain.go` |
| Library and playlists | `internal/app/library.go`, `library_reload.go`, `library_scan.go`, `library_roots.go`, `watcher.go`, `collections.go`, `library_search.go`, `playlist.go`, `smart_playlist.go`, `m3u.go` |
| Metadata and lyrics | `internal/app/metadata.go`, `metadata_index.go`, `musicbrainz.go`, `lyrics.go`, `lrclib.go` |
| App settings and persistence | `internal/app/model.go`, `state_store.go`, `state_writer.go`, `app_state_writer.go`, `transport_store.go`, `backup_schema.go`, `backup_validate.go`, `backup_index.go`, `backup_build.go`, `backup_io.go`, `backup_merge.go`, `backup_view.go` |
| Local file safeguards | `internal/localfile` |
| Telegram | `internal/telegram/telegram_source_link.go`, `internal/app/telegram_sync_types.go`, `telegram_catalog.go`, `telegram_sync.go`, `telegram_playback.go`, `telegram_sync_events.go`, `telegram_sources_view.go`, `td_unix.go`, `td_other.go` |
| Assets | `internal/assets` |
| Build and release tooling | `packaging/`, `scripts/`, `.github/workflows/` |

White-box component and native UI tests live beside the code they exercise,
using Go's conventional `*_test.go` files. This keeps private implementation
details private instead of adding public APIs solely for tests. Fuzz tests
also live in the package owning their parser. Shared synthetic audio fixtures live in `internal/testutil`. The app package deliberately
keeps stateful components together while the independent packages provide
clear boundaries without introducing import cycles.

```sh
go test ./...
go test ./internal/app -run TestTelegramSetup
go test ./internal/media -run TestMP4Timing
go build -o nada ./cmd/nada
```

Use `scripts/check-cross-build.sh` for the supported cross-build targets;
packaging and release scripts use the same executable entry point. No
settings, cached music, local profiles, or credentials belong in source.
