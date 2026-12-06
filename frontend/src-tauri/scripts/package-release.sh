#!/usr/bin/env bash
# Package a signed and verified Turboist.app as the release artifacts:
#
#   dist/desktop/Turboist-<version>-arm64.dmg
#   dist/desktop/Turboist-<version>-arm64.dmg.sha256
#   dist/desktop/Turboist-<version>-arm64.app.tar.gz
#   dist/desktop/Turboist-<version>-arm64.app.tar.gz.sig
#   dist/desktop/latest.json
#
# The disk image gets the install-friendly layout, is submitted to notarytool,
# gets its ticket stapled and is checked with Gatekeeper and verify-app.sh. The
# updater archive is signed with the updater minisign key and described by
# latest.json. Publishing, tagging and pushing are not part of this script.
#
# Notarization credentials come from the environment, never from the repository:
#   TURBOIST_DESKTOP_NOTARY_PROFILE     notarytool keychain profile
#   TURBOIST_DESKTOP_NOTARY_APPLE_ID    Apple ID
#   TURBOIST_DESKTOP_NOTARY_PASSWORD    app-specific password
#   TURBOIST_DESKTOP_NOTARY_TEAM_ID     team id of that Apple ID
#
# The updater artifacts need the minisign key as well, from
# TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH (or the key contents in
# TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY) and its password when it has one.
#
# Usage: package-release.sh --app <Turboist.app> --version <version>
#                           --identity <codesign identity> [--team-id <TEAMID>]
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../../.." && pwd)
APP=""
VERSION=""
IDENTITY=""
TEAM_ID=""

usage() {
    cat <<'EOF'
Usage: package-release.sh --app <Turboist.app> --version <version> --identity <name> [options]

  --app <path>        signed and verified app bundle (required)
  --version <value>   release version, also used in the artifact name (required)
  --identity <name>   Developer ID Application identity the app is signed with
  --team-id <id>      Apple team id; checked before notarization when given
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --version) VERSION=$2; shift 2 ;;
        --identity) IDENTITY=$2; shift 2 ;;
        --team-id) TEAM_ID=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$APP" ] || [ -z "$VERSION" ] || [ -z "$IDENTITY" ]; then
    usage >&2
    exit 2
fi

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

NOTARY_PROFILE="${TURBOIST_DESKTOP_NOTARY_PROFILE:-}"
NOTARY_APPLE_ID="${TURBOIST_DESKTOP_NOTARY_APPLE_ID:-}"
NOTARY_PASSWORD="${TURBOIST_DESKTOP_NOTARY_PASSWORD:-}"
NOTARY_TEAM_ID="${TURBOIST_DESKTOP_NOTARY_TEAM_ID:-}"

NOTARY_MISSING=""
if [ -z "$NOTARY_PROFILE" ]; then
    [ -n "$NOTARY_APPLE_ID" ] || NOTARY_MISSING="$NOTARY_MISSING TURBOIST_DESKTOP_NOTARY_APPLE_ID"
    [ -n "$NOTARY_PASSWORD" ] || NOTARY_MISSING="$NOTARY_MISSING TURBOIST_DESKTOP_NOTARY_PASSWORD"
    [ -n "$NOTARY_TEAM_ID" ] || NOTARY_MISSING="$NOTARY_MISSING TURBOIST_DESKTOP_NOTARY_TEAM_ID"
fi
if [ -n "$NOTARY_MISSING" ]; then
    if [ -z "$NOTARY_APPLE_ID$NOTARY_PASSWORD$NOTARY_TEAM_ID" ]; then
        echo "error: no notarization credential is set." >&2
    else
        echo "error: the notarization credential is incomplete:$NOTARY_MISSING" >&2
    fi
    echo "  Set TURBOIST_DESKTOP_NOTARY_PROFILE, or all three Apple ID values." >&2
    exit 1
fi

# Every desktop release carries an updater manifest, so an update key is part of
# the release inputs rather than an optional extra.
if [ -z "${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY:-}" ] \
    && [ -z "${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH:-}" ]; then
    echo "error: no updater key is set." >&2
    echo "  Set TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH, or TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY." >&2
    exit 1
fi

