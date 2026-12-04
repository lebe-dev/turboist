# Android

The Android client is a native application in `android-native/`. It connects to a Turboist server and maintains an on-device replica. See [Android architecture](../architecture/android.md) and [passkey setup](../passkey.md).

## Development

Install the Android SDK and a JDK, then run these commands from the repository root:

| Command | Purpose |
|---|---|
| `just android-native-build` | Build a debug APK |
| `just android-native-run` | Build, install and launch on a device or emulator |
| `just android-native-deploy` | Install on a connected device |
| `just test-android` | Run JVM unit tests |
| `just android-lint` | Run Kotlin and Android checks |
| `just android-native-e2e` | Run the on-device suite |
| `just android-native-baseline-profile` | Generate profiles |
| `just android-native-benchmark` | Run benchmarks |

## Release

Signing credentials live in the macOS Keychain, not in the repository. Store them once:

```sh
just android-native-signing-store
```

The recipe asks for the keystore and key passwords, checks that the keystore password opens `~/.android-signing/turboist-release.jks`, and saves both items under the `ru.tinyops.android.turboist.signing` service. Override the keystore path or alias with `TURBOIST_ANDROID_KEYSTORE` and `TURBOIST_ANDROID_KEY_ALIAS` if the upload key lives elsewhere.

Then build the artifacts:

```sh
just android-native-release      # Play bundle
just android-native-release-apk  # signed APK for GitHub Releases
```

Both recipes read the passwords from the Keychain, show a confirmation dialog, and export the credentials only for the Gradle process. `android-native-release` writes the `.aab` and its matching deobfuscation map to `android-native/build/release/`; keep the map with its bundle and upload both through Play Console. `android-native-release-apk` writes the APK, its `.sha256` and the map to `dist/android/`.

Play builds are re-signed by Google with the app signing key, while the direct APK keeps the upload key. An install from one channel cannot be updated by the other.

The release is minified. `SENTRY_AUTH_TOKEN`, `SENTRY_ORG` and `SENTRY_PROJECT` enable mapping upload to Sentry; `SENTRY_URL` selects a self-hosted instance.
