#!/usr/bin/env bash
# Build a local arm64 Turboist.app with the Share extension embedded and signed,
# then verify the result. Nothing is published and no release credential is
# used: the signature is a local Apple Development (or Developer ID) identity.
#
# With --release the script builds the distribution variant instead: the app and
# the extension are signed with Developer ID and the two provisioning profiles,
# verified, packaged into a disk image, notarized, stapled and checked with
# Gatekeeper. That variant needs the release inputs described in
# release-preflight.sh and always runs the preflight first.
#
# Environment:
#   TURBOIST_DESKTOP_SIGN_IDENTITY  codesign identity; auto-detected for a local
#                                   build, required for --release
#   TURBOIST_DESKTOP_BUILD_VERSION  stamp instead of the root VERSION file
#   TURBOIST_DESKTOP_APP_PROFILE         release: profile for the app
#   TURBOIST_DESKTOP_EXTENSION_PROFILE   release: profile for the extension
#   TURBOIST_DESKTOP_TEAM_ID             release: optional team id
#   TURBOIST_DESKTOP_NOTARY_*            release: notarization credential
#
# The app is written to frontend/src-tauri/target/aarch64-apple-darwin/release/
# bundle/macos/Turboist.app. Installing it for a manual Share check is a separate
# step, and the recipe never enables the extension in the Share menu.
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../../.." && pwd)
APP="$ROOT/frontend/src-tauri/target/aarch64-apple-darwin/release/bundle/macos/Turboist.app"

RELEASE=0
while [ $# -gt 0 ]; do
    case "$1" in
        --release) RELEASE=1; shift ;;
        -h|--help)
            echo "Usage: desktop-build.sh [--release]"
            exit 0
            ;;
        *) echo "unknown argument: $1" >&2; exit 2 ;;
    esac
done

fail() { echo "error: $*" >&2; exit 1; }
ok() { printf 'ok   %s\n' "$*"; }

# The release inputs are checked before the build starts; a missing identity or
# credential must not surface after several minutes of compiling.
if [ "$RELEASE" = 1 ]; then
    "$ROOT/frontend/src-tauri/scripts/release-preflight.sh"
fi

# Fail on the platform and the toolchain first: both are known before the build
# and a late failure would waste several minutes.
[ "$(uname -s)" = "Darwin" ] || fail "the desktop app is macOS only"
[ "$(uname -m)" = "arm64" ] || fail "the desktop app is arm64 only; this machine is $(uname -m)"
command -v xcrun >/dev/null 2>&1 || fail "Xcode is required for the Share extension; install it from the App Store"
xcrun --find swiftc >/dev/null 2>&1 || fail "swiftc was not found in the Xcode toolchain"
xcrun --sdk macosx --show-sdk-path >/dev/null 2>&1 || fail "the macOS SDK is missing; install the Xcode command line tools"
command -v cargo >/dev/null 2>&1 || fail "cargo is required for the Tauri shell; install Rust (rustup)"
command -v yarn >/dev/null 2>&1 || fail "yarn is required for the Svelte bundle"
command -v security >/dev/null 2>&1 || fail "security is required to inspect the signing identity"

VERSION="${TURBOIST_DESKTOP_BUILD_VERSION:-$(cat "$ROOT/VERSION")}"
[ -n "$VERSION" ] || fail "the version is empty"

IDENTITY="${TURBOIST_DESKTOP_SIGN_IDENTITY:-}"
IDENTITIES=$(security find-identity -v -p codesigning 2>/dev/null || true)
identities_of() {
    printf '%s\n' "$IDENTITIES" | sed -n "s/.*\"\\($1: [^\"]*\\)\"/\\1/p"
}

if [ "$RELEASE" = 1 ]; then
    [ -n "$IDENTITY" ] || fail "a release needs TURBOIST_DESKTOP_SIGN_IDENTITY"
    case "$IDENTITY" in
        "Developer ID Application: "*) ;;
        *) fail "a release must be signed with a Developer ID Application identity, not '$IDENTITY'" ;;
    esac
else
    if [ -z "$IDENTITY" ]; then
        IDENTITY=$(identities_of "Apple Development" | head -1)
    fi
    if [ -z "$IDENTITY" ]; then
        IDENTITY=$(identities_of "Developer ID Application" | head -1)
    fi