[ -d "$APP" ] || fail "no app bundle at $APP"
APP=$(cd -- "$APP" && pwd)
printf '%s' "$VERSION" | grep -Eq '^[0-9]+(\.[0-9]+){1,2}$' \
    || fail "the version '$VERSION' is not dotted numeric"
for tool in hdiutil shasum spctl; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is required for the release artifact"
done

OUT="$ROOT/dist/desktop"
DMG="$OUT/Turboist-$VERSION-arm64.dmg"
CHECKSUM="$DMG.sha256"
mkdir -p "$OUT"

# The image is built and notarized under a temporary name and only becomes the
# release artifact once the ticket is stapled and verified. A failed run leaves
# no image behind and never replaces a previous good one.
PARTIAL="$OUT/.Turboist-$VERSION-arm64.partial.dmg"
trap 'rm -f "$PARTIAL"' EXIT

echo "==> packaging $PARTIAL"
"$ROOT/frontend/src-tauri/scripts/package-dmg.sh" \
    --app "$APP" --output "$PARTIAL" --volume-name "Turboist $VERSION"

json_field() {
    python3 -c 'import json, sys
try:
    print(json.load(sys.stdin).get(sys.argv[1], ""))
except Exception:
    print("")' "$1"
}

echo "==> submitting to notarytool (this can take a few minutes)"
if [ -n "$NOTARY_PROFILE" ]; then
    NOTARY_ARGS=(--keychain-profile "$NOTARY_PROFILE")
else
    NOTARY_ARGS=(--apple-id "$NOTARY_APPLE_ID" --password "$NOTARY_PASSWORD" --team-id "$NOTARY_TEAM_ID")
fi
RESULT=""
if ! RESULT=$(xcrun notarytool submit "$PARTIAL" "${NOTARY_ARGS[@]}" --wait --output-format json 2>&1); then
    printf '%s\n' "$RESULT" >&2
    fail "the notarization submission failed"
fi
STATUS=$(printf '%s' "$RESULT" | json_field status)
SUBMISSION_ID=$(printf '%s' "$RESULT" | json_field id)
if [ -z "$STATUS" ]; then
    case "$RESULT" in
        *'"status":"Accepted"'*|*'status: Accepted'*) STATUS="Accepted" ;;
    esac
fi
if [ "$STATUS" != "Accepted" ]; then
    echo "error: notarization was not accepted (status: ${STATUS:-unknown}, id: ${SUBMISSION_ID:-unknown})" >&2
    echo "  Inspect it with 'xcrun notarytool log <id>' and the same credential flags." >&2
    exit 1
fi
ok "notarization accepted (id ${SUBMISSION_ID:-unknown})"

echo "==> stapling the ticket"
xcrun stapler staple "$PARTIAL"
xcrun stapler validate "$PARTIAL"

echo "==> verifying the artifact"
VERIFY_ARGS=(--app "$APP" --release --dmg "$PARTIAL" --version "$VERSION")
if [ -n "$IDENTITY" ]; then
    VERIFY_ARGS+=(--identity "$IDENTITY")
fi
if [ -n "$TEAM_ID" ]; then
    VERIFY_ARGS+=(--team-id "$TEAM_ID")
fi
"$ROOT/frontend/src-tauri/scripts/verify-app.sh" "${VERIFY_ARGS[@]}"

echo "==> writing the artifact and its checksum"
mv -f "$PARTIAL" "$DMG"
(
    cd "$OUT"
    shasum -a 256 "$(basename -- "$DMG")" > "$(basename -- "$CHECKSUM")"
)
ok "checksum $(cat "$CHECKSUM")"

echo "==> packaging the updater artifacts"
"$ROOT/frontend/src-tauri/scripts/package-updater.sh" \
    --app "$APP" --version "$VERSION" --out "$OUT"

echo ""
echo "==> release artifacts ready (not published)"
echo "    image:     $DMG"
echo "    checksum:  $CHECKSUM"
echo "    update:    $OUT/Turboist-$VERSION-arm64.app.tar.gz"
echo "    signature: $OUT/Turboist-$VERSION-arm64.app.tar.gz.sig"
echo "    manifest:  $OUT/latest.json"
