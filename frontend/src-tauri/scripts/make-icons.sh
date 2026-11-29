#!/usr/bin/env bash
# Render the macOS icon set from icons/icon.svg.
#
# The source follows the macOS icon grid: a 1024x1024 canvas with an 824x824
# rounded square inset by 100 points. The generated files are committed, so this
# only runs after the artwork changes. Requires rsvg-convert (brew install
# librsvg) and the Xcode command line tools for iconutil.
set -euo pipefail

DIR=$(cd -- "$(dirname -- "$0")/.." && pwd)
SRC="$DIR/icons/icon.svg"
OUT="$DIR/icons"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

command -v rsvg-convert >/dev/null 2>&1 || {
    echo "error: rsvg-convert is required; brew install librsvg" >&2
    exit 1
}

render() {
    rsvg-convert -w "$1" -h "$1" "$SRC" -o "$2"
}

ICONSET="$WORK/Turboist.iconset"
mkdir -p "$ICONSET"
for size in 16 32 128 256 512; do
    render "$size" "$ICONSET/icon_${size}x${size}.png"
    render "$((size * 2))" "$ICONSET/icon_${size}x${size}@2x.png"
done

iconutil -c icns "$ICONSET" -o "$OUT/icon.icns"
render 1024 "$OUT/icon.png"
render 32 "$OUT/32x32.png"
render 128 "$OUT/128x128.png"
render 256 "$OUT/128x128@2x.png"

echo "rendered $OUT/icon.icns, icon.png, 32x32.png, 128x128.png, 128x128@2x.png"
