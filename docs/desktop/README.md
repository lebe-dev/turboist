# Desktop app

The desktop app is a Tauri 2 shell for macOS on Apple Silicon. It packages the
same SvelteKit single-page application as the web client, adds a global Quick Add
panel and a native Share extension, and talks to a Turboist Go server over HTTPS.
The web app stays in the browser, iOS stays on Capacitor and Android stays a
separate native client; the component layout is described in
[Frontend architecture](../architecture/frontend.md#desktop-shell).

## Status

The MVP is implemented in `frontend/src-tauri/`: local arm64 builds, the Quick
Add panel, before-save link previews, the system Share extension and the signed
release pipeline. A notarized release image has not been produced and accepted
yet, so the signed installer, Gatekeeper and clean-machine behaviour described
here are the target of the first release acceptance. Local builds use an Apple
Development identity and are not for distribution.

## Requirements

| Item | Requirement |
|---|---|
| Mac | Apple Silicon (arm64). Intel Macs are not supported. |
| macOS | Built and tested on macOS 27.2 (build 26B123). The bundle declares a minimum of 11.0, which has not been tested; do not rely on it until release acceptance confirms it. |
| Server | A Turboist server that advertises `capabilities.desktopSessions` in `GET /api/config`. Before-save previews also need `capabilities.linkPreview`. The first server release expected to carry both is 1.21.0; the capability flags are authoritative, not the version string. |
| Network | HTTPS only. The shell refuses a plain `http://` server URL and requires a bare origin without a path. The instance must be reachable directly, including the `/api/v1/events` stream; see [Installation](../install.md) for the proxy settings. |

## Guides

- [Install and upgrade](install.md): signed installer, first launch, connect, sign in, local data.
- [Using the desktop app](operation.md): Quick Add, hotkeys, clipboard, Share, previews, offline capture.
- [Development](development.md): recipes, tools, local signing and the dev instance.
- [Release](release.md): release inputs, artifacts, CI and the owner-only acceptance steps.

## Scope

Included in the MVP: the main window, global Quick Add, explicit one-shot
clipboard paste, before-save link metadata, system Share, Inbox and offline
capture, per-account offline databases, macOS Keychain session storage, a
shortcut settings screen and error reporting tagged with the host OS.

Not in this release: Intel or universal builds, Windows and Linux, desktop
passkeys, a menu bar item, automatic updates and backup and restore. Backup
stays available on web and iOS; the desktop settings page explains that it is
unavailable.
