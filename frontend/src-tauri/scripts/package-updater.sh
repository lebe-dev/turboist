#!/usr/bin/env bash
# Package the updater artifacts for a signed Turboist.app:
#
#   dist/desktop/Turboist-<version>-arm64.app.tar.gz
#   dist/desktop/Turboist-<version>-arm64.app.tar.gz.sig
#   dist/desktop/latest.json
#
# The manifest points at the archive in the GitHub release tagged with the same
# version, and the archive is signed with the updater minisign key so
# tauri-plugin-updater can verify it without Apple notarization. Packaging runs
# after the Share extension is embedded and signed, so the archive carries the
# complete bundle.
#
# Nothing is published here: uploading the three files to the GitHub release is
# a separate step.
#
# Usage: package-updater.sh --app <Turboist.app> --version <version> [options]
#
# Environment:
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY           private key contents (required
#                                                  unless the path variable is set)
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH      private key file; wins over the contents
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PASSWORD  key password, when the key has one
#   TURBOIST_DESKTOP_UPDATER_REPOSITORY            owner/repo, default lebe-dev/turboist
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../../.." && pwd)

APP=""
VERSION=""
OUT=""
NOTES=""
REPOSITORY="${TURBOIST_DESKTOP_UPDATER_REPOSITORY:-lebe-dev/turboist}"

usage() {
    cat <<'EOF'
Usage: package-updater.sh --app <Turboist.app> --version <version> [options]

  --app <path>        signed app bundle, with the Share extension embedded (required)
  --version <value>   release version, also used in the artifact name (required)
  --out <dir>         output directory, default dist/desktop
  --notes <text>      manifest notes; when omitted the app shows the GitHub release body
  --notes-file <path> read the manifest notes from a file
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --version) VERSION=$2; shift 2 ;;
        --out) OUT=$2; shift 2 ;;
        --notes) NOTES=$2; shift 2 ;;
        --notes-file) NOTES_FILE=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$APP" ] || [ -z "$VERSION" ]; then
    usage >&2
    exit 2
fi

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

[ -d "$APP" ] || fail "no app bundle at $APP"
APP=$(cd -- "$APP" && pwd)
[ -f "$APP/Contents/Info.plist" ] || fail "not an app bundle (no Contents/Info.plist): $APP"

# The same version grammar the updater client understands: a stable release or
# a beta of one.
printf '%s' "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-beta\.[0-9]+)?$' \
    || fail "the version '$VERSION' is not X.Y.Z or X.Y.Z-beta.N"

APP_VERSION=$(plutil -extract CFBundleShortVersionString raw "$APP/Contents/Info.plist")
[ "$APP_VERSION" = "$VERSION" ] \
    || fail "the app reports version '$APP_VERSION', expected '$VERSION'"

if [ -z "$OUT" ]; then
    OUT="$ROOT/dist/desktop"
fi
mkdir -p "$OUT"
OUT=$(cd -- "$OUT" && pwd)

for tool in tar gzip plutil python3; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is required to package an update"
done

KEY_PATH="${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH:-}"
KEY_DATA="${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY:-}"
KEY_PASSWORD="${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PASSWORD:-}"
SIGN_ARGS=(--app-version "$VERSION")
if [ -n "$KEY_PATH" ]; then
    [ -r "$KEY_PATH" ] || fail "no readable updater key at $KEY_PATH"
    SIGN_ARGS+=(--private-key-path "$KEY_PATH")
elif [ -n "$KEY_DATA" ]; then
    SIGN_ARGS+=(--private-key "$KEY_DATA")
else
    fail "no updater key: set TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH or TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY"
fi
if [ -n "$KEY_PASSWORD" ]; then
    SIGN_ARGS+=(--password "$KEY_PASSWORD")
fi

if [ -n "${NOTES_FILE:-}" ]; then
    [ -r "$NOTES_FILE" ] || fail "no readable notes file at $NOTES_FILE"
    NOTES=$(cat "$NOTES_FILE")
fi

NAME="Turboist-$VERSION-arm64.app.tar.gz"
APP_NAME=$(basename -- "$APP")
ARCHIVE="$OUT/$NAME"
SIGNATURE="$ARCHIVE.sig"
MANIFEST="$OUT/latest.json"

# The archive is staged under its final name, so the signature names the file it
# belongs to, and only moves into place once the manifest is written too.
STAGING="$OUT/.updater-staging"
rm -rf "$STAGING"
mkdir -p "$STAGING"
ARCHIVE_PARTIAL="$STAGING/$NAME"
MANIFEST_PARTIAL="$STAGING/latest.json"

cleanup() {
    rm -rf "$STAGING"
}
trap cleanup EXIT

# The archive root must be Turboist.app, which is what the updater replaces.
echo "==> compressing $NAME"
(
    cd -- "$(dirname -- "$APP")"
    COPYFILE_DISABLE=1 tar -czf "$ARCHIVE_PARTIAL" "$(basename -- "$APP")"
)
gzip -t "$ARCHIVE_PARTIAL"
tar -tzf "$ARCHIVE_PARTIAL" | grep -qx "$APP_NAME/Contents/Info.plist" \
    || fail "the archive does not hold $APP_NAME at its root"
ok "archive $(du -h "$ARCHIVE_PARTIAL" | cut -f1 | tr -d ' ')"

echo "==> signing the archive"
(
    cd -- "$ROOT/frontend"
    yarn tauri signer sign "${SIGN_ARGS[@]}" "$ARCHIVE_PARTIAL"
)
[ -s "$ARCHIVE_PARTIAL.sig" ] || fail "signing produced no signature"
SIGNATURE_TEXT=$(tr -d '\n' < "$ARCHIVE_PARTIAL.sig")
[ -n "$SIGNATURE_TEXT" ] || fail "the signature is empty"
ok "signed with the updater key"

URL="https://github.com/$REPOSITORY/releases/download/$VERSION/$NAME"
NOTES="$NOTES" VERSION="$VERSION" URL="$URL" SIGNATURE_TEXT="$SIGNATURE_TEXT" \
    python3 - "$MANIFEST_PARTIAL" <<'PY'
import json
import os
import sys
from datetime import datetime, timezone

manifest = {
    "version": os.environ["VERSION"],
    "pub_date": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "platforms": {
        "darwin-aarch64": {
            "signature": os.environ["SIGNATURE_TEXT"],
            "url": os.environ["URL"],
        }
    },
}
notes = os.environ.get("NOTES", "")
if notes:
    manifest["notes"] = notes
with open(sys.argv[1], "w", encoding="utf-8") as handle:
    json.dump(manifest, handle, indent=2, ensure_ascii=False)
    handle.write("\n")
PY
python3 -c 'import json, sys; json.load(open(sys.argv[1]))' "$MANIFEST_PARTIAL"
ok "manifest latest.json"

# Files only appear under their release names once all three are complete.
mv -f "$ARCHIVE_PARTIAL" "$ARCHIVE"
mv -f "$ARCHIVE_PARTIAL.sig" "$SIGNATURE"
mv -f "$MANIFEST_PARTIAL" "$MANIFEST"

echo ""
echo "==> updater artifacts ready (not published)"
echo "    archive:   $ARCHIVE"
echo "    signature: $SIGNATURE"
echo "    manifest:  $MANIFEST"
echo "    upload all three to the GitHub release tagged $VERSION"
