# Android architecture

The native Android app is a separate Kotlin and Compose application in `android-native/`. It connects to the same backend as the web client and stores a local workspace replica. Screens read the local database; synchronization exchanges changes with the server.

## Modules

- `app`: Compose screens, navigation, session handling and dependency wiring.
- `core/model`: domain types and shared contracts.
- `core/database`: Room database, queries and local indexes.
- `core/network`: HTTP API and wire types.
- `core/sync`: pull, write queue, drain and synchronization triggers.
- `baselineprofile`: startup profiles and benchmarks.

The app depends on the core modules. Sync coordinates the database and network; both use the model module. `settings.gradle.kts` declares the modules.

## Data and synchronization

Replicated entities use local IDs and, once known, server IDs. Changes made on the device are written to the replica and queued for delivery. Sync pulls server changes and drains queued writes; the UI observes the replica throughout. The queue and sync state are stored on the device. The backend change log and sync contract are described in [backend.md](backend.md#change-log).

The Android replica is separate from the web client's [offline cache](offline.md). Android can work on the local workspace offline; operations that need the server remain unavailable until connectivity returns.

## Authentication and diagnostics

The user supplies a server URL and signs in to that instance. The refresh token is stored using Android's secure storage. Native passkeys require server association and origin configuration; see [Passkeys](../passkey.md).

Sentry reporting is optional and disabled until the user enables it on the device. `SENTRY_ANDROID_DSN` is supplied at build time. See [configuration](../configuration.md) for the available settings.

## Development

Build, run, check, and release commands are in the [Android guide](../android/README.md). Versions come from the root `VERSION` file; the application ID is `ru.tinyops.android.turboist`.
