#!/bin/sh
# Backward-compatible Debian-only builder. Optional VERSION ARCH OUTDIR.
set -eu
cd "$(dirname "$0")/.."
version="${1:-0.3.34}"
arch="${2:-$(dpkg --print-architecture)}"
out="${3:-dist}"
NADA_LINUX_FORMATS=deb exec bash packaging/linux-release.sh "$version" "$arch" "$out"
