#!/bin/sh
# Embed and sign the Turboist Share extension in a packaged Tauri app.
#
# The app must already exist (build it with `yarn tauri build` first). The
# script compiles the Swift extension, writes it to Contents/PlugIns, writes
# the App Group identifier into the app, signs the extension, then re-signs the
# app. Both signatures must carry the same application group.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
APP=""
IDENTITY=""
TEAM_ID=""
APP_PROFILE=""
EXTENSION_PROFILE=""
ENABLE=0
RUNTIME=0

usage() {
    cat <<'EOF'
Usage: build-share.sh --app <Turboist.app> --identity <codesign identity> [options]

Options:
  --app <path>                 Packaged .app to modify (required).
  --identity <name>            Code signing identity (required).
  --team-id <id>               Apple team identifier; parsed from the identity
                               when it contains "(TEAMID)".
  --app-profile <path>         Developer ID provisioning profile for the app.
  --extension-profile <path>   Developer ID provisioning profile for the appex.
  --enable                     Enable the extension for this user (pluginkit).
  --runtime                    Sign with the hardened runtime and timestamp.

The group identifier is <TEAM_ID>.ru.tinyops.turboist.desktop.share. macOS
requires an application group to start with the team identifier, so the frozen
bundle family follows the prefix.
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --app) APP=$2; shift 2 ;;
        --identity) IDENTITY=$2; shift 2 ;;
        --team-id) TEAM_ID=$2; shift 2 ;;
        --app-profile) APP_PROFILE=$2; shift 2 ;;
        --extension-profile) EXTENSION_PROFILE=$2; shift 2 ;;
        --enable) ENABLE=1; shift ;;
        --runtime) RUNTIME=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

if [ -z "$APP" ] || [ -z "$IDENTITY" ]; then
    usage >&2
    exit 2
fi
if [ "$IDENTITY" = "-" ]; then
    echo "ad-hoc signing cannot grant an App Group to a sandboxed extension" >&2
    echo "use an Apple Development or Developer ID identity" >&2
    exit 1
fi
if [ ! -f "$APP/Contents/Info.plist" ]; then
    echo "not an app bundle: $APP" >&2
    exit 1
fi

APP=$(CDPATH= cd -- "$APP" && pwd)

if [ -z "$TEAM_ID" ]; then
    CERT=$(security find-certificate -c "$IDENTITY" -p 2>/dev/null || true)
    if [ -n "$CERT" ]; then
        TEAM_ID=$(printf '%s' "$CERT" | openssl x509 -noout -subject 2>/dev/null \
            | sed -n 's/.*OU=\([A-Z0-9][A-Z0-9]*\).*/\1/p')
    fi
fi
if [ -z "$TEAM_ID" ]; then
    TEAM_ID=$(printf '%s\n' "$IDENTITY" | sed -n 's/.*(\([A-Z0-9][A-Z0-9]*\))[[:space:]]*$/\1/p')
fi
if [ -z "$TEAM_ID" ]; then
    echo "cannot determine the team identifier; pass --team-id" >&2
    exit 1
fi

GROUP_ID="${TEAM_ID}.ru.tinyops.turboist.desktop.share"
APPEX_BUNDLE_ID="ru.tinyops.turboist.desktop.share"
APPEX="$APP/Contents/PlugIns/TurboistShare.appex"
BUILD_DIR="$ROOT/../target/share"
WORK_DIR="$BUILD_DIR/work"
APPEX_SOURCE="$WORK_DIR/TurboistShare.appex"

VERSION=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' \
    "$APP/Contents/Info.plist" 2>/dev/null || echo "0.0.0")
BUILD=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' \
    "$APP/Contents/Info.plist" 2>/dev/null || echo "1")
MINIMUM=$(/usr/libexec/PlistBuddy -c 'Print :LSMinimumSystemVersion' \
    "$APP/Contents/Info.plist" 2>/dev/null || echo "11.0")

echo "app:       $APP"
echo "identity:  $IDENTITY"
echo "team:      $TEAM_ID"
echo "group:     $GROUP_ID"
echo "version:   $VERSION ($BUILD)"

rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR" "$APPEX_SOURCE/Contents/MacOS"
mkdir -p "$APP/Contents/PlugIns" "$APP/Contents/Resources"

