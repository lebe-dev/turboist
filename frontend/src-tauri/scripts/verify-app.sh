#!/usr/bin/env bash
# Verify a built Turboist.app before it is installed or shipped.
#
# Checks the bundle identifiers, the thin arm64 architecture of the shell and the
# Share extension, extension embedding, both code signatures, the App Group
# entitlement carried by both components and the version shared by the app and
# the extension. A local build stops there. A release build (--release) also
# requires a Developer ID signature, the hardened runtime, secure timestamps and
# embedded provisioning profiles. With --dmg it additionally validates the
# notarization ticket and Gatekeeper on the disk image and inspects its payload.
#
# Usage: verify-app.sh --app <Turboist.app> [--identity <codesign identity>]
#                      [--version <CFBundleShortVersionString>] [--team-id <id>]
#                      [--release] [--dmg <path.dmg>]
set -euo pipefail

APP=""
IDENTITY=""
EXPECTED_VERSION=""
EXPECTED_TEAM_ID=""
RELEASE=0
DMG=""
MOUNT=""
MOUNTED=0

usage() {
    cat <<'EOF'
Usage: verify-app.sh --app <Turboist.app> [options]

  --app <path>       app bundle to verify (required)
  --identity <name>  fail unless the app is signed by this authority
  --version <value>  fail unless CFBundleShortVersionString matches
  --team-id <id>     fail unless the team identifier matches
  --release          require a Developer ID signature, hardened runtime,
                     secure timestamps and embedded provisioning profiles
  --dmg <path>       also verify a notarized disk image and its payload
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --identity) IDENTITY=$2; shift 2 ;;
        --version) EXPECTED_VERSION=$2; shift 2 ;;
        --team-id) EXPECTED_TEAM_ID=$2; shift 2 ;;
        --release) RELEASE=1; shift ;;
        --dmg) DMG=$2; shift 2 ;;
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

cleanup() {
    if [ "$MOUNTED" = 1 ]; then
        hdiutil detach "$MOUNT" -force >/dev/null 2>&1 || true
    fi
    if [ -n "$MOUNT" ]; then
        rmdir "$MOUNT" >/dev/null 2>&1 || true
    fi
}
trap cleanup EXIT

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
BUILD=$(plutil -extract CFBundleVersion raw "$INFO")
ok "app version $VERSION ($BUILD)"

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

# The app and the extension are one product and must report one version.
EXTENSION_VERSION=$(plutil -extract CFBundleShortVersionString raw "$EXTENSION_INFO")
[ "$EXTENSION_VERSION" = "$VERSION" ] \
    || fail "extension version is '$EXTENSION_VERSION', expected '$VERSION' from the app"
EXTENSION_BUILD=$(plutil -extract CFBundleVersion raw "$EXTENSION_INFO")
[ "$EXTENSION_BUILD" = "$BUILD" ] \
    || fail "extension build is '$EXTENSION_BUILD', expected '$BUILD' from the app"
ok "extension version $EXTENSION_VERSION ($EXTENSION_BUILD)"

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
if [ -n "$EXPECTED_TEAM_ID" ] && [ "$TEAM_ID" != "$EXPECTED_TEAM_ID" ]; then
    fail "the app is signed for team '$TEAM_ID', expected '$EXPECTED_TEAM_ID'"
fi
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

APP_SIGNATURE=$(codesign -dvvv "$APP" 2>&1)
EXTENSION_SIGNATURE=$(codesign -dvvv "$EXTENSION" 2>&1)
APP_AUTHORITY=$(printf '%s\n' "$APP_SIGNATURE" | sed -n 's/^Authority=//p' | head -1)
EXTENSION_AUTHORITY=$(printf '%s\n' "$EXTENSION_SIGNATURE" | sed -n 's/^Authority=//p' | head -1)

if [ -n "$IDENTITY" ]; then
    [ "$APP_AUTHORITY" = "$IDENTITY" ] || fail "app is signed by '$APP_AUTHORITY', expected '$IDENTITY'"
    ok "signed by $IDENTITY"
fi

