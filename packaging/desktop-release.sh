#!/usr/bin/env bash
# Build one self-contained, unsigned or ad-hoc-signed desktop ZIP.
set -euo pipefail
if [ "$#" -ne 4 ]; then
  echo "Usage: $0 VERSION GOOS GOARCH OUTDIR" >&2; exit 2
fi
version=$1; target_os=$2; arch=$3; out=$4
[[ $version =~ ^(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$ ]] || { echo "Expected numeric x.y.z release version" >&2; exit 2; }
case "$target_os/$arch" in
  windows/amd64) platform=windows ;;
  darwin/amd64|darwin/arm64) platform=macos ;;
  *) echo "Unsupported release target: $target_os/$arch" >&2; exit 2;;
esac
mkdir -p "$out"
out=$(cd "$out" && pwd)
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT HUP INT TERM
# Copy only the current source files and explicitly embedded assets; no
# .git, profile files, state, credentials, .build directory, or HOME.
src="$work/src"
mkdir -p "$src"
cp go.mod go.sum "$src/"
cp -R cmd internal "$src/"
export CGO_ENABLED=0 GOTOOLCHAIN=local
ldflags="-s -w -X github.com/egoist/mygo.packageName=Nada -X github.com/egoist/mygo.packageVersion=$version -X github.com/egoist/mygo.packageIdentifier=io.github.ryandaaa.nada"
payload="$work/payload"
mkdir -p "$payload"
sign_mode=unsigned
expect_icon=0
if [ "$target_os" = windows ]; then
  app="$payload/Nada"
  mkdir -p "$app"
  binary="$app/Nada.exe"
  cp packaging/nada.ico "$app/Nada.ico"
  if command -v x86_64-w64-mingw32-windres >/dev/null 2>&1 && command -v cpp >/dev/null 2>&1; then
    cp packaging/nada.ico "$work/nada.ico"
    cp packaging/nada-windows.manifest "$work/nada.manifest"
    IFS=. read -r major minor patch <<< "$version"
    cat > "$work/nada.rc" <<RC
1 ICON "nada.ico"
1 24 "nada.manifest"
1 VERSIONINFO
 FILEVERSION $major,$minor,$patch,0
 PRODUCTVERSION $major,$minor,$patch,0
 FILEFLAGSMASK 0x3fL
 FILEFLAGS 0x0L
 FILEOS 0x40004L
 FILETYPE 0x1L
 FILESUBTYPE 0x0L
 BEGIN
   BLOCK "StringFileInfo"
   BEGIN
     BLOCK "040904B0"
     BEGIN
       VALUE "CompanyName", "Nada contributors"
       VALUE "FileDescription", "Nada"
       VALUE "FileVersion", "$version"
       VALUE "InternalName", "Nada"
       VALUE "OriginalFilename", "Nada.exe"
       VALUE "ProductName", "Nada"
       VALUE "ProductVersion", "$version"
     END
   END
   BLOCK "VarFileInfo"
   BEGIN
     VALUE "Translation", 0x409, 1200
   END
 END
RC
    (cd "$work" && x86_64-w64-mingw32-windres --preprocessor="$(command -v cpp)" --input-format=rc --output-format=coff --target=pe-x86-64 -i nada.rc -o "$src/cmd/nada/nada_windows_amd64.syso")
    expect_icon=1
  elif [ "${NADA_REQUIRE_WIN_ICON:-0}" = 1 ]; then
    echo "Install binutils-mingw-w64-x86-64 and cpp to embed Windows resources" >&2; exit 1
  else
    echo "Warning: no Windows resource compiler; ZIP includes separate ICO, EXE has no embedded icon" >&2
  fi
  (cd "$src" && GOOS=windows GOARCH="$arch" go build -mod=readonly -buildvcs=false -trimpath -ldflags="$ldflags -H=windowsgui" -o "$binary" ./cmd/nada)
  docs="$app"
  cp README.md internal/assets/fonts/OFL.txt "$docs/"
  cp -R internal/assets/licenses "$docs/licenses"
  cat > "$app/OPEN.txt" <<'TXT'
Extract the entire ZIP before opening Nada.exe. No installer or administrator
access is required. This executable is not Authenticode signed; Windows may
display a reputation warning. Verify the source/release and published SHA256
before deciding whether to run it. Do not weaken system-wide security settings.
Local music playback needs no Telegram account. Telegram is unavailable on this Windows build.
TXT
else
  app="$payload/Nada.app"
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  binary="$app/Contents/MacOS/Nada"
  (cd "$src" && GOOS=darwin GOARCH="$arch" go build -mod=readonly -buildvcs=false -trimpath -ldflags="$ldflags" -o "$binary" ./cmd/nada)
  chmod 755 "$binary"
  docs="$app/Contents/Resources"
  cp packaging/nada.icns "$docs/Nada.icns"
  cp README.md internal/assets/fonts/OFL.txt "$docs/"
  cp -R internal/assets/licenses "$docs/licenses"
  cat > "$docs/OPEN.txt" <<'TXT'
Extract the ZIP and move Nada.app into Applications if desired. This app
is not Developer ID signed or notarized. macOS can show a Gatekeeper warning;
follow the OS's standard per-app review process only if you trust the
source/release and have verified the published SHA256. Do not disable
Gatekeeper globally. Local playback does not require TDLib; optional Telegram detects compatible installed TDLib.
TXT
  python3 "$root/packaging/desktop-release.py" plist "$app" "$version" "$arch"
  if [ "$(uname -s)" = Darwin ] && command -v codesign >/dev/null 2>&1; then
    codesign --force --sign - --timestamp=none "$app"
    codesign --verify --deep --strict --verbose=2 "$app"
    sign_mode=adhoc
  elif [ "${NADA_REQUIRE_MAC_SIGN:-0}" = 1 ]; then
    echo "Mac release requires ad hoc bundle signing on macOS" >&2; exit 1
  else
    echo "Warning: cross-built app bundle not signed on macOS" >&2
  fi
fi
# Verify actual executable metadata rather than relying on the filename.
details=$(go version -m "$binary")
printf '%s\n' "$details" | grep -F "GOOS=$target_os" >/dev/null
printf '%s\n' "$details" | grep -F "GOARCH=$arch" >/dev/null
asset="nada_${version}_${platform}_${arch}.zip"
python3 "$root/packaging/desktop-release.py" zip "$payload" "$work/$asset" "$version" "$target_os" "$arch" "$expect_icon" "$sign_mode"
if [ "$target_os" = darwin ] && [ "$sign_mode" = adhoc ]; then
  mkdir "$work/unpacked"
  ditto -x -k "$work/$asset" "$work/unpacked"
  codesign --verify --deep --strict --verbose=2 "$work/unpacked/Nada.app"
fi
mv -f -- "$work/$asset" "$out/$asset"
printf '%s\n' "$out/$asset"
