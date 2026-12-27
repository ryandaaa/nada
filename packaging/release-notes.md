# Nada 0.3.33

- Remove saved Telegram sources from Nada, with explicit confirmation and atomic catalog persistence. No Telegram messages, memberships or downloaded files are deleted. Playlist and like references are retained for re-adding sources.
- Paste private t.me/c/ message links directly; Nada converts the channel ID automatically. Private invite links are checked only for already accessible permanent chats, without joining.
- Telegram still downloads a complete file before playback and reuses its validated local cache. Progressive decoding is intentionally deferred until a separate cancellation-safe decoder is tested.

## Install and limitations

Choose the package matching your operating system and processor. On Debian 13, install the local .deb with APT recommendations enabled to install TDLib automatically. Fedora DNF can install the recommended TDLib. Portable Linux/macOS use an installed TDLib; Windows Telegram remains unavailable. Default public builds require a one-time user app ID/hash from my.telegram.org/apps. The owner verified real login and Saved Messages on Debian; private invite handling and source removal are tested with synthetic fixtures, not a real account.

Linux packages require system GTK 3, graphics, fonts and audio runtimes. Windows is an unsigned portable ZIP. macOS requires 13+, ad-hoc signed and not notarized. Verify downloads with SHA256SUMS.txt.
