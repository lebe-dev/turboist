#!/usr/bin/env bash
# Check the inputs a desktop release needs before anything is built.
#
# A release is signed with Developer ID, carries a provisioning profile for the
# app and one for the Share extension, and is notarized. None of that may fall
# back to a local identity or an ad-hoc signature, so a missing input is an
# error, not a reason to sign with something else. The script names every
# missing value at once and exits nonzero, so a run stops in a second instead of
# after several minutes of building.
#
# Environment:
#   TURBOIST_DESKTOP_SIGN_IDENTITY      Developer ID Application identity (required)
#   TURBOIST_DESKTOP_TEAM_ID            Apple team id (optional; parsed from the identity)
#   TURBOIST_DESKTOP_APP_PROFILE        Developer ID profile for the app (required)
#   TURBOIST_DESKTOP_EXTENSION_PROFILE  Developer ID profile for the extension (required)
#   TURBOIST_DESKTOP_NOTARY_PROFILE     notarytool keychain profile
#   TURBOIST_DESKTOP_NOTARY_APPLE_ID    Apple ID instead of a keychain profile,
#   TURBOIST_DESKTOP_NOTARY_PASSWORD    with its app-specific password and the
#   TURBOIST_DESKTOP_NOTARY_TEAM_ID     team id of that Apple ID
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY       updater minisign key contents
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH  updater minisign key file, wins
#                                              over the contents
#   TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PASSWORD  key password, when it has one
#   TURBOIST_DESKTOP_BUILD_VERSION      version stamp instead of the root VERSION file
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../../.." && pwd)
VERSION="${TURBOIST_DESKTOP_BUILD_VERSION:-$(cat "$ROOT/VERSION")}"
IDENTITY="${TURBOIST_DESKTOP_SIGN_IDENTITY:-}"
TEAM_ID="${TURBOIST_DESKTOP_TEAM_ID:-}"
APP_PROFILE="${TURBOIST_DESKTOP_APP_PROFILE:-}"
EXTENSION_PROFILE="${TURBOIST_DESKTOP_EXTENSION_PROFILE:-}"
NOTARY_PROFILE="${TURBOIST_DESKTOP_NOTARY_PROFILE:-}"
NOTARY_APPLE_ID="${TURBOIST_DESKTOP_NOTARY_APPLE_ID:-}"
NOTARY_PASSWORD="${TURBOIST_DESKTOP_NOTARY_PASSWORD:-}"
NOTARY_TEAM_ID="${TURBOIST_DESKTOP_NOTARY_TEAM_ID:-}"
UPDATER_KEY="${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY:-}"
UPDATER_KEY_PATH="${TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH:-}"

PROBLEMS=""

problem() {
    PROBLEMS="${PROBLEMS}  $*
"
}

ok() { printf 'ok   %s\n' "$*"; }

fail() { echo "error: $*" >&2; exit 1; }

# The platform and the toolchain decide whether any of the inputs can be used at
# all, so they come first.
[ "$(uname -s)" = "Darwin" ] || fail "the desktop app is macOS only"
[ "$(uname -m)" = "arm64" ] || fail "the desktop app is arm64 only; this machine is $(uname -m)"
for tool in codesign security plutil ditto hdiutil shasum spctl; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is required for a release build"
done
xcrun --find notarytool >/dev/null 2>&1 || fail "notarytool was not found; install Xcode"
xcrun --find stapler >/dev/null 2>&1 || fail "stapler was not found; install Xcode"

# The version is the one input that is not a credential, and a wrong one makes
# the artifact name and the bundle version disagree.
if [ -z "$VERSION" ]; then
    problem "the version is empty: the root VERSION file is empty and TURBOIST_DESKTOP_BUILD_VERSION is not set"
elif ! printf '%s' "$VERSION" | grep -Eq '^[0-9]+(\.[0-9]+){1,2}$'; then
    problem "the version '$VERSION' is not dotted numeric; CFBundleShortVersionString must look like 1.20.0"
fi

IDENTITIES=$(security find-identity -v -p codesigning 2>/dev/null || true)
DEVELOPER_ID_IDENTITIES=$(printf '%s\n' "$IDENTITIES" \
    | sed -n 's/.*"\(Developer ID Application: [^"]*\)".*/\1/p')

if [ -z "$IDENTITY" ]; then
    problem "TURBOIST_DESKTOP_SIGN_IDENTITY is not set; a release is signed with a Developer ID Application identity"
elif ! printf '%s' "$IDENTITY" | grep -q '^Developer ID Application:'; then
    problem "TURBOIST_DESKTOP_SIGN_IDENTITY is '$IDENTITY'; a release requires a Developer ID Application identity, never Apple Development or ad-hoc"
elif ! printf '%s\n' "$IDENTITIES" | grep -qF "\"$IDENTITY\""; then
    problem "no code signing identity named '$IDENTITY' is installed in the keychain"
