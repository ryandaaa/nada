#!/usr/bin/env bash
# Build one genuine Linux binary, then package and validate each requested
# format. Targets are cross-compiled; no package is installed or launched.
set -euo pipefail
export LC_ALL=C GOTOOLCHAIN=local CGO_ENABLED=0
die() { printf 'nada packaging: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "missing build tool: $1"; }
if (( $# < 3 || $# > 4 )); then
    die "usage: $0 VERSION amd64|arm64 OUTDIR [APPIMAGETOOL_PATH]"
fi
version=$1
arch=$2
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "expected a numeric X.Y.Z release version"
case "$arch" in
    amd64|x86_64) arch=amd64; rpm_arch=x86_64; elf_machine='Advanced Micro Devices X86-64'; runtime_sha=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d ;;
    arm64|aarch64) arch=arm64; rpm_arch=aarch64; elf_machine=AArch64; runtime_sha=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444 ;;
    *) die "unsupported Linux target: $arch" ;;
esac
mkdir -p -- "$3"
out=$(cd -- "$3" && pwd -P)
tool_path=""
if (( $# == 4 )); then
    tool_path=$(realpath -- "$4") || die "cannot resolve supplied appimagetool"
    [[ -f "$tool_path" ]] || die "appimagetool path is not a file"
fi
runtime_path=""
if [[ -n "${NADA_APPIMAGE_RUNTIME_PATH:-}" ]]; then
    runtime_path=$(realpath -- "$NADA_APPIMAGE_RUNTIME_PATH") || die "cannot resolve supplied runtime"
    [[ -f "$runtime_path" ]] || die "runtime path is not a file"
fi
cd -- "$(dirname -- "$0")/.."
grep -F "Current source milestone: $version." README.md >/dev/null || die "VERSION does not match the source milestone in README.md"
# The workflow should pass the exact source commit's Unix timestamp. A fixed
# fallback makes local builds deterministic rather than inventing a build date.
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-0}"
[[ "$SOURCE_DATE_EPOCH" =~ ^[0-9]+$ ]] || die "invalid SOURCE_DATE_EPOCH"
read -r -a formats <<< "${NADA_LINUX_FORMATS:-deb rpm appimage tar}"
(( ${#formats[@]} > 0 )) || die "no package formats selected"
for format in "${formats[@]}"; do
    case "$format" in
        deb) need dpkg-deb ;;
        rpm) need rpmbuild; need rpm; need rpm2cpio; need cpio ;;
        appimage) need curl; need sha256sum; need unsquashfs; [[ "$(uname -m)" == x86_64 ]] || die "AppImage build tool is pinned for x86_64 Linux hosts" ;;
        tar) need tar; need gzip ;;
        *) die "unknown package format: $format" ;;
    esac
done
for tool in go file readelf sha256sum install cmp find touch; do need "$tool"; done

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM HUP
mkdir -p "$work/results" "$work/stage"
stage="$work/stage"