sed \
    -e "s|@SHARE_BUNDLE_ID@|$APPEX_BUNDLE_ID|g" \
    -e "s|@SHARE_GROUP_ID@|$GROUP_ID|g" \
    -e "s|@SHARE_VERSION@|$VERSION|g" \
    -e "s|@SHARE_BUILD@|$BUILD|g" \
    "$ROOT/ShareExtension/Info.plist" > "$APPEX_SOURCE/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :LSMinimumSystemVersion $MINIMUM" \
    "$APPEX_SOURCE/Contents/Info.plist" >/dev/null 2>&1 || true
plutil -lint "$APPEX_SOURCE/Contents/Info.plist" >/dev/null

SDK=$(xcrun --sdk macosx --show-sdk-path)
swiftc \
    -target arm64-apple-macos11.0 \
    -sdk "$SDK" \
    -O \
    -application-extension \
    -parse-as-library \
    -module-name TurboistShare \
    -Xlinker -e -Xlinker _NSExtensionMain \
    -o "$APPEX_SOURCE/Contents/MacOS/TurboistShare" \
    "$ROOT/ShareHandoff/Sources/ShareHandoff.swift" \
    "$ROOT/ShareExtension/ShareViewController.swift"

sed -e "s|@SHARE_GROUP_ID@|$GROUP_ID|g" \
    "$ROOT/ShareExtension/ShareExtension.entitlements.in" > "$WORK_DIR/share.entitlements"
sed -e "s|@SHARE_GROUP_ID@|$GROUP_ID|g" \
    "$ROOT/Turboist.entitlements.in" > "$WORK_DIR/app.entitlements"

# Keep entitlements already present on the app, adding only the group.
if codesign -d --entitlements :- "$APP" > "$WORK_DIR/existing.plist" 2>/dev/null \
    && [ -s "$WORK_DIR/existing.plist" ]; then
    python3 - "$WORK_DIR/existing.plist" "$WORK_DIR/app.entitlements" <<'PY'
import plistlib
import sys

existing_path, extra_path = sys.argv[1], sys.argv[2]
try:
    with open(existing_path, "rb") as handle:
        existing = plistlib.load(handle)
except Exception:
    existing = {}
with open(extra_path, "rb") as handle:
    extra = plistlib.load(handle)
suffix = ".ru.tinyops.turboist.desktop.share"
groups = [
    group
    for group in existing.get("com.apple.security.application-groups", [])
    if not group.endswith(suffix)
]
for group in extra.get("com.apple.security.application-groups", []):
    if group not in groups:
        groups.append(group)
existing["com.apple.security.application-groups"] = groups
with open(extra_path, "wb") as handle:
    plistlib.dump(existing, handle)
PY
fi

if [ -n "$EXTENSION_PROFILE" ]; then
    cp "$EXTENSION_PROFILE" "$APPEX_SOURCE/Contents/embedded.provisionprofile"
fi
if [ -n "$APP_PROFILE" ]; then
    cp "$APP_PROFILE" "$APP/Contents/embedded.provisionprofile"
fi

SIGN_FLAGS=""
if [ "$RUNTIME" = 1 ]; then
    SIGN_FLAGS="--options runtime --timestamp"
fi
# Developer ID signatures are timestamped and use the hardened runtime.
case "$IDENTITY" in
    *"Developer ID Application"*)
        SIGN_FLAGS="--options runtime --timestamp"
        ;;
esac

codesign --force --sign "$IDENTITY" --entitlements "$WORK_DIR/share.entitlements" \
    $SIGN_FLAGS "$APPEX_SOURCE"
codesign --verify --strict --verbose=1 "$APPEX_SOURCE"

rm -rf "$APPEX"
cp -R "$APPEX_SOURCE" "$APPEX"

printf '%s\n' "$GROUP_ID" > "$APP/Contents/Resources/share-group.txt"

codesign --force --sign "$IDENTITY" --entitlements "$WORK_DIR/app.entitlements" \
    $SIGN_FLAGS "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
if [ -x "$LSREGISTER" ]; then
    "$LSREGISTER" -f "$APP" >/dev/null 2>&1 || true
fi
pluginkit -a "$APPEX" >/dev/null 2>&1 || true
if [ "$ENABLE" = 1 ]; then
    pluginkit -e use -i "$APPEX_BUNDLE_ID" >/dev/null 2>&1 || true
fi

echo "extension: $APPEX"
pluginkit -m -v -i "$APPEX_BUNDLE_ID" 2>/dev/null || true
echo "done"
