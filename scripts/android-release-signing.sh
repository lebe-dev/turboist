#!/usr/bin/env bash
# Loads the Android release signing credentials from the macOS Keychain.
#
# Sourced by the release recipes: it exports the four variables Gradle reads and
# clears the two passwords when the recipe's shell exits. Kept in one file so
# every recipe that signs reads the same Keychain items and fails the same way.
#
# Arguments: <keystore path> <key alias> <keychain service name>

keystore="$1"
alias="$2"
service="$3"

if [[ ! -f "$keystore" ]]; then
    echo "error: keystore not found: $keystore" >&2
    exit 1
fi

if ! security find-generic-password -a "${USER}-store" -s "$service" >/dev/null 2>&1 \
    || ! security find-generic-password -a "${USER}-key" -s "$service" >/dev/null 2>&1; then
    echo "error: the Android signing passwords are not in the macOS Keychain." >&2
    echo "  Run once: just android-native-signing-store" >&2
    exit 1
fi

export TURBOIST_ANDROID_KEYSTORE="$keystore"
export TURBOIST_ANDROID_KEY_ALIAS="$alias"
TURBOIST_ANDROID_KEYSTORE_PASSWORD="$(security find-generic-password -a "${USER}-store" -s "$service" -w)"
TURBOIST_ANDROID_KEY_PASSWORD="$(security find-generic-password -a "${USER}-key" -s "$service" -w)"
export TURBOIST_ANDROID_KEYSTORE_PASSWORD TURBOIST_ANDROID_KEY_PASSWORD

unset keystore alias service

# The passwords exist only in this shell's environment; do not leave them there.
trap 'unset TURBOIST_ANDROID_KEYSTORE_PASSWORD TURBOIST_ANDROID_KEY_PASSWORD' EXIT