verify_elf() {
    local path=$1 header meta
    [[ -f "$path" && -x "$path" ]] || die "missing executable: $path"
    header=$(readelf -h "$path")
    grep -F "ELF64" <<< "$header" >/dev/null || die "expected 64-bit ELF: $path"
    grep -F "$elf_machine" <<< "$header" >/dev/null || die "wrong ELF machine: $path"
    meta=$(go version -m "$path")
    grep -F "GOOS=linux" <<< "$meta" >/dev/null
    grep -F "GOARCH=$arch" <<< "$meta" >/dev/null
    grep -F "CGO_ENABLED=0" <<< "$meta" >/dev/null
}
same_payload() {
    local root=$1
    verify_elf "$root/usr/bin/nada"
    cmp "$stage/usr/bin/nada" "$root/usr/bin/nada"
    cmp "$stage/usr/share/applications/nada.desktop" "$root/usr/share/applications/nada.desktop"
    cmp "$stage/usr/share/icons/hicolor/scalable/apps/nada.svg" "$root/usr/share/icons/hicolor/scalable/apps/nada.svg"
    cmp "$stage/usr/share/doc/nada/README.md" "$root/usr/share/doc/nada/README.md"
    cmp "$stage/usr/share/doc/nada/OFL.txt" "$root/usr/share/doc/nada/OFL.txt"
    diff -r "$stage/usr/share/doc/nada/licenses" "$root/usr/share/doc/nada/licenses"
}
set_dates() { find "$1" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +; }
write_runtime_notes() {
    cat >"$1" <<'NOTES'
Nada Linux desktop release

This is the native Go executable and its local assets, not a fully bundled
Linux distribution. GTK 3, OpenGL/EGL, fonts, X11/Wayland support and
PulseAudio or ALSA remain system libraries. Install the appropriate runtime
packages if your desktop is missing them.

Debian 13 / Ubuntu 24.04 (package names may vary by distribution):
  libc6 libgtk-3-0t64 libepoxy0 libharfbuzz0b libx11-6 libxkbcommon0
  libfontconfig1 libgl1 libegl1 libasound2t64 libpulse0
Fedora:
  glibc gtk3 libepoxy harfbuzz libX11 libxkbcommon fontconfig
  libglvnd-glx libglvnd-egl alsa-lib pulseaudio-libs
A session D-Bus and the desktop's portal are recommended.

The .deb and .rpm declare their distribution-appropriate dependencies.
The portable tar.gz can be extracted and launched with ./nada.
For AppImage, chmod +x Nada-*.AppImage and run the downloaded file. It may
use the host kernel's FUSE support; if FUSE is unavailable, use
--appimage-extract-and-run or the portable tar.gz. No root is required to
run the AppImage or portable archive. For optional Telegram, the .deb and
.rpm recommend a compatible system TDLib, installed by the package manager
when available. Portable/AppImage builds use an installed TDLib. All release packages are unsigned unless the release states
otherwise; compare their SHA-256 against the separately published manifest.
No music files or account credentials are included.
NOTES
}

mkdir -p "$stage/usr/bin" "$stage/usr/share/doc/nada"
GOOS=linux GOARCH="$arch" go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o "$stage/usr/bin/nada" ./cmd/nada
chmod 0755 "$stage/usr/bin/nada"
verify_elf "$stage/usr/bin/nada"
install -Dm644 packaging/nada.desktop "$stage/usr/share/applications/nada.desktop"
install -Dm644 packaging/nada.svg "$stage/usr/share/icons/hicolor/scalable/apps/nada.svg"
install -m644 README.md internal/assets/fonts/OFL.txt "$stage/usr/share/doc/nada/"
cp -a internal/assets/licenses "$stage/usr/share/doc/nada/"
for project_license in LICENSE LICENSE.md COPYING; do
    if [[ -f "$project_license" ]]; then
        install -m644 "$project_license" "$stage/usr/share/doc/nada/"
    fi
done
write_runtime_notes "$stage/usr/share/doc/nada/LINUX.txt"
find "$stage" -type d -exec chmod 0755 {} +
find "$stage/usr/share" -type f -exec chmod 0644 {} +
set_dates "$stage"
if command -v desktop-file-validate >/dev/null 2>&1; then
    desktop-file-validate "$stage/usr/share/applications/nada.desktop"
fi

package_deb() {
    local root="$work/deb" dest="$work/results/nada_${version}_${arch}.deb"
    mkdir -p "$root/DEBIAN"
    cp -a "$stage/." "$root/"
    cat >"$root/DEBIAN/control" <<CONTROL
Package: nada
Version: $version
Section: sound
Priority: optional
Architecture: $arch
Maintainer: Nada contributors <noreply@github.com>
Homepage: https://github.com/ryandaaa/nada
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libepoxy0, libharfbuzz0b, libx11-6, libxkbcommon0, libfontconfig1, libgl1, libegl1, libasound2t64 | libasound2, libpulse0
Recommends: xdg-desktop-portal, libtdjson1.8.38 | libtdjson1
Description: Native music player for personal audio collections
 Local library, playlists and optional Telegram audio in a desktop player.
CONTROL
    chmod 0755 "$root/DEBIAN"
    chmod 0644 "$root/DEBIAN/control"
    set_dates "$root"
    dpkg-deb -Zgzip --root-owner-group --build "$root" "$dest"
    [[ "$(dpkg-deb -f "$dest" Package)" == nada ]]
    [[ "$(dpkg-deb -f "$dest" Version)" == "$version" ]]
    [[ "$(dpkg-deb -f "$dest" Architecture)" == "$arch" ]]
    dpkg-deb -f "$dest" Recommends | grep -F "libtdjson1.8.38 | libtdjson1" >/dev/null
    mkdir -p "$work/check-deb"
    dpkg-deb -x "$dest" "$work/check-deb"
    same_payload "$work/check-deb"
    dpkg-deb -f "$dest" Package Version Architecture Depends
}

