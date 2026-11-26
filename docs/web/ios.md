# iOS app

The iOS app is built with [Capacitor](https://capacitorjs.com/). The native Android client is described in [Android architecture](../architecture/android.md). The same SvelteKit bundle serves two targets:

- the **web** app (embedded in the Go binary),
- the **iOS** app (WebView shell + native bridge).

There is **one** build. The app resolves one of three platforms at runtime (`lib/native/platform.ts`): web, iOS (Capacitor) and desktop (Tauri). iOS is the only Capacitor target; `isCapacitorPlatform()` guards its native paths. Like the web app it reads through the REST API and stays fresh over SSE, and it shares the same **offline** read cache + write outbox - see [docs/architecture/offline.md](../architecture/offline.md).

The Capacitor project lives under `frontend/` (that is where `package.json` is): `frontend/capacitor.config.ts`, `frontend/ios/`. This document describes the iOS shell.

## How it talks to your server

Because the app is a bundled shell, it needs to know **which server** to talk to. On first launch it shows a **Connect** screen where you enter your Turboist server URL. It is validated against the public `GET /api/config` endpoint and persisted on device (`@capacitor/preferences`). All API paths are then resolved against that base URL.

Networking specifics:

- **REST** goes through `CapacitorHttp` (`window.fetch`/`XHR` are routed to the native HTTP stack), which **bypasses CORS**.
- **SSE** (`EventSource`, `/api/v1/events`) is *not* patched by CapacitorHttp, so it is a genuine cross-origin request from the WebView origin (`capacitor://localhost`). The backend allows that origin with a CORS middleware scoped to that one route (`internal/httpapi/handlers/events.go`).

> **Use HTTPS.** The server URL is entered at runtime, so transport rules cannot be domain-scoped at build time. A plain-HTTP server requires extra opt-in (`NSAppTransportSecurity`) - treat that as a separate task.

## Auth on native

- `clientKind` is `ios` (web is `web`; the native Android client sends `android`).
- The rotating **refresh token** is stored in the iOS Keychain (`@aparajita/capacitor-secure-storage`) and sent in the `POST /auth/refresh` **body** (the backend reads body-first). There is no HttpOnly cookie on native - the backend sets that only for `web`.
- Logout clears the stored refresh token; the server URL is kept (it is configuration, not a credential).

### Passkeys on native

The WebView cannot run a browser WebAuthn ceremony for your server: its origin is
`capacitor://localhost`, not your domain. So
`frontend/src/lib/webauthn/` routes native ceremonies through the platform passkey
APIs via `@capgo/capacitor-passkey`, while the web build keeps using
`navigator.credentials` (the plugin is imported lazily, so it never enters the web
bundle).

The setup below is summarised here for the native build; the full feature guide,
including the web side and a troubleshooting table, is
[passkey.md](../passkey.md).

Unlike everything else on native, this cannot be configured at runtime - iOS bakes
the associated-domains entitlement in at sign time. A native build therefore
targets one instance domain:

1. **Point the app at your domain.** In `frontend/capacitor.config.ts`, set
   `plugins.CapacitorPasskey.origin` (e.g. `https://todo.example.com`) and
   `domains` (`['todo.example.com']`), then run `just mobile`.
2. **Serve the association files** from that same domain - set `WELL_KNOWN_PATH`
   (see [configuration.md](../configuration.md); `docker-compose.yml` already mounts
   `deploy/well-known/` at `/app/well-known`) or let your reverse proxy answer:
   `/.well-known/apple-app-site-association` →
   `{"webcredentials":{"apps":["<TEAM_ID>.ru.tinyops.turboist"]}}`, served as
   JSON with no file extension. iOS 17.4+ reports the configured HTTPS origin,
   so `WEBAUTHN_ORIGINS` needs nothing extra.

The native Android client needs no build-time domain, but its instance must serve
`assetlinks.json` and allow its `android:apk-key-hash:` origin; see
[passkey.md](../passkey.md#native-app-setup-ios--android).

Skip all of this and the apps simply sign in with a password as before;
web passkeys are unaffected.

**Symptom → cause.** On the native Android client, the platform sheet opening and
then failing with *"RP ID not found"* means Credential Manager could not verify the
domain against the app: either the served `assetlinks.json` is missing/wrong (a SPA
install answers `200` with `index.html`, which looks fine to `curl -o /dev/null`  -
check the body), or the signing fingerprint in it is not the one that signed the
installed APK.

**`Cannot read properties of undefined (reading 'id')` on login** was this same
seam: `@capgo/capacitor-passkey` distinguishes an assertion from a registration
by whether the call carries a `mediation` key, and without it runs the create
path, which reads `publicKey.rp.id` - a field only registration options have.
`lib/webauthn/index.ts` therefore always passes `mediation` to `getCredential`
and never to `createCredential`; `native.test.ts` pins both directions.

**A passkey is per-device unless it syncs.** One created with Touch ID on a Mac
lives in iCloud Keychain and will not show up on a Pixel. On the phone either
sign in with the password once and add a passkey from Settings → Security, or use
the platform's cross-device (QR) flow from the desktop credential.

## Prerequisites

Common: **Node 22+**, **yarn 1**.

### iOS

- **Xcode 26+**. Capacitor 8 scaffolds iOS via **Swift Package Manager - CocoaPods is not required.**
  ```sh
  xcode-select --install        # if the command-line tools are missing
  sudo xcodebuild -license accept
  # open Xcode once so it installs an iOS platform + simulator runtime
  ```
- CocoaPods is only a fallback for the SPM plugin-exposure bug ([capacitor#8325](https://github.com/ionic-team/capacitor/issues/8325)); if you hit it, `brew install cocoapods` and `yarn cap add ios --packagemanager CocoaPods`.

## Build & run

All recipes rebuild the web bundle and sync it into the iOS project first.

```sh
just cap-sync        # yarn build + cap sync ios
just ios-run         # build, sync iOS, run on a simulator/device
just ios-build       # build, sync, open Xcode
just build-ipa       # build, sync, package an unsigned .ipa into dist/ (AltStore)
```

Re-run `just cap-sync` after **every** web change - the iOS project holds a *copy* of `frontend/build`.

### Deploy a signed Debug build to a physical iPhone

`just deploy-ios` rebuilds the web bundle, syncs it, code-signs a Debug build with your Apple Development team, then installs it on the connected device via `devicectl` (auto-detecting the first plugged-in iPhone; override with `IOS_DEVICE_ID=<udid>`).

The signing team is **not** committed into the Xcode project. It comes from `IOS_DEV_TEAM_ID`:

1. Find your team id - the `OU` field of the cert:
   ```sh
   security find-identity -v -p codesigning
   ```
2. Put it in `.env.dev` (`IOS_DEV_TEAM_ID=XXXXXXXXXX`).
3. `just init-dev` merges `.env.example` + `.env.dev` into `.env` (it refuses to overwrite an existing `.env` - edit that by hand, or delete and re-run). `set dotenv-load` then loads `IOS_DEV_TEAM_ID` for the recipe.
4. `just deploy-ios`.

**First launch on a personal (free) profile** is blocked by iOS until you trust the developer once: **Settings → General → VPN & Device Management → Developer App → Trust**. After that the app icon launches normally.

### Sideload an .ipa with AltStore (no cable, no Xcode)

`just build-ipa` produces `dist/Turboist-<VERSION>+<commit>.ipa`: it rebuilds the web bundle through `cap-sync-versioned`, builds the `App` scheme in **Release** for `generic/platform=iOS` with `CODE_SIGNING_ALLOWED=NO`, then wraps `App.app` (including the `TurboistWidget.appex` extension and the embedded `Capacitor`/`Cordova` frameworks) into the `Payload/` layout an `.ipa` expects.

The build is deliberately **unsigned**, so no `IOS_DEV_TEAM_ID` and no connected device are needed - AltStore re-signs the whole bundle with your own Apple ID at install time, and any signature baked in here would just be discarded.

1. `just build-ipa`
2. Get the file onto the phone - AirDrop, Files, iCloud Drive, whatever.
3. On the iPhone: **AltStore → My Apps → “+” → pick the .ipa**, and enter your Apple ID when asked.
4. Trust the developer once: **Settings → General → VPN & Device Management → Developer App → Trust**.

Full walkthrough - AltServer setup, refresh/expiry, free-account quotas, troubleshooting: [docs/web/deploy-ios.md](deploy-ios.md).

Notes for a **free** Apple ID: the app expires after **7 days** - keep AltServer running on this Mac (and the phone on the same network) so AltStore can refresh it in the background; you get at most 3 sideloaded apps, and the widget extension consumes a second App ID out of the 10-per-7-days quota. A paid developer account raises the expiry to a year.

`deploy-ios` remains the faster loop when the phone is plugged in - it installs a signed Debug build directly, skipping the packaging and the AltStore round-trip.

### Local build version stamp

`just deploy-ios` and `just build-ipa` use `cap-sync-versioned` to stamp the web bundle with the root `VERSION` and short commit hash. The recipe restores `frontend/package.json` after the build. `just ios-run` and `just ios-build` use the version already in that file.

### App icon

The icon is the same mark on every platform: a white lightning bolt cut by two speed slits on the primary colour (`#ee343b`, the light theme's `--primary`), and nothing else - no gradient, no third colour. The source is `frontend/static/icons/icon.svg`. The bolt is 60% of the tile's height everywhere except the favicon (`frontend/src/lib/assets/favicon.svg`), where it is 84% because a smaller one turns into a blob at 16 px. The iOS splash screen in the asset catalog is the same two colours.

- **iOS**: a single 1024×1024 `AppIcon-512@2x.png` in the Xcode asset catalog (`frontend/ios/App/App/Assets.xcassets/AppIcon.appiconset/`). It is a **full-bleed square** - no rounded corners and **no alpha channel** (iOS rejects transparency in app icons and masks the corners itself), so it drops the `rx=96` rounding the web SVG uses.
- Regenerate it from `frontend/static/icons/icon-maskable.svg`, which is the same tile without the corner radius (needs `rsvg-convert`, from `librsvg`; flatten the alpha channel afterwards if the tool keeps one):
  ```sh
  rsvg-convert -w 1024 -h 1024 frontend/static/icons/icon-maskable.svg \
    -o frontend/ios/App/App/Assets.xcassets/AppIcon.appiconset/AppIcon-512@2x.png
  ```
  Xcode derives every smaller size at build time; rebuild (`just deploy-ios`) to apply.

## Lock-screen widget (iOS)

iOS ships a **lock-screen widget** - a round `+` accessory button. Tapping it opens
the app and pops the **QuickAdd** (new task) dialog straight away. It carries no
live data: it is a pure launcher, so the widget extension makes no API calls and
needs no auth or App Group.

How it is wired:

- **Widget extension** - `frontend/ios/App/TurboistWidget/` (`TurboistWidget.swift`
  + `Info.plist`). A WidgetKit `StaticConfiguration` limited to the
  `.accessoryCircular` family (lock screen). Its view's `widgetURL` is
  `turboist://quick-add`. Minimum iOS 16 (accessory widgets); the required
  `containerBackground` is applied only on iOS 17+ via an availability guard.
- **URL scheme** - `turboist` is registered in the App target's `Info.plist`
  (`CFBundleURLTypes`). Capacitor's `AppDelegate` already forwards `open url:` to
  the bridge, so `@capacitor/app` emits `appUrlOpen`.
- **SPA glue** - `frontend/src/lib/native/deepLink.ts` (`initDeepLinks()`, called
  once from the root `+layout.svelte`) turns a `turboist://quick-add` open into the
  same `turboist:quick-add` window event the top-bar `+` dispatches. It covers both
  a **warm** open (app running → dispatch immediately) and a **cold** launch (app
  started by the widget → a pending flag that `(app)/+layout.svelte` drains once it
  mounts, surviving the login → today redirect on a fresh launch).

To add the widget on the phone: long-press the lock screen → **Customize** → the
widgets row below the clock → add **Turboist**.

### If you regenerate the iOS project

The widget **target** lives in the committed `App.xcodeproj`; `cap sync` does not
touch it. Only a full `yarn cap add ios` (scaffolding from scratch) drops it - then
re-run `just ios-widget` (needs the `xcodeproj` gem: `gem install xcodeproj`) to
re-add the target, embed phase, and build settings. The Swift sources are already
on disk under `App/TurboistWidget/`.

Signing is automatic: `just deploy-ios` passes `DEVELOPMENT_TEAM` to `xcodebuild`
(applied to every target) with `-allowProvisioningUpdates`, so Xcode provisions the
widget's `ru.tinyops.turboist.TurboistWidget` bundle id alongside the app.

## First launch flow

1. **Connect** screen → enter the server URL (`https://…`). Validated against `GET /api/config`.
2. First-ever server → setup (create the single user). Otherwise → login (+ TOTP if enabled).
3. The app loads tasks/projects over REST and subscribes to SSE for live updates.

## Pull-to-refresh

Native-only: on the current screen, pulling down from the top of the scroll area with an elastic drag re-fetches shell data (contexts/labels/projects/inbox/plan/pinned tasks) and re-broadcasts the same `turboist:invalidate` scopes the SSE reconnect sweep uses, so every open page's `useInvalidation` listener revalidates. Implemented in `frontend/src/lib/components/app/PullToRefresh.svelte`, wired around `<main>` in `routes/(app)/+layout.svelte` and gated by `isNativePlatform()` - the web app has no equivalent gesture and stays fresh via SSE alone.

## Known native gaps (deferred)

- **Google Calendar OAuth** - the OAuth redirect is a full-page navigation and does not round-trip inside the WebView. Configure Google Calendar from the **web** UI for now.
- **Backup download** - the anchor-based file download is a no-op in a WebView. Restore (file picker) works; export from the web UI.
- The "new version available" toast and stale-chunk reload are **web-only** (native assets are bundled, never stale).

## Offline on native

Native shares the web offline layer (read cache + write outbox), with a few native-only
notes - see [docs/architecture/offline.md](../architecture/offline.md) for the full model:

- **`CapacitorHttp` bypasses the service worker.** `fetch`/XHR go through the native HTTP
  stack, so `/api/*` requests never hit the SW. That is fine - the offline cache and outbox
  live in the JS layer (`frontend/src/lib/offline/`), not the SW, so they work on native
  without any service worker. The SW only delivers the web shell.
- **The app shell is always local.** `webDir: 'build'` is bundled into the app, so only
  *data* can ever be missing offline, never the app itself. There is no PWA install step.
- **Secure token survives logout of the offline data.** The refresh token is stored in the
  device secure storage (`frontend/src/lib/native/secureToken.ts`), separate from the
  IndexedDB cache/outbox. Clearing offline data does not by itself drop the session, and an
  expired refresh routes to login without wiping the queued outbox.
- **No Background Sync.** Replay runs only while the app is open/foregrounded (kicks on app
  start, network recovery, and foreground), never in the background.

## Troubleshooting

- **Blank screen / API calls fail** - check the entered server URL; ensure HTTPS (or add the cleartext opt-in for HTTP).
- **Live updates don't arrive** - SSE CORS: confirm the server is on this build (the `/api/v1/events` CORS allow-list) and that the URL is reachable.
- **Android build can't find the SDK** - `ANDROID_HOME`/`ANDROID_SDK_ROOT` is unset; see Prerequisites.
- **`adb devices` is empty** - USB debugging is off or unauthorized: enable it, set the USB mode to *File transfer* (not charge-only), and accept the on-device "Allow USB debugging?" prompt. A charge-only cable also shows nothing - try another cable/port.
- **iOS plugin not found after adding one** - re-run `yarn cap sync`; if it persists, use the CocoaPods fallback (`#8325`).
- **iOS signing fails with "requires a development team"** - `IOS_DEV_TEAM_ID` is not in `.env`; set it in `.env.dev` and run `just init-dev` (see *Deploy a signed Debug build*).
- **Old app icon still shows after redeploy** - SpringBoard caches icons; delete the app and reinstall, or reboot the device.
