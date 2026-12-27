#!/bin/sh
# Source build verification only. Outputs are temporary, never installers.
set -eu
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=local CGO_ENABLED=0
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
if [ "$#" -eq 0 ]; then
    set -- linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64
fi
go version
for target in "$@"; do
    case "$target" in
        linux/amd64|linux/arm64|windows/amd64|darwin/amd64|darwin/arm64) ;;
        *) printf 'Unsupported check target: %s\n' "$target" >&2; exit 2 ;;
    esac
    os=${target%/*}
    arch=${target#*/}
    output="$work/nada-$os-$arch"
    case "$os" in windows) output="$output.exe";; esac
    printf '\n== Checking %s ==\n' "$target"
    if [ "$os" = windows ]; then
        # Desktop executable without an extra console window. Still unsigned.
        GOOS="$os" GOARCH="$arch" go build -mod=readonly -buildvcs=false -trimpath -ldflags="-H=windowsgui" -o "$output" ./cmd/nada
    else
        GOOS="$os" GOARCH="$arch" go build -mod=readonly -buildvcs=false -trimpath -o "$output" ./cmd/nada
    fi
    details=$(go version -m "$output")
    printf '%s\n' "$details"
    printf '%s\n' "$details" | grep -F "GOOS=$os" >/dev/null
    printf '%s\n' "$details" | grep -F "GOARCH=$arch" >/dev/null
    if command -v file >/dev/null 2>&1; then file "$output"; fi
done
