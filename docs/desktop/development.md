# Desktop development

The shell lives in `frontend/src-tauri/`, with the Swift Share extension under
`frontend/src-tauri/macos/`. The window renders `frontend/build`, so a change to
the SPA is a change to the desktop app; there is no second copy of the screens.

## Prerequisites

| Tool | Used for |
|---|---|
| macOS on Apple Silicon with Xcode and the macOS SDK | all desktop recipes |
| Rust toolchain (`cargo`) | shell and tests |
| Node with yarn | SPA build and dev server |
| `just` | recipes |
| One code signing identity in the login keychain | `desktop-build`; Apple Development is enough |
| `mkcert` with its CA trusted (`mkcert -install`) | `desktop-dev` |
| `go`, `python3`, `curl`, `openssl` | `desktop-dev` and the local instance |
| `swift-format` (ships with Xcode) | `desktop-lint` |

A sandboxed App Group cannot be signed ad-hoc, so a build without a team
identity stops before compiling. The identity is the first Apple Development
certificate found, then the first Developer ID Application certificate; set
`TURBOIST_DESKTOP_SIGN_IDENTITY` to choose one explicitly. A self-signed
certificate does not work: macOS reports no team identifier for it, so the
sandboxed extension cannot open its App Group container. Local builds only need
an Apple-issued Apple Development certificate, not a Developer ID.

## Recipes

| Recipe | Alias | What it does |
|---|---|---|
| `just desktop-dev` | - | Starts a Go instance built from the working tree, terminates TLS with mkcert and runs `yarn tauri dev`. |
| `just desktop-test` | `just test-desktop` | Desktop-scoped Vitest, the full frontend suite, `cargo test` and the Swift XCTest suite. |
| `just desktop-lint` | `just lint-desktop` | `svelte-check`, `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings` and strict `swift-format`. No fixes. |
| `just desktop-build` | `just build-desktop` | Stamps `VERSION`, builds the SPA and an arm64 `.app`, embeds and signs the Share extension, then verifies the bundle. Publishes nothing. |
| `just desktop-release` | `just release-desktop` | Release variant: preflight, lints, tests, Developer ID signing, notarization and the `.dmg`. See [Release](release.md). |

`just test` and `just lint` stay platform-independent and do not call a desktop
recipe; the desktop checks run separately, also in CI.

### The dev instance

`just desktop-dev` builds the server from the working tree and starts it on
`127.0.0.1:8790` with a database of its own, then puts a TLS terminator on
`https://127.0.0.1:8791`. Enter that HTTPS address on the Connect screen. State
(certificate, secrets, database, logs) lives under
`frontend/src-tauri/target/desktop-dev/` and survives restarts; delete the
directory for a clean instance. Ctrl-C stops both processes and frees the ports.

The dev instance is disposable and loopback-only. The repository `.env` is not
loaded because the server runs from its own directory.

| Variable | Default | Meaning |
|---|---|---|
| `TURBOIST_DESKTOP_DEV_API_PORT` | `8790` | internal HTTP port |
| `TURBOIST_DESKTOP_DEV_HTTPS_PORT` | `8791` | HTTPS port entered in the app |
| `TURBOIST_DESKTOP_DEV_CONFIG` | `config.yml`, else `config.example.yml` | server config |
| `TURBOIST_DESKTOP_SIGN_IDENTITY` | first local identity | signing identity for `desktop-build` |
| `TURBOIST_DESKTOP_BUILD_VERSION` | contents of root `VERSION` | version stamped by `desktop-build` |

System Share is not exercised by `desktop-dev`: the extension is part of the
installed bundle, so use `desktop-build` for a manual Share check.

## Local build and Share check

```sh
just desktop-build
```

The app is written to
`frontend/src-tauri/target/aarch64-apple-darwin/release/bundle/macos/Turboist.app`.
The build stamps the root `VERSION` into `frontend/package.json` for the build
and restores the file afterwards, so the working copy keeps `0.0.0`. The Share
extension receives the same version from the app.

The build verifies the bundle identifiers, thin arm64 architecture, embedded
extension, signatures, the App Group, the extension sandbox and the version.
It then drops the PlugInKit registration so the build does not change the
user's Share menu. To check Share by hand, install a copy and enable the
extension explicitly:

```sh
cp -R frontend/src-tauri/target/aarch64-apple-darwin/release/bundle/macos/Turboist.app ~/Applications/
frontend/src-tauri/macos/build-share.sh \
  --app "$HOME/Applications/Turboist.app" \
  --identity "Apple Development: ... (TEAMID)" \
  --enable
```

Open the installed app once and check System Settings -> General -> Login Items
& Extensions -> Sharing. Remove the copy when finished.

## Icons

`frontend/src-tauri/icons/icon.svg` is the source; the rendered PNG set and
`icon.icns` are committed. The artwork follows the macOS icon grid: a 1024
canvas with an 824 rounded square inset by 100, so the Dock draws it at the size
of the system icons. The About panel embeds `icons/icon.png` directly, so it
shows the same rounded icon in `tauri dev`, where the executable has no bundle.
`build.rs` stamps the About version from the root `VERSION` and, for a dev
build, appends the git short hash as the build number. `tauri dev` runs the
executable without a bundle and macOS labels an unbundled process after its
executable, which is why the binary target is named `Turboist`.

After changing the artwork, rerender the icon files:

```sh
frontend/src-tauri/scripts/make-icons.sh
```

The script needs `rsvg-convert` (`brew install librsvg`) and the Xcode command
line tools.

## Checks

`just desktop-test` runs the desktop Vitest set, the full frontend suite, the
Rust tests and the Swift XCTest suite. `just desktop-lint` runs `svelte-check`,
rustfmt, clippy with warnings as errors and `swift-format` in strict mode.

Both recipes run on macOS arm64 and need Xcode and a Rust toolchain.
`desktop-build` checks the platform, Xcode, cargo, yarn and the signing identity
before it compiles and names the missing tool when one is absent.

## CI

`.gitlab-ci.yml` defines a `.desktop-macos` template and three jobs:
`desktop_lints`, `desktop_tests` and `desktop_build`. They run `just desktop-lint`,
`just desktop-test` and `just desktop-build` on a runner tagged `macos-arm64`,
cache `frontend/src-tauri/target/` per ref and publish no artifact.

The runner needs Xcode, a Rust toolchain, Node with yarn, `just` and one Apple
Development identity in its login keychain. Until a runner is registered under
that tag the jobs stay pending; `just test` and `just lint` still cover the
shared code. The release job is described in [Release](release.md).
