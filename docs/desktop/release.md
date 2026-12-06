# Desktop release

The release command builds, signs, notarizes, staples and verifies an arm64 disk
image for distribution outside the App Store. It also packages the updater
archive and `latest.json` that the in-app updater reads. It publishes nothing:
uploading the files is a separate, deliberate step.

## Owner-only steps

Two parts of the release are reserved for the repository owner:

- **T03:** confirm the Developer ID signed Share extension on real hardware - registration, System Settings, Safari and a second app, including when Turboist is fully quit.
- **T14:** accept the signed release candidate - checksum, clean install, Gatekeeper, upgrade, hotkeys, Share, offline replay and a Go-served browser smoke test.

`just desktop-release` prepares the candidate; it does not replace those checks.
Everything else on this page can run on a trusted macOS arm64 machine.

## Inputs

All values are environment variables, read from the shell, CI or the gitignored
`.env`. None is stored in the repository.

| Variable | Required | Used as |
|---|---|---|
| `TURBOIST_DESKTOP_SIGN_IDENTITY` | yes | Developer ID Application identity for the extension and the app |
| `TURBOIST_DESKTOP_TEAM_ID` | no | team id for signing; parsed from the identity when unset |
| `TURBOIST_DESKTOP_APP_PROFILE` | yes | Developer ID provisioning profile for `ru.tinyops.turboist.desktop` |
| `TURBOIST_DESKTOP_EXTENSION_PROFILE` | yes | Developer ID provisioning profile for `ru.tinyops.turboist.desktop.share` |
| `TURBOIST_DESKTOP_NOTARY_PROFILE` | one form | `notarytool` keychain profile |
| `TURBOIST_DESKTOP_NOTARY_APPLE_ID` | one form | Apple ID instead of the keychain profile |
| `TURBOIST_DESKTOP_NOTARY_PASSWORD` | one form | app-specific password for that Apple ID |
| `TURBOIST_DESKTOP_NOTARY_TEAM_ID` | one form | team id of that Apple ID |
| `TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PATH` | one form | updater minisign key file; wins over the key contents |
| `TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY` | one form | updater minisign key contents instead of a file |
| `TURBOIST_DESKTOP_UPDATER_PRIVATE_KEY_PASSWORD` | no | password of the updater key, when it has one |
| `TURBOIST_DESKTOP_BUILD_VERSION` | no | version override; defaults to the root `VERSION` |

The notarization credential is either the keychain profile or all three Apple ID
values. The preflight lists every missing input at once and stops before
anything is compiled. A release never falls back to Apple Development or ad-hoc
signing.

The updater key is required: every release ships `latest.json`, and without the
key the update cannot be signed. The public half must match
`plugins.updater.pubkey` in `frontend/src-tauri/tauri.conf.json`, otherwise
installed apps reject the download.

Both profiles must authorize the App Group
`<TEAM_ID>.ru.tinyops.turboist.desktop.share`.

## Version

The root `VERSION` file is the single source. It is stamped into
`frontend/package.json` for the build, which is where Tauri reads the app
version, and the extension copies the app's `CFBundleShortVersionString` and
`CFBundleVersion`. The version must be dotted numeric, for example `1.20.0`. The
app and the extension must report the same version and build, and the app must
match the version passed to the build.

The release scripts also pass the same value to the shell as
`TURBOIST_DESKTOP_APP_VERSION`, which `build.rs` turns into
`TURBOIST_APP_VERSION`. That is the version the updater compares against, so a
beta build reports the beta tag rather than the stable `VERSION` file it was
built from. Without it a `1.23.0-beta.1` build would call itself `1.23.0` and
never see either the beta or the final release.

## Run the release

```sh
just desktop-release
# alias: just release-desktop
```

The command runs, in order:

1. `release-preflight.sh`, which checks the platform, tools, version, identity, both profiles, the notarization credential and the updater key.
2. `just desktop-lint`.
3. `just desktop-test`.
4. `desktop-build.sh --release`, which repeats the preflight, stamps the version, builds the SPA and the arm64 `.app`, embeds and signs the extension and the app with the Developer ID identity, the two profiles and the hardened runtime.
5. `verify-app.sh --release`, which checks identifiers, architectures, signatures, entitlements, the App Group, the hardened runtime, secure timestamps, the embedded profiles and the shared version.
6. `package-release.sh`, which builds the disk image, submits it to `notarytool --wait`, staples the ticket and checks the image with Gatekeeper.
7. `package-updater.sh`, which compresses the signed app into the updater archive, signs it with the updater key and writes `latest.json`.

The image is built and notarized under a hidden partial name and renamed only
after the ticket is stapled and verified. A failed run leaves no partial image
in `dist/desktop/` and does not replace a previous good artifact. The updater
files are staged in a hidden directory and moved into place only after the
archive, its signature and the manifest are complete.

## Artifacts

