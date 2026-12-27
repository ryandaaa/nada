# Nada 0.3.34

- Native illustrated Telegram onboarding, with light and dark themes, focused steps and connection progress. Existing app credentials and saved accounts are reused; accounts with indexed sources return directly to management.
- Phone and email authentication, verification codes, optional two-step password, explicit source selection, and retry/cancel states. Resending a phone code respects Telegram's reported availability and timeout. Closing setup never logs out or deletes credentials.
- First-time source selection supports Saved Messages, public channel links and accessible private channel links without joining channels. The success page distinguishes indexing and catalog persistence failures.

## Install and limitations

Choose your operating system and processor. Debian 13 supports installation of TDLib through APT recommendations. Fedora DNF can install the recommended TDLib; portable Linux/macOS require an installed TDLib. Windows Telegram remains unavailable. Default public builds require a one-time application ID/hash from my.telegram.org/apps. The new native interface and authentication requests are tested with synthetic TDLib events; no real credentials are used during CI. Existing real-login functionality was verified by the owner on Debian before this release. Progressive playback remains deferred; Telegram audio is fully downloaded and cached before playback.

Linux needs GTK 3, graphics, fonts and audio runtimes. Windows is unsigned portable ZIP. macOS requires 13+, ad-hoc signed and not notarized. Verify downloads with SHA256SUMS.txt.
