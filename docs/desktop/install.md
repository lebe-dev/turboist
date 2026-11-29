# Install and upgrade

## Install from the disk image

Release images are named `Turboist-<version>-arm64.dmg`. A release build is
signed with a Developer ID Application identity, notarized and stapled. To
install:

1. Open the image and drag Turboist to Applications.
2. Eject the image.
3. Launch Turboist from Applications.

A release image is expected to open without a Gatekeeper warning. That path has
not been confirmed on a clean Mac yet: it is checked during release acceptance,
and a local `just desktop-build` uses an Apple Development identity that must not
be distributed. If macOS blocks a release build, do not disable Gatekeeper;
report the build and the `spctl` output instead.

## First launch

The first launch shows the Connect screen.

1. Enter the base URL of your Turboist server, for example
   `https://todo.example.com`. The app accepts only a bare HTTPS origin: no path,
   query, fragment or credentials.
2. The app reads `GET /api/config` and checks `capabilities.desktopSessions`. A
   server without the flag is reported as too old for the desktop app, and no
   sign-in request is attempted. See [Requirements](README.md#requirements) for
   the expected server version.
3. On a server with no user yet, the setup screen creates the single user.
   Otherwise sign in with the password and, when enabled, the one-time code.

Passkeys are not available in the desktop app for this release.

The session is created as a desktop session. The access token stays in the app
process, and the rotating refresh token is stored in the macOS Keychain. The app
restores that session on the next launch and rotates the token once. Up to five
desktop sessions are kept per account; older ones are pruned by the server.

## Upgrade

Install the newer image over the existing copy in Applications. The bundle
identifier (`ru.tinyops.turboist.desktop`) and the signing team keep local state
reachable: the webview store, the per-account IndexedDB databases and the
Keychain item are tied to them. Do not rename the app bundle or change the
bundle identifier.

An in-place replacement was verified to keep the webview store and IndexedDB.
The Keychain item and the signed upgrade path are part of release acceptance.
Sign-in state, queued offline changes and the Share extension should survive an
upgrade that keeps the identity.

## Sign out

Sign out from the account menu at the bottom of the sidebar. The app revokes the
desktop session on the server, deletes the Keychain item and returns to the
sign-in screen; the server address is kept as configuration. If unsent offline
changes are queued, the app asks before discarding them; cancelling keeps both
the session and the queue.

Signing in as another user on the same server opens that user's offline database
and leaves the previous one intact. A notice reports where unsent changes remain.
"Log out everywhere" in Settings -> Security -> Sessions ends every session of
the account.

## Local data and uninstall

Quitting and deleting `Turboist.app` does not remove local data. These locations
belong to the app:

| Data | Location |
|---|---|
| Webview store and IndexedDB | `~/Library/WebKit/ru.tinyops.turboist.desktop/` |
| Webview cache | `~/Library/Caches/ru.tinyops.turboist.desktop` |
| Shortcut settings | `~/Library/Application Support/ru.tinyops.turboist.desktop/shortcuts.json` |
| Refresh token | Keychain generic password, service `ru.tinyops.turboist.desktop.session` |
| Share handoff | `~/Library/Group Containers/<TEAM_ID>.ru.tinyops.turboist.desktop.share/Share/` |

Removing the Keychain item signs the app out. Removing the App Group directory
drops captured shares that were not acknowledged yet. To reset the app
completely, quit it, delete the app and these locations, then install again.
