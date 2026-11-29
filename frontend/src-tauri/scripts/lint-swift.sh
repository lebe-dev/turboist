#!/bin/sh
# Lint the Swift sources of the Share extension and its shared handoff library.
#
# SwiftLint is not configured for this project, so the check runs swift-format,
# which ships with Xcode, in strict mode with the committed configuration in
# macos/.swift-format. Adding macos/.swiftlint.yml switches the check to SwiftLint
# instead. It reports findings and changes nothing.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
MACOS="$ROOT/macos"

if [ -f "$MACOS/.swiftlint.yml" ] && command -v swiftlint >/dev/null 2>&1; then
    echo "==> swiftlint"
    exec swiftlint lint --strict --quiet "$MACOS"
fi

if ! command -v xcrun >/dev/null 2>&1; then
    echo "error: neither a SwiftLint setup nor xcrun is available; install Xcode to lint the Swift sources." >&2
    exit 1
fi
if ! FORMAT=$(xcrun --find swift-format 2>/dev/null); then
    echo "error: swift-format was not found in the Xcode toolchain." >&2
    echo "  Update Xcode, or add macos/.swiftlint.yml and install SwiftLint." >&2
    exit 1
fi

echo "==> swift-format lint (strict)"
exec "$FORMAT" lint --strict --configuration "$MACOS/.swift-format" \
    "$MACOS/Package.swift" \
    --recursive "$MACOS/ShareHandoff" "$MACOS/ShareExtension" "$MACOS/probe"
