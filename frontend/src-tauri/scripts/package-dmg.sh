#!/usr/bin/env bash
# Build a disk image with an install-friendly layout: the app and a link to
# /Applications. The app must already be signed; this script does not sign,
# notarize or staple anything.
#
# Usage: package-dmg.sh --app <Turboist.app> --output <path.dmg> --volume-name <name>
set -euo pipefail

APP=""
OUTPUT=""
VOLUME_NAME=""

usage() {
    cat <<'EOF'
Usage: package-dmg.sh --app <Turboist.app> --output <path.dmg> [--volume-name <name>]

  --app <path>          signed app bundle to package (required)
  --output <path>       disk image to write (required)
  --volume-name <name>  volume name shown in Finder (default: Turboist)
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --output) OUTPUT=$2; shift 2 ;;
        --volume-name) VOLUME_NAME=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$APP" ] || [ -z "$OUTPUT" ]; then
    usage >&2
    exit 2
fi

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

[ -d "$APP" ] || fail "no app bundle at $APP"
APP=$(cd -- "$APP" && pwd)
[ -f "$APP/Contents/Info.plist" ] || fail "not an app bundle (no Contents/Info.plist): $APP"
command -v hdiutil >/dev/null 2>&1 || fail "hdiutil is required to build the disk image"
command -v ditto >/dev/null 2>&1 || fail "ditto is required to copy the app"

VOLUME_NAME="${VOLUME_NAME:-Turboist}"
APP_NAME=$(basename -- "$APP")
OUTPUT_DIR=$(dirname -- "$OUTPUT")
mkdir -p "$OUTPUT_DIR"
OUTPUT=$(cd -- "$OUTPUT_DIR" && pwd)/$(basename -- "$OUTPUT")

STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

# ditto keeps the bundle intact, including its signature and resource forks.
ditto "$APP" "$STAGE/$APP_NAME"
ln -s /Applications "$STAGE/Applications"

rm -f "$OUTPUT"
echo "==> creating $OUTPUT"
hdiutil create -quiet -ov -format UDZO -fs HFS+ \
    -volname "$VOLUME_NAME" -srcfolder "$STAGE" "$OUTPUT" >/dev/null
hdiutil verify -quiet "$OUTPUT" >/dev/null || fail "hdiutil verify rejected the new disk image"

ok "disk image $OUTPUT"
ok "payload $APP_NAME and the Applications link"
