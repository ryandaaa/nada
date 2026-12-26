#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
out=dist
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work"/DEBIAN "$work"/usr/bin "$work"/usr/share/doc/nada
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$work/usr/bin/nada" .
install -Dm644 packaging/nada.desktop "$work/usr/share/applications/nada.desktop"
install -Dm644 packaging/nada.svg "$work/usr/share/icons/hicolor/scalable/apps/nada.svg"
cp README.md fonts/OFL.txt "$work/usr/share/doc/nada/"
cp -r licenses "$work/usr/share/doc/nada/"
cat >"$work/DEBIAN/control" <<'CONTROL'
Package: nada
Version: 0.3.22
Section: sound
Priority: optional
Architecture: amd64
Maintainer: Nada contributors <noreply@github.com>
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libepoxy0, libharfbuzz0b, libx11-6, libxkbcommon0, libfontconfig1, libgl1, libegl1, libasound2t64 | libasound2, libpulse0
Recommends: xdg-desktop-portal
Description: Native music player for personal audio collections
 Local library, playlists and optional Telegram audio in a desktop player.
CONTROL
dpkg-deb -Zgzip --root-owner-group --build "$work" "$out/nada_0.3.22_amd64.deb"
