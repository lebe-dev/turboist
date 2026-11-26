# Share extension

The macOS Share extension for the Tauri shell. It has no network code and no
credentials: it writes one draft envelope to the App Group container and stops.
The shell claims the envelope on startup and whenever its main window is
focused.

## Build

```sh
# local arm64 app: Svelte bundle, extension embedded, signed and verified
just desktop-build

# checks
just desktop-lint
just desktop-test
```

`just desktop-build` stamps the root `VERSION` into the app for the duration of
the build, signs with the first local Apple Development identity (override with
`TURBOIST_DESKTOP_SIGN_IDENTITY`), and verifies the result with
`scripts/verify-app.sh`. It does not enable the extension in the Share menu; add
`--enable` to `build-share.sh` for a manual system Share check.

## Release

`just desktop-release` runs `desktop-lint` and `desktop-test`, then builds the
same bundle with a Developer ID Application identity, signs the extension and
the app with a provisioning profile each, verifies every signature, packages
`dist/desktop/Turboist-<version>-arm64.dmg`, submits it to `notarytool`, staples
the ticket and checks the result with Gatekeeper. A `.sha256` file is written
next to the image. The command never publishes, tags or pushes.

The release inputs are environment variables; `release-preflight.sh` checks all
of them before the build and refuses to fall back to Apple Development or ad-hoc
signing:

| Variable | Meaning |
|---|---|
| `TURBOIST_DESKTOP_SIGN_IDENTITY` | Developer ID Application identity |
| `TURBOIST_DESKTOP_TEAM_ID` | team id; parsed from the identity when unset |
| `TURBOIST_DESKTOP_APP_PROFILE` | provisioning profile for the app |
| `TURBOIST_DESKTOP_EXTENSION_PROFILE` | provisioning profile for the extension |
| `TURBOIST_DESKTOP_NOTARY_PROFILE` | notarytool keychain profile |
| `TURBOIST_DESKTOP_NOTARY_APPLE_ID` | Apple ID, with the next two values, instead of the profile |
| `TURBOIST_DESKTOP_NOTARY_PASSWORD` | app-specific password |
| `TURBOIST_DESKTOP_NOTARY_TEAM_ID` | team id of that Apple ID |

The pieces can still be run by hand:

```sh
# 1. package the shell
cd frontend
yarn tauri build --target aarch64-apple-darwin

# 2. compile, embed and sign the extension, then re-sign the app
frontend/src-tauri/macos/build-share.sh \
  --app frontend/src-tauri/target/aarch64-apple-darwin/release/bundle/macos/Turboist.app \
  --identity "Developer ID Application: ... (TEAMID)" \
  --enable
```

Swift sources are formatted with `swift-format` using `.swift-format` in this
directory; `just desktop-lint` runs it in strict mode.

For a local Apple Development identity the same command works without a
provisioning profile. App Groups on macOS require a team-prefixed group, so the
identifier is `<TEAM_ID>.ru.tinyops.turboist.desktop.share`; the suffix follows
the shell bundle identifier. Ad-hoc signing is not accepted: a sandboxed
extension needs a team identity to use the group container.

The script writes the group identifier into
`Contents/Resources/share-group.txt`, embeds `Contents/PlugIns/TurboistShare.appex`,
signs the extension with `ShareExtension/ShareExtension.entitlements.in`, and
re-signs the app with `Turboist.entitlements.in`. Both signatures must carry the
same group.

## Envelope

```json
{
  "schema": "turboist.share-draft",
  "schemaVersion": 1,
  "id": "123e4567-e89b-42d3-a456-426614174000",
  "capturedAt": "2026-11-26T13:00:00.000Z",
  "source": { "bundleIdentifier": "com.apple.Safari", "name": "Safari" },
  "draft": {
    "url": "https://example.com/article",
    "title": "Example article",
    "text": "Selected text"
  }
}
```

`draft` is the `QuickAddSource` shape accepted by the frontend. Empty fields are
omitted. The extension stores shared fields without link cleanup; the shell
passes `draft` to `normalizeQuickAddSource` so tracking parameters, titles and
descriptions follow the same rules as Quick Add. Limits: 256 KiB per envelope,
8 KiB URL, 8 KiB title, 64 KiB text.

## Container layout

```text
<group>/Share/
  inbox/<id>.json       complete envelope, atomically linked into place
  claims/<id>.<pid>     exclusive claim held by one consumer
  processing/<id>.json  claimed, not yet acknowledged
  delivered/<id>.json   acknowledged; the identifier is the dedup key
  rejected/<id>.<ts>.json  invalid envelope kept for diagnostics
```

The extension only writes to `inbox`. A shell claims by creating
`claims/<id>.<pid>` with `O_EXCL` and renaming the envelope to `processing`;
only one process can do that for an identifier. After the draft is durable in
the app, it moves the file to `delivered`. A crash leaves the claim and
`processing` file behind; a later consumer with a different live pid recovers
it. Delivery is therefore at least once with a stable identifier; the UI should
ignore an identifier it has already accepted.

## Shell API

Commands: `desktop_share_take_pending`, `desktop_share_acknowledge`,
`desktop_share_release`, `desktop_share_pending`. The startup/focus scan claims
envelopes, keeps them in the native inbox and emits `desktop-share`; the panel
window asks for everything it has not acknowledged yet, so a late listener does
not lose a capture. The native side does not create a task or touch an active
draft; the panel normalizes the `draft`, stores it durably, acknowledges it and
only then shows it, asking before it replaces a draft the user already typed.

## Probe

```sh
frontend/src-tauri/macos/probe-share.sh \
  --group "<team>.ru.tinyops.turboist.desktop.share" \
  --identity "Apple Development: ..."

TURBOIST_SHARE_GROUP_ID="<team>.ru.tinyops.turboist.desktop.share" \
  frontend/src-tauri/target/share/shareprobe activate url
```

`activate` invokes the registered extension through ShareKit. It does not
replace a manual share from Safari or another app.
