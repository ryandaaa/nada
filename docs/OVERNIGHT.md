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