if [ "$RELEASE" = 1 ]; then
    case "$APP_AUTHORITY" in
        "Developer ID Application: "*) ;;
        *) fail "the app is signed by '$APP_AUTHORITY'; a release requires a Developer ID Application signature, never Apple Development or ad-hoc" ;;
    esac
    [ "$EXTENSION_AUTHORITY" = "$APP_AUTHORITY" ] \
        || fail "the extension is signed by '$EXTENSION_AUTHORITY' and the app by '$APP_AUTHORITY'; a release signs every nested component with the same Developer ID"
    ok "release signature $APP_AUTHORITY"

    printf '%s\n' "$APP_SIGNATURE" | grep -q '(runtime)' \
        || fail "the app is not signed with the hardened runtime"
    printf '%s\n' "$EXTENSION_SIGNATURE" | grep -q '(runtime)' \
        || fail "the Share extension is not signed with the hardened runtime"
    ok "hardened runtime"

    printf '%s\n' "$APP_SIGNATURE" | grep -q '^Timestamp=' \
        || fail "the app signature has no secure timestamp"
    printf '%s\n' "$EXTENSION_SIGNATURE" | grep -q '^Timestamp=' \
        || fail "the Share extension signature has no secure timestamp"
    ok "secure timestamps"

    [ -f "$APP/Contents/embedded.provisionprofile" ] \
        || fail "the app has no Contents/embedded.provisionprofile"
    [ -f "$EXTENSION/Contents/embedded.provisionprofile" ] \
        || fail "the Share extension has no Contents/embedded.provisionprofile"
    ok "embedded provisioning profiles"
fi

if [ -n "$DMG" ]; then
    [ -f "$DMG" ] || fail "no disk image at $DMG"
    DMG=$(cd -- "$(dirname -- "$DMG")" && pwd)/$(basename -- "$DMG")

    hdiutil verify -quiet "$DMG" >/dev/null || fail "hdiutil verify rejected $DMG"
    ok "disk image structure"

    STAPLE_OUT=$(xcrun stapler validate "$DMG" 2>&1) \
        || fail "the notarization ticket is not stapled to $DMG:
$STAPLE_OUT"
    ok "stapled notarization ticket"

    if ! GATEKEEPER_OUT=$(spctl -a -t open --context context:primary-signature -vv "$DMG" 2>&1); then
        fail "Gatekeeper rejected the disk image:
$GATEKEEPER_OUT"
    fi
    printf '%s\n' "$GATEKEEPER_OUT" | sed 's/^/     /'
    printf '%s\n' "$GATEKEEPER_OUT" | grep -q 'source=Notarized Developer ID' \
        || fail "Gatekeeper accepted the disk image from an unexpected source:
$GATEKEEPER_OUT"
    ok "Gatekeeper accepts the disk image"

    MOUNT=$(mktemp -d)
    # hdiutil prints a deprecation warning on recent macOS; the mount itself is
    # still the portable interface for the supported floor, so keep the output
    # for a real failure only.
    if ! ATTACH_OUT=$(hdiutil attach -readonly -nobrowse -mountpoint "$MOUNT" "$DMG" 2>&1); then
        fail "cannot mount $DMG:
$ATTACH_OUT"
    fi
    MOUNTED=1

    PAYLOAD="$MOUNT/$(basename -- "$APP")"
    [ -d "$PAYLOAD" ] || fail "the disk image does not contain $(basename -- "$APP")"
    [ -L "$MOUNT/Applications" ] || fail "the disk image has no Applications link"
    [ "$(readlink "$MOUNT/Applications")" = "/Applications" ] \
        || fail "the Applications link points at '$(readlink "$MOUNT/Applications")', expected /Applications"
    ok "disk image layout: app and Applications link"

    PAYLOAD_ID=$(plutil -extract CFBundleIdentifier raw "$PAYLOAD/Contents/Info.plist")
    [ "$PAYLOAD_ID" = "$SHELL_BUNDLE_ID" ] || fail "the payload app id is '$PAYLOAD_ID', expected '$SHELL_BUNDLE_ID'"
    PAYLOAD_VERSION=$(plutil -extract CFBundleShortVersionString raw "$PAYLOAD/Contents/Info.plist")
    [ "$PAYLOAD_VERSION" = "$VERSION" ] || fail "the payload app version is '$PAYLOAD_VERSION', expected '$VERSION'"
    codesign --verify --deep --strict "$PAYLOAD" 2>/dev/null \
        || fail "the payload app signature is not valid"
    ok "disk image payload $PAYLOAD_ID $PAYLOAD_VERSION"
fi

echo "verified: $APP"