| Item | Value |
|---|---|
| Image | `dist/desktop/Turboist-<version>-arm64.dmg` |
| Checksum | `dist/desktop/Turboist-<version>-arm64.dmg.sha256` |
| Update archive | `dist/desktop/Turboist-<version>-arm64.app.tar.gz` with `Turboist.app` at its root |
| Archive signature | `dist/desktop/Turboist-<version>-arm64.app.tar.gz.sig`, minisign by the updater key |
| Update manifest | `dist/desktop/latest.json`, `darwin-aarch64` entry pointing at the archive in the GitHub release |
| Layout | `Turboist.app` and an `Applications` link |
| Signature | Developer ID Application on the app and the embedded `.appex`, hardened runtime, secure timestamp, one profile each |
| Notarization | ticket stapled to the image, `stapler validate` and Gatekeeper checked by the build |

Verify the downloaded image from `dist/desktop/`:

```sh
shasum -a 256 -c Turboist-<version>-arm64.dmg.sha256
xcrun stapler validate Turboist-<version>-arm64.dmg
spctl -a -t open --context context:primary-signature -vv Turboist-<version>-arm64.dmg
```

`spctl` must report `accepted` with `source=Notarized Developer ID`. Mount the
image and confirm it holds `Turboist.app` and the `Applications` link.

## Publication

The updater only offers a release whose GitHub release carries `latest.json`
next to the archive it names. A release published without it looks up to date to
every installed app, because the client skips releases that have no manifest.

Upload all five files to the release tagged with the same version, using the
DMG for a first install and the updater files for updates:

```sh
gh release upload <version> \
    dist/desktop/Turboist-<version>-arm64.dmg \
    dist/desktop/Turboist-<version>-arm64.dmg.sha256 \
    dist/desktop/Turboist-<version>-arm64.app.tar.gz \
    dist/desktop/Turboist-<version>-arm64.app.tar.gz.sig \
    dist/desktop/latest.json
```

The `url` inside `latest.json` points at
`https://github.com/lebe-dev/turboist/releases/download/<version>/Turboist-<version>-arm64.app.tar.gz`,
so the tag must match the version exactly. Beta releases need the beta channel
enabled in the app before an installed app will offer them.

## CI

`.gitlab-ci.yml` has a `desktop_release` job:

| Property | Value |
|---|---|
| Stage | build |
| Rule | `$CI_COMMIT_REF_PROTECTED == "true"`, manual, allowed to fail |
| Needs | `desktop_lints` and `desktop_tests` |
| Script | `just desktop-release` |
| Artifacts | `dist/desktop/`, kept for one month |
| Publication | none - no tag, push, upload or release |

The job maps protected CI variables to the environment names above
(`DESKTOP_SIGN_IDENTITY`, `DESKTOP_TEAM_ID`, the two profile file variables, the
notarization values and the updater key as `DESKTOP_UPDATER_PRIVATE_KEY_PATH` or
`DESKTOP_UPDATER_PRIVATE_KEY` with `DESKTOP_UPDATER_PRIVATE_KEY_PASSWORD`). The
runner needs the `macos-arm64` tag, Xcode with `notarytool` and `stapler`, a Rust
toolchain, Node with yarn, `just`, the Developer ID identity in its login
keychain, both profiles installed and outbound access to Apple for signing
timestamps and notarization.

## Acceptance checklist

Run this on a clean arm64 Mac with a network connection, using synthetic pages
and text only. Record the macOS version and build, hardware, `codesign`
authorities and team, entitlements, `pluginkit` output and the System Settings
state.

1. Check the checksum, image structure, stapled ticket and Gatekeeper source as above.
2. Install the image on a Mac that never had Turboist: drag the app to Applications and launch it once. Gatekeeper must allow the first launch without an "unidentified developer" dialog, and the app version must match `VERSION`.
3. Inspect `codesign -dvvv` on the app and on `Contents/PlugIns/TurboistShare.appex`: one Developer ID Application authority, the same team, hardened runtime and a timestamp. `codesign --verify --deep --strict` must pass, and both bundles must carry the same App Group, with the extension sandboxed.
4. With Turboist fully quit, share a synthetic page from Safari and synthetic text from a second app. Confirm that Turboist appears enabled in System Settings -> General -> Login Items & Extensions -> Sharing. Record `pluginkit -m -v -i ru.tinyops.turboist.desktop.share`.
5. Check the shortcuts with the main window closed: open Quick Add, open it with one clipboard paste, and Esc. Drag a link from Safari onto the panel and confirm it fills the title. The shared draft must be present and editable, and no task must exist before saving.
6. Install the new image over a previous installation without uninstalling it. Sign-in, the local queue, the Keychain session and the Share extension must still work.
7. With link titles enabled, paste a public article link into Quick Add and confirm the title and summary fill in untouched fields after a pause. Submit immediately after pasting another such link and confirm the task keeps the link as typed. Disable link titles and confirm the panel still saves.
8. Stop the server, capture a link in Quick Add, and confirm the queued task is created once after the server returns. Confirm that a server without the required capabilities shows the update message on Connect instead of attempting sign-in.
9. Run `just test-web` and a browser smoke test against the Go-served web build if shared frontend or backend code changed.

Block the release if any step fails and keep the failing artifact and logs as
evidence.
