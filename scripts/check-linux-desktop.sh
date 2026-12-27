#!/bin/sh
# GTK/X11 desktop smoke in a disposable virtual display. A source build is
# the default; release jobs may supply the verified extracted package binary.
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/nada-desktop.XXXXXX")
cleanup() { rm -rf "$work"; }
trap cleanup EXIT HUP INT TERM
mkdir -p "$work/config" "$work/cache" "$work/runtime" "$work/Music"
chmod 700 "$work/runtime"
export CGO_ENABLED=0 GOTOOLCHAIN=local
if [ -n "${NADA_DESKTOP_BINARY:-}" ]; then
    install -m755 "$NADA_DESKTOP_BINARY" "$work/nada"
else
    go build -mod=readonly -buildvcs=false -o "$work/nada" ./cmd/nada
fi
export WORK="$work" XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache" XDG_RUNTIME_DIR="$work/runtime"
export LIBGL_ALWAYS_SOFTWARE=1 GDK_BACKEND=x11 XDG_SESSION_TYPE=x11
unset NADA_API_ID NADA_API_HASH NADA_DB_KEY NADA_TDJSON
xvfb-run -a -s '-screen 0 1600x1000x24' dbus-run-session -- sh -eu <<'DISPLAY_TEST'
openbox >"$WORK/wm.log" 2>&1 &
wm=$!
app=""
finish() {
    if [ -n "$app" ] && kill -0 "$app" 2>/dev/null; then kill "$app" 2>/dev/null || true; fi
    kill "$wm" 2>/dev/null || true
}
trap finish EXIT HUP INT TERM
"$WORK/nada" "$WORK/Music" >"$WORK/nada.log" 2>&1 &
app=$!
window=""
i=0
while [ "$i" -lt 100 ]; do
    if ! kill -0 "$app" 2>/dev/null; then
        cat "$WORK/nada.log" >&2
        echo 'Nada exited before its native window became visible' >&2
        exit 1
    fi
    window=$(xdotool search --onlyvisible --pid "$app" --name '^Nada$' 2>/dev/null | head -n 1 || true)
    if [ -n "$window" ]; then break; fi
    i=$((i+1)); sleep .15
done
if [ -z "$window" ]; then
    cat "$WORK/nada.log" "$WORK/wm.log" >&2
    echo 'No visible Nada window' >&2
    exit 1
fi
dimensions() {
    xdotool getwindowgeometry --shell "$window" | awk -F= '/^WIDTH=/{w=$2}/^HEIGHT=/{h=$2}END{if(w&&h)print w,h}'
}
read_size() {
    set -- $(dimensions)
    if [ "$#" -ne 2 ]; then return 1; fi
    width=$1; height=$2
}
wait_size() {
    kind=$1
    n=0
    while [ "$n" -lt 80 ]; do
        if ! kill -0 "$app" 2>/dev/null; then return 1; fi
        if read_size; then
            if [ "$kind" = mini ] && [ "$width" -lt 700 ] && [ "$height" -lt 500 ]; then return 0; fi
            if [ "$kind" = normal ] && [ "$width" -ge 780 ] && [ "$height" -ge 610 ]; then return 0; fi
        fi
        n=$((n+1)); sleep .15
    done
    return 1
}
if ! wait_size normal; then cat "$WORK/nada.log" >&2; echo 'Initial normal geometry missing' >&2; exit 1; fi
echo "Native window initially ${width}×${height}"
# Observational resident set only, including shared mappings. No threshold
# or claim about physical desktop memory; this is an empty synthetic library.
sleep 1
rss=$(ps -o rss= -p "$app" | awk '{print $1}')
[ -z "$rss" ] || echo "Empty-library process RSS: ${rss} KiB (virtual X11 fixture)"
timeout 12s xdotool windowactivate --sync "$window"
# The actual desktop shortcut changes the same visible native window.
xdotool key --clearmodifiers ctrl+shift+m
if ! wait_size mini; then cat "$WORK/nada.log" >&2; echo 'Mini geometry did not appear' >&2; exit 1; fi
echo "Mini player geometry ${width}×${height}"
xdotool key --clearmodifiers ctrl+shift+m
if ! wait_size normal; then cat "$WORK/nada.log" >&2; echo 'Normal geometry not restored' >&2; exit 1; fi
echo "Restored geometry ${width}×${height}"
xdotool key --clearmodifiers ctrl+q
i=0
while kill -0 "$app" 2>/dev/null && [ "$i" -lt 80 ]; do i=$((i+1)); sleep .15; done
if kill -0 "$app" 2>/dev/null; then
    cat "$WORK/nada.log" >&2
    echo 'Nada did not close its native window' >&2
    exit 1
fi
if ! wait "$app"; then cat "$WORK/nada.log" >&2; echo 'Nada exited with an error' >&2; exit 1; fi
app=""
echo 'Native GTK/X11 launch, mini toggle, restore and graceful close passed'
DISPLAY_TEST