fi

if [ -n "$TEAM_ID" ] && ! printf '%s' "$TEAM_ID" | grep -Eq '^[A-Z0-9]{10}$'; then
    problem "TURBOIST_DESKTOP_TEAM_ID is '$TEAM_ID'; an Apple team id is 10 uppercase letters or digits"
fi

if [ -z "$APP_PROFILE" ]; then
    problem "TURBOIST_DESKTOP_APP_PROFILE is not set; Developer ID signing needs a provisioning profile for ru.tinyops.turboist.desktop"
elif [ ! -f "$APP_PROFILE" ] || [ ! -r "$APP_PROFILE" ] || [ ! -s "$APP_PROFILE" ]; then
    problem "TURBOIST_DESKTOP_APP_PROFILE is not a readable file: $APP_PROFILE"
fi

if [ -z "$EXTENSION_PROFILE" ]; then
    problem "TURBOIST_DESKTOP_EXTENSION_PROFILE is not set; Developer ID signing needs a provisioning profile for ru.tinyops.turboist.desktop.share"
elif [ ! -f "$EXTENSION_PROFILE" ] || [ ! -r "$EXTENSION_PROFILE" ] || [ ! -s "$EXTENSION_PROFILE" ]; then
    problem "TURBOIST_DESKTOP_EXTENSION_PROFILE is not a readable file: $EXTENSION_PROFILE"
fi

# Either the notary credential lives in a keychain profile, or all three parts of
# the Apple ID form are present. Half of the second form is a missing input.
if [ -n "$NOTARY_PROFILE" ]; then
    :
elif [ -n "$NOTARY_APPLE_ID" ] || [ -n "$NOTARY_PASSWORD" ] || [ -n "$NOTARY_TEAM_ID" ]; then
    [ -n "$NOTARY_APPLE_ID" ] || problem "TURBOIST_DESKTOP_NOTARY_APPLE_ID is not set"
    [ -n "$NOTARY_PASSWORD" ] || problem "TURBOIST_DESKTOP_NOTARY_PASSWORD is not set"
    [ -n "$NOTARY_TEAM_ID" ] || problem "TURBOIST_DESKTOP_NOTARY_TEAM_ID is not set"
    if [ -n "$NOTARY_TEAM_ID" ] && ! printf '%s' "$NOTARY_TEAM_ID" | grep -Eq '^[A-Z0-9]{10}$'; then
        problem "TURBOIST_DESKTOP_NOTARY_TEAM_ID is '$NOTARY_TEAM_ID'; an Apple team id is 10 uppercase letters or digits"
    fi
else
    problem "no notarization credential: set TURBOIST_DESKTOP_NOTARY_PROFILE, or TURBOIST_DESKTOP_NOTARY_APPLE_ID with TURBOIST_DESKTOP_NOTARY_PASSWORD and TURBOIST_DESKTOP_NOTARY_TEAM_ID"
fi

# The updater manifest is part of a release, so its signing key is a required
# input too.
if [ -n "$UPDATER_KEY_PATH" ]; then
    if [ ! -r "$UPDATER_KEY_PATH" ] || [ ! -s "$UPDATER_KEY_PATH" ]; then
        problem "TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH is not a readable key file: $UPDATER_KEY_PATH"
    fi
elif [ -z "$UPDATER_KEY" ]; then
    problem "no updater key: set TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH, or TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY"
fi

if [ -n "$PROBLEMS" ]; then
    echo "error: the desktop release is missing required inputs:" >&2
    printf '%s' "$PROBLEMS" >&2
    echo "" >&2
    if [ -z "$IDENTITY" ] || ! printf '%s' "$IDENTITY" | grep -q '^Developer ID Application:'; then
        echo "Developer ID Application identities installed on this machine:" >&2
        printf '%s\n' "${DEVELOPER_ID_IDENTITIES:-(none)}" | sed 's/^/  /' >&2
        echo "" >&2
    fi
    echo "A release never falls back to ad-hoc or Apple Development signing." >&2
    echo "Publishing, tagging and pushing are not part of this command." >&2
    exit 1
fi

ok "platform macOS arm64"
ok "version $VERSION"
ok "identity $IDENTITY"
if [ -n "$TEAM_ID" ]; then
    ok "team $TEAM_ID"
fi
ok "app profile $APP_PROFILE"
ok "extension profile $EXTENSION_PROFILE"
if [ -n "$NOTARY_PROFILE" ]; then
    ok "notarization with keychain profile $NOTARY_PROFILE"
else
    ok "notarization with Apple ID $NOTARY_APPLE_ID, team $NOTARY_TEAM_ID"
fi
if [ -n "$UPDATER_KEY_PATH" ]; then
    ok "updater key $UPDATER_KEY_PATH"
else
    ok "updater key from the environment"
fi
echo "release preflight passed"
