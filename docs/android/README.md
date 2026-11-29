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

Set `TURBOIST_ANDROID_KEYSTORE`, `TURBOIST_ANDROID_KEYSTORE_PASSWORD`, `TURBOIST_ANDROID_KEY_ALIAS` and `TURBOIST_ANDROID_KEY_PASSWORD` in the environment or `.env`. Then run:

```sh
just android-native-release
```

The command builds a signed release bundle and writes the `.aab` and its matching deobfuscation map to `android-native/build/release/`. Keep the map with its bundle. Upload the bundle and map through Play Console.

The release is minified. `SENTRY_AUTH_TOKEN`, `SENTRY_ORG` and `SENTRY_PROJECT` enable mapping upload to Sentry; `SENTRY_URL` selects a self-hosted instance.