package_rpm() {
    local top="$work/rpmbuild" spec dest
    mkdir -p "$top"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}
    spec="$top/SPECS/nada.spec"
    # There is currently no project-level license declaration. Preserve all
    # existing third-party notices without inventing an upstream license.
    cat >"$spec" <<SPEC
%global debug_package %{nil}
%global _build_id_links none
%global __os_install_post %{nil}
Name: nada
Version: $version
Release: 1
Summary: Native music player for personal audio collections
License: Unspecified
URL: https://github.com/ryandaaa/nada
Requires: glibc
Requires: gtk3
Requires: libepoxy
Requires: harfbuzz
Requires: libX11
Requires: libxkbcommon
Requires: fontconfig
Requires: libglvnd-glx
Requires: libglvnd-egl
Requires: alsa-lib
Requires: pulseaudio-libs
Recommends: xdg-desktop-portal
Recommends: tdlib >= 1.8.38

%description
Local library, playlists and optional Telegram audio in a native desktop player.

%prep

%build

%install
mkdir -p "%{buildroot}"
cp -a "$stage/." "%{buildroot}/"

%files
%attr(0755,root,root) /usr/bin/nada
%attr(0644,root,root) /usr/share/applications/nada.desktop
%attr(0644,root,root) /usr/share/icons/hicolor/scalable/apps/nada.svg
/usr/share/doc/nada
SPEC
    rpmbuild -bb --target "$rpm_arch" --define "_topdir $top" \
        --define "_buildhost reproducible" \
        --define "use_source_date_epoch_as_buildtime 1" \
        --define "clamp_mtime_to_source_date_epoch 1" "$spec"
    dest="$top/RPMS/$rpm_arch/nada-$version-1.$rpm_arch.rpm"
    [[ -f "$dest" ]] || die "expected RPM not produced for $rpm_arch"
    [[ "$(rpm -qp --qf '%{NAME} %{VERSION} %{RELEASE} %{ARCH}' "$dest")" == "nada $version 1 $rpm_arch" ]]
    mkdir -p "$work/check-rpm"
    rpm2cpio "$dest" | (cd "$work/check-rpm" && cpio -idm --quiet --no-absolute-filenames)
    same_payload "$work/check-rpm"
    rpm -qp --qf '%{NAME} %{VERSION}-%{RELEASE} %{ARCH}\n' "$dest"
    rpm -qpR "$dest"
    cp -- "$dest" "$work/results/"
}

