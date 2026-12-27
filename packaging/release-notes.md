# Nada 0.3.31

A local-first native desktop music player, with refinements to discovery and playback.

- Animated search tips inside the search field, with examples of advanced search.
- Cleaner lyrics panel: compact options menu, clearer synchronization delay and fullscreen lyrics.
- Find track metadata through MusicBrainz, review suggestions, and optionally fetch the album cover from Cover Art Archive before saving. Online lookups are manual; metadata is not changed without confirmation.
- Double-click a song in a main track list to play it, or use the existing play button. A single click still opens song details.
- Removes redundant instructional copy throughout the app; relevant limitations remain in tooltips or contextual warnings. Technical audio details are available in the metadata editor, not the main track panel.
- Keeps the playback tools, playlists, local library, offline lyrics and optional Telegram file cache from 0.3.30.

## Install

Choose the asset matching your operating system and processor. Linux packages require system GTK 3, graphics, fonts and audio runtime libraries; AppImage is not a fully self-contained distro-independent bundle. Windows is an unsigned portable executable in a ZIP; extract it first. macOS requires 13 or newer; the application bundle is ad-hoc signed, not notarized; Gatekeeper may require approval for the app.

Physical GNOME Wayland, Windows/macOS desktop GUI and sound-device tests remain pending. MusicBrainz and cover lookup have simulated integration tests; live provider access on the user's machine remains to be verified. Telegram requires separate credentials/TDLib setup on supported platforms.

Verify downloads with SHA256SUMS.txt.