fi

if [ -z "$IDENTITY" ]; then
    {
        echo "error: no local code signing identity was found."
        echo ""
        echo "The Share extension needs a team identity: a sandboxed App Group"
        echo "cannot be signed ad-hoc. Add an Apple Development certificate in"
        echo "Xcode > Settings > Accounts > Manage Certificates, or set"
        echo "TURBOIST_DESKTOP_SIGN_IDENTITY to an identity listed below."
        echo ""
        echo "Code signing identities on this machine:"
        printf '%s\n' "${IDENTITIES:-  (none)}"
    } >&2
    exit 1
fi
printf '%s\n' "$IDENTITIES" | grep -qF "\"$IDENTITY\"" \
    || fail "no code signing identity named '$IDENTITY' was found; run 'security find-identity -v -p codesigning'"
ok "identity $IDENTITY"

echo "==> installing frontend dependencies"
cd "$ROOT/frontend"
yarn

# The app version comes from package.json, so the root VERSION is stamped there
# for the duration of the build and restored afterwards. The stamp is restored
# from a copy, not with git checkout, so uncommitted edits are never discarded.
STAMP_BACKUP="package.json.stamp-backup"
cp package.json "$STAMP_BACKUP"
trap 'mv -f "$STAMP_BACKUP" package.json' EXIT
perl -pi -e 's/"version": "[^"]*"/"version": "'"$VERSION"'"/' package.json

echo "==> building the Svelte bundle and the arm64 app (version $VERSION)"
export TURBOIST_DESKTOP_APP_VERSION="$VERSION"
yarn tauri build --target aarch64-apple-darwin --bundles app

[ -d "$APP" ] || fail "the build produced no app at $APP"

echo "==> embedding and signing the Share extension"
BUILD_SHARE_ARGS=(--app "$APP" --identity "$IDENTITY")
if [ "$RELEASE" = 1 ]; then
    BUILD_SHARE_ARGS+=(
        --runtime
        --app-profile "${TURBOIST_DESKTOP_APP_PROFILE:?}"
        --extension-profile "${TURBOIST_DESKTOP_EXTENSION_PROFILE:?}"
    )
    if [ -n "${TURBOIST_DESKTOP_TEAM_ID:-}" ]; then
        BUILD_SHARE_ARGS+=(--team-id "$TURBOIST_DESKTOP_TEAM_ID")
    fi
fi
"$ROOT/frontend/src-tauri/macos/build-share.sh" "${BUILD_SHARE_ARGS[@]}"

echo "==> verifying the bundle"
VERIFY_ARGS=(--app "$APP" --identity "$IDENTITY" --version "$VERSION")
if [ "$RELEASE" = 1 ]; then
    VERIFY_ARGS+=(--release)
    if [ -n "${TURBOIST_DESKTOP_TEAM_ID:-}" ]; then
        VERIFY_ARGS+=(--team-id "$TURBOIST_DESKTOP_TEAM_ID")
    fi
fi
"$ROOT/frontend/src-tauri/scripts/verify-app.sh" "${VERIFY_ARGS[@]}"

# build-share.sh registers the built appex with PlugInKit so LaunchServices can
# see it. A build must not change the user's Share menu, so drop that
# registration again; enabling the extension stays an explicit manual step.
pluginkit -r "$APP/Contents/PlugIns/TurboistShare.appex" >/dev/null 2>&1 || true

if [ "$RELEASE" = 1 ]; then
    echo "==> packaging and notarizing the release"
    PACKAGE_ARGS=(--app "$APP" --version "$VERSION" --identity "$IDENTITY")
    if [ -n "${TURBOIST_DESKTOP_TEAM_ID:-}" ]; then
        PACKAGE_ARGS+=(--team-id "$TURBOIST_DESKTOP_TEAM_ID")
    fi
    "$ROOT/frontend/src-tauri/scripts/package-release.sh" "${PACKAGE_ARGS[@]}"
else
    echo ""
    echo "==> local build ready (not published): $APP"
    echo "    to check the system Share menu by hand, copy it to ~/Applications and run:"
    echo "    $ROOT/frontend/src-tauri/macos/build-share.sh --app \"$APP\" --identity \"$IDENTITY\" --enable"
fi
