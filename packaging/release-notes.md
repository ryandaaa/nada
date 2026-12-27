# Nada 0.3.30

Local-first native desktop music player. This is the first packaged preview for Linux, Windows and macOS.

- Manual LRCLIB search and local offline lyrics, plus optional fullscreen synchronized lyrics.
- Playback tools, playlists, local metadata, portable backup and multi-folder library.
- Experimental optional Telegram file download/cache; no Spotify streaming service.

## Install

Choose the asset matching your operating system and processor. Linux packages require the system GTK 3, graphics, fonts and audio runtime libraries; AppImage is not a fully self-contained distro-independent bundle. Windows is an unsigned portable executable in a ZIP; extract it first. macOS requires 13 or newer; the application bundle is ad-hoc signed, not notarized; Gatekeeper may require approval for the app. No installer claims are made for untested desktops.

Source checks cover Linux, Windows and macOS core behavior, including native Linux X11 smoke. Physical GNOME Wayland, Windows/macOS desktop GUI and sound-device tests remain pending. Telegram requires separate credentials/TDLib setup on supported platforms.

Verify downloads with SHA256SUMS.txt.
