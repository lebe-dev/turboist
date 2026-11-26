#!/usr/bin/env bash
# Verify a locally built Turboist.app before it is installed or inspected.
#
# Checks the bundle identifiers, the thin arm64 architecture of the shell and
# the Share extension, extension embedding, both code signatures and the App
# Group entitlement carried by both components. Local builds only: no Developer
# ID, provisioning profile, notarization or publication is involved.
#
# Usage: verify-app.sh --app <Turboist.app> [--identity <codesign identity>]
#                      [--version <CFBundleShortVersionString>]
set -euo pipefail

APP=""
IDENTITY=""
EXPECTED_VERSION=""

usage() {
    cat <<'EOF'
Usage: verify-app.sh --app <Turboist.app> [options]

  --app <path>       app bundle to verify (required)
  --identity <name>  fail unless the app is signed by this authority
  --version <value>  fail unless CFBundleShortVersionString matches
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --identity) IDENTITY=$2; shift 2 ;;
        --version) EXPECTED_VERSION=$2; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$APP" ]; then
    usage >&2
    exit 2
fi

SHELL_BUNDLE_ID="ru.tinyops.turboist.desktop"
EXTENSION_BUNDLE_ID="ru.tinyops.turboist.desktop.share"
EXTENSION_SUFFIX=".ru.tinyops.turboist.desktop.share"

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

[ -d "$APP" ] || fail "no app bundle at $APP"
APP=$(cd -- "$APP" && pwd)
INFO="$APP/Contents/Info.plist"
[ -f "$INFO" ] || fail "not an app bundle (no Contents/Info.plist): $APP"

BUNDLE_ID=$(plutil -extract CFBundleIdentifier raw "$INFO")
[ "$BUNDLE_ID" = "$SHELL_BUNDLE_ID" ] || fail "shell bundle id is '$BUNDLE_ID', expected '$SHELL_BUNDLE_ID'"
ok "shell bundle id $BUNDLE_ID"

EXECUTABLE=$(plutil -extract CFBundleExecutable raw "$INFO")
BINARY="$APP/Contents/MacOS/$EXECUTABLE"
[ -x "$BINARY" ] || fail "shell executable is missing: $BINARY"
ARCHS=$(lipo -archs "$BINARY")
[ "$ARCHS" = "arm64" ] || fail "shell is '$ARCHS', expected a thin arm64 binary"
ok "shell architecture arm64"

MINIMUM=$(plutil -extract LSMinimumSystemVersion raw "$INFO" 2>/dev/null || true)
[ -n "$MINIMUM" ] || fail "LSMinimumSystemVersion is missing"
ok "minimum macOS $MINIMUM"

VERSION=$(plutil -extract CFBundleShortVersionString raw "$INFO")
if [ -n "$EXPECTED_VERSION" ]; then
    [ "$VERSION" = "$EXPECTED_VERSION" ] || fail "app version is '$VERSION', expected '$EXPECTED_VERSION'"
fi
ok "app version $VERSION"

EXTENSION="$APP/Contents/PlugIns/TurboistShare.appex"
[ -d "$EXTENSION" ] || fail "the Share extension is not embedded at Contents/PlugIns/TurboistShare.appex"
EXTENSION_INFO="$EXTENSION/Contents/Info.plist"
EXTENSION_ID=$(plutil -extract CFBundleIdentifier raw "$EXTENSION_INFO")
[ "$EXTENSION_ID" = "$EXTENSION_BUNDLE_ID" ] || fail "extension bundle id is '$EXTENSION_ID', expected '$EXTENSION_BUNDLE_ID'"
ok "extension id $EXTENSION_ID"

EXTENSION_BINARY="$EXTENSION/Contents/MacOS/$(plutil -extract CFBundleExecutable raw "$EXTENSION_INFO")"
[ -x "$EXTENSION_BINARY" ] || fail "extension executable is missing: $EXTENSION_BINARY"
EXTENSION_ARCHS=$(lipo -archs "$EXTENSION_BINARY")
[ "$EXTENSION_ARCHS" = "arm64" ] || fail "extension is '$EXTENSION_ARCHS', expected a thin arm64 binary"
ok "extension architecture arm64"

entitlements() {
    codesign -d --entitlements :- "$1" 2>/dev/null
}

entitlement_array() {
    # plutil reads the key path with escaped dots, so a bundle key such as
    # com.apple.security.application-groups stays a single component.
    entitlements "$1" | plutil -extract "$2" json -o - - 2>/dev/null || true
}

entitlement_scalar() {
    entitlements "$1" | plutil -extract "$2" raw -o - - 2>/dev/null || true
}

TEAM_ID=$(codesign -dvvv "$APP" 2>&1 | sed -n 's/^TeamIdentifier=//p' | head -1)
[ -n "$TEAM_ID" ] || fail "the app has no TeamIdentifier"
[ "$TEAM_ID" != "not set" ] || fail "the app is ad-hoc signed; a sandboxed App Group needs a team identity"
GROUP_ID="$TEAM_ID$EXTENSION_SUFFIX"
ok "team $TEAM_ID, App Group $GROUP_ID"

codesign --verify --strict "$EXTENSION" 2>/dev/null || fail "the Share extension signature is not valid"
codesign --verify --deep --strict "$APP" 2>/dev/null || fail "the app signature is not valid (or the nested extension is unsigned)"
ok "signatures valid"

APP_GROUPS=$(entitlement_array "$APP" 'com\.apple\.security\.application-groups')
printf '%s' "$APP_GROUPS" | grep -qF "\"$GROUP_ID\"" \
    || fail "the app does not carry the App Group entitlement $GROUP_ID"
ok "app entitlement application-groups"

EXTENSION_GROUPS=$(entitlement_array "$EXTENSION" 'com\.apple\.security\.application-groups')
printf '%s' "$EXTENSION_GROUPS" | grep -qF "\"$GROUP_ID\"" \
    || fail "the extension does not carry the App Group entitlement $GROUP_ID"
ok "extension entitlement application-groups"

EXTENSION_SANDBOX=$(entitlement_scalar "$EXTENSION" 'com\.apple\.security\.app-sandbox')
[ "$EXTENSION_SANDBOX" = "true" ] || fail "the Share extension is not sandboxed"
ok "extension sandbox enabled"

GROUP_FILE="$APP/Contents/Resources/share-group.txt"
[ -f "$GROUP_FILE" ] || fail "Contents/Resources/share-group.txt is missing"
[ "$(cat "$GROUP_FILE")" = "$GROUP_ID" ] || fail "share-group.txt says '$(cat "$GROUP_FILE")', expected '$GROUP_ID'"
ok "share-group.txt"

if [ -n "$IDENTITY" ]; then
    AUTHORITY=$(codesign -dvvv "$APP" 2>&1 | sed -n 's/^Authority=//p' | head -1)
    [ "$AUTHORITY" = "$IDENTITY" ] || fail "app is signed by '$AUTHORITY', expected '$IDENTITY'"
    ok "signed by $IDENTITY"
fi

echo "verified: $APP"