fetch_verified() {
    local url=$1 expected=$2 dest=$3 local_path=${4:-}
    if [[ -n "$local_path" ]]; then
        cp -- "$local_path" "$dest"
    else
        curl --fail --location --silent --show-error --retry 3 --connect-timeout 15 --max-time 180 \
            --proto '=https' --tlsv1.2 "$url" -o "$dest"
    fi
    printf '%s  %s\n' "$expected" "$dest" | sha256sum --check --status - || die "SHA-256 mismatch for $url"
}
package_appimage() {
    local appdir="$work/Nada.AppDir" tool="$work/appimagetool.AppImage" runtime="$work/runtime"
    local dest="$work/results/Nada-$version-$rpm_arch.AppImage" offset header
    # Pin a dated runtime, never the mutable 'continuous' release. The
    # packer and runtime hashes come from upstream GitHub release assets:
    # https://github.com/AppImage/appimagetool/releases/expanded_assets/1.9.1
    # https://github.com/AppImage/type2-runtime/releases/expanded_assets/20251108
    fetch_verified https://github.com/AppImage/appimagetool/releases/download/1.9.1/appimagetool-x86_64.AppImage \
        ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0 "$tool" "$tool_path"
    fetch_verified "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-$rpm_arch" \
        "$runtime_sha" "$runtime" "$runtime_path"
    chmod 0755 "$tool"
    mkdir -p "$appdir"
    cp -a "$stage/." "$appdir/"
    sed 's|^Exec=/usr/bin/nada %F$|Exec=nada %F|' packaging/nada.desktop >"$appdir/nada.desktop"
    cp packaging/nada.svg "$appdir/nada.svg"
    ln -s nada.svg "$appdir/.DirIcon"
    install -m644 packaging/appimage-runtime-LICENSE.txt "$appdir/usr/share/doc/nada/"
    cat >"$appdir/usr/share/doc/nada/APPIMAGE-SOURCE.txt" <<'NOTICE'
This AppImage uses the unmodified upstream AppImage type2 runtime:
https://github.com/AppImage/type2-runtime/releases/tag/20251108
Corresponding runtime source and build instructions:
https://github.com/AppImage/type2-runtime/tree/20251108
The included appimage-runtime-LICENSE.txt gives copyright and third-party
library notices. This is an independently replaceable AppImage runtime.
NOTICE
    cat >"$appdir/AppRun" <<'APPRUN'
#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
exec "$here/usr/bin/nada" "$@"
APPRUN
    chmod 0755 "$appdir/AppRun"
    set_dates "$appdir"
    if command -v desktop-file-validate >/dev/null 2>&1; then
        desktop-file-validate "$appdir/nada.desktop"
    fi
    # Use only the pinned tool, extracted instead of mounted (CI has no
    # FUSE). --runtime-file prevents an implicit upstream runtime fetch.
    ARCH="$rpm_arch" VERSION="$version" "$tool" --appimage-extract-and-run \
        --no-appstream --runtime-file "$runtime" "$appdir" "$dest"
    chmod 0755 "$dest"
    header=$(readelf -h "$dest")
    grep -F "$elf_machine" <<< "$header" >/dev/null || die "wrong AppImage runtime architecture"
    [[ "$(od -An -tx1 -j8 -N3 "$dest" | tr -d ' \n')" == 414902 ]] || die "not a type-2 AppImage"
    offset=$(stat -c%s "$runtime")
    # Extract without executing the target runtime (works for ARM64
    # generated on x86_64 as well). Verify actual binary bytes and assets.
    unsquashfs -no-progress -o "$offset" -d "$work/check-appimage" "$dest"
    same_payload "$work/check-appimage"
    [[ -x "$work/check-appimage/AppRun" ]]
    [[ -f "$work/check-appimage/nada.desktop" && -f "$work/check-appimage/nada.svg" ]]
    cmp packaging/appimage-runtime-LICENSE.txt "$work/check-appimage/usr/share/doc/nada/appimage-runtime-LICENSE.txt"
    file "$dest"
}
package_tar() {
    local name="nada-$version-linux-$arch" root dest
    root="$work/$name"; dest="$work/results/$name.tar.gz"
    mkdir -p "$root"
    install -m755 "$stage/usr/bin/nada" "$root/nada"
    cp -a "$stage/usr/share/doc/nada/." "$root/"
    install -m644 packaging/nada.svg "$root/nada.svg"
    set_dates "$root"
    tar --sort=name --mtime="@$SOURCE_DATE_EPOCH" --owner=0 --group=0 --numeric-owner \
        -C "$work" -cf - "$name" | gzip -n -9 >"$dest"
    mkdir -p "$work/check-tar"
    tar -xzf "$dest" -C "$work/check-tar"
    verify_elf "$work/check-tar/$name/nada"
    cmp "$stage/usr/bin/nada" "$work/check-tar/$name/nada"
    diff -r "$stage/usr/share/doc/nada/licenses" "$work/check-tar/$name/licenses"
    cmp packaging/nada.svg "$work/check-tar/$name/nada.svg"
}

for format in "${formats[@]}"; do
    case "$format" in
        deb) package_deb ;;
        rpm) package_rpm ;;
        appimage) package_appimage ;;
        tar) package_tar ;;
    esac
done
# Only publish locally after all requested formats were successfully verified.
# Stop rather than silently substituting a different architecture or format.
for artifact in "$work/results/"*; do
    install -m "$(stat -c%a "$artifact")" "$artifact" "$out/$(basename "$artifact")"
    sha256sum "$out/$(basename "$artifact")"
done
