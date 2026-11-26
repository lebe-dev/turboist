#!/bin/sh
# Build the Share handoff probe. Local diagnostics only; not shipped.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
GROUP=""
APP=""
IDENTITY=""

usage() {
    echo "Usage: probe-share.sh --identity <codesign identity> (--group <id> | --app <Turboist.app>)"
}

while [ $# -gt 0 ]; do
    case "$1" in
        --group) GROUP=$2; shift 2 ;;
        --app) APP=$2; shift 2 ;;
        --identity) IDENTITY=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$IDENTITY" ]; then
    usage >&2
    exit 2
fi
if [ -z "$GROUP" ] && [ -n "$APP" ] && [ -f "$APP/Contents/Resources/share-group.txt" ]; then
    GROUP=$(cat "$APP/Contents/Resources/share-group.txt")
fi
if [ -z "$GROUP" ]; then
    usage >&2
    exit 2
fi

OUT="$ROOT/../target/share/shareprobe"
mkdir -p "$(dirname "$OUT")"
swiftc -O -o "$OUT" \
    "$ROOT/ShareHandoff/Sources/ShareHandoff.swift" \
    "$ROOT/probe/main.swift"

ENTITLEMENTS="$ROOT/../target/share/work/probe.entitlements"
mkdir -p "$(dirname "$ENTITLEMENTS")"
sed -e "s|@SHARE_GROUP_ID@|$GROUP|g" \
    "$ROOT/Turboist.entitlements.in" > "$ENTITLEMENTS"
codesign --force --sign "$IDENTITY" --entitlements "$ENTITLEMENTS" "$OUT"

echo "probe: $OUT"
echo "group: $GROUP"
echo "run: TURBOIST_SHARE_GROUP_ID=$GROUP $OUT list"
