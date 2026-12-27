# Nada 0.3.32

- Telegram setup is available in Nada; enter your registered app ID and hash once and receive a generated local database key for new profiles. Existing databases keep their original key. Existing environment settings remain supported.
- Debian and RPM packages recommend compatible TDLib from distribution repositories. APT or DNF can install it alongside Nada; the connector discovers supported system libraries without an explicit path.
- Accept public t.me and telegram.me channel links as well as existing @names and chat IDs. Private invite links are not joined automatically.
- The queue grip appears on hover/focus and supports drag or keyboard arrows. The current track is shown without a redundant heading. Track details no longer repeat the genre; Play/Add to playlist sits above the waveform.

## Install and limitations

Choose the package matching your operating system and processor. On Debian 13, install the local .deb using APT with recommendations enabled for automatic TDLib installation. On Fedora, install the RPM using DNF. Portable Linux and macOS packages still require an installed TDLib for Telegram; Windows Telegram remains unavailable. Default public builds require a one-time user-provided Telegram app identity from https://my.telegram.org/apps. Saved setup lives in a private local config file, not a system vault. Real account login/download remains to be tested; no account credentials are included.

Linux packages require system GTK 3, graphics, fonts and audio runtimes. Windows is unsigned portable ZIP. macOS requires 13+, ad-hoc signed and not notarized. Verify downloads with SHA256SUMS.txt.
