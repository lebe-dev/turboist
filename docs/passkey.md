# Passkeys (WebAuthn)

A passkey signs you in with the device you already unlock - Face ID, Touch ID,
Windows Hello, an Android screen lock, or a hardware security key - instead of
typing a password.

In Turboist a passkey is an **additional** login method, never a replacement:

- The password stays as the recovery path. Deleting your last passkey is allowed
  and cannot lock you out.
- A passkey login satisfies **both factors at once** - the authenticator holds
  the key *and* verifies you - so it skips the TOTP step even on an account with
  2FA enabled.
- Credentials are **discoverable**: the login screen has no username field. The
  authenticator reports which account it holds and the server resolves the rest.

The web app works with no configuration beyond HTTPS. The native apps need a
one-time setup, described below, because the operating system will not hand an
app a credential for a domain until that domain vouches for the app.

## Web setup

Nothing to configure. On start-up the server derives its WebAuthn Relying Party
from `BASE_URL` and logs the result:

```
INFO passkeys enabled rp_id=todo.example.com origins=[https://todo.example.com]
```

Two requirements:

- **A secure context.** WebAuthn runs only over HTTPS, or on `localhost` for
  development. A plain-HTTP LAN address (`http://192.168.1.10:8080`) cannot use
  passkeys in any browser.
- **A stable Relying Party ID.** Credentials are bound to it. Changing the RP ID
  - including moving the app to a different hostname - invalidates every
  registered passkey, and users have to enrol again with their password.

If the Relying Party cannot be configured, the feature disables itself (logged at
WARN) and `/auth/passkey/*` plus `/api/v1/passkeys/*` return `404`. Password
login is unaffected - a bad passkey configuration never takes the server down.

### Optional environment variables

| Variable | Purpose |
|---|---|
| `WEBAUTHN_RP_ID` | Overrides the RP ID. Set it only to bind credentials to a parent domain - e.g. `example.com` while the app runs on `todo.example.com`, so the same passkeys keep working if you later move the app to another subdomain. It must be the app's domain or a parent of it. |
| `WEBAUTHN_ORIGINS` | Extra allowed ceremony origins, comma-separated. The origin from `BASE_URL` is always allowed. Needed for the Android app (see below). |
| `WELL_KNOWN_PATH` | Directory served under `/.well-known/`. Holds the association files the native apps need. Leave empty if a reverse proxy already serves those paths. |

See [configuration.md](configuration.md) for the full variable list.

## Using passkeys

**Add one** in Settings → Security → Passkeys, while signed in. The platform
prompts, and the passkey is stored on that device (or in its password manager).
Name it after the device - the name is only a label and can be edited later.

**Sign in** with the *Sign in with a passkey* button on the login screen. It
appears only when the browser supports WebAuthn *and* the instance has at least
one passkey registered, so a fresh install shows nothing until you enrol.

Up to **20 passkeys** per account.

### One passkey is not automatically on every device

Where a passkey lives depends on where it was created:

| Created with | Available on |
|---|---|
| iCloud Keychain (Safari / iOS / macOS) | Every Apple device on the same Apple ID |
| Google Password Manager (Chrome / Android) | Every device signed into that Google account |
| A platform authenticator with no sync (some Windows Hello setups) | That one device |
| A hardware security key | Wherever you plug it in |

A passkey created with Touch ID on a Mac will **not** appear on an Android phone.
On the new device either sign in with the password once and add a second passkey
there, or use the platform's cross-device flow (scan a QR code with the phone
that holds the credential).

## Native app setup (iOS / Android)

For iOS, unlike everything else on native, this is **build-time** configuration:
iOS bakes the associated-domains entitlement in at sign time, so an iOS build
targets one instance domain. The native Android client skips step 1. Skip this section entirely and the apps sign in with a password
as before.

### 1. Point the build at your domain

In `frontend/capacitor.config.ts`:

```ts
CapacitorPasskey: {
    origin: 'https://todo.example.com',
    domains: ['todo.example.com'],
    autoShim: true
}
```

Then `just mobile`. The plugin's sync hook writes the iOS entitlement into the
generated host project. Confirm it ran - `npx cap sync ios` must list
`@capgo/capacitor-passkey` among the plugins.

### 2. Serve the association files

Both platforms fetch a file from the Relying Party's domain to confirm the app
may use its credentials. Put them in `deploy/well-known/` and set
`WELL_KNOWN_PATH=/app/well-known`; `docker-compose.yml` already mounts that
directory into the container. A reverse proxy serving the same two paths works
just as well.

**`/.well-known/assetlinks.json`** (Android) - needs the
`delegate_permission/common.get_login_creds` relation **and**
`delegate_permission/common.handle_all_urls` (Google still requires both, even
though only the first is about passkeys), plus the SHA-256 fingerprint of the
certificate that signed the **installed** APK, under the package
`ru.tinyops.android.turboist`. An app that is not named here gets the passkey
sheet and then a failure, however correct its fingerprint is.

```json
[
  {
    "relation": [
      "delegate_permission/common.handle_all_urls",
      "delegate_permission/common.get_login_creds"
    ],
    "target": {
      "namespace": "android_app",
      "package_name": "ru.tinyops.android.turboist",
      "sha256_cert_fingerprints": ["91:99:F3:…"]
    }
  }
]
```

Where the fingerprint comes from:

```sh
# just android-native-deploy builds the debug APK -> the local debug keystore signs it
keytool -list -v -alias androiddebugkey -keystore ~/.android/debug.keystore \
    -storepass android | grep SHA256
```

A debug keystore is per-machine, so building on a second machine means adding
that fingerprint too. For a Play Store build take the fingerprint from Play
Console → *App integrity* → *App signing key certificate*, since Play re-signs
the upload.

**`/.well-known/apple-app-site-association`** (iOS) - served as JSON with **no**
file extension:

```json
{ "webcredentials": { "apps": ["TEAMID.ru.tinyops.turboist"] } }
```

Verify both are actually served, and look at the **body**: a SPA answers any
unknown path with `200` and `index.html`, which passes a status-code-only check.

```sh
curl https://todo.example.com/.well-known/assetlinks.json
```

The server also reports what it found at start-up:

```
INFO well-known files served path=/app/well-known files=[assetlinks.json apple-app-site-association]
```

A `WARN` there (directory missing, empty, or unreadable) is the answer to a `404`
on those paths. The container runs rootless as uid 10001, so the files must be
world-readable (`chmod 644`).

### 3. Allow the Android app origin

Android Credential Manager is not a browser: it reports
`android:apk-key-hash:<base64url-sha256>` in `clientDataJSON` rather than your
HTTPS origin. Convert the fingerprint and add it to the server:

```sh
python3 -c 'import base64,sys; print("android:apk-key-hash:"+base64.urlsafe_b64encode(bytes.fromhex(sys.argv[1].replace(":",""))).decode().rstrip("="))' \
    91:99:F3:…
```

```sh
WEBAUTHN_ORIGINS=android:apk-key-hash:kZnz5woESO8kA7iFlIjUCXVvfA_Nw1LbKOfUfX0w0PA
```

The value comes from the signing certificate, not from the package name. A build
signed by a different key (Play App Signing, another developer's machine)
reports a different origin and needs its own entry.

Without it the ceremony runs to completion on the device and then fails at
`/auth/passkey/login/finish` with `401`. iOS 17.4+ reports the HTTPS origin
configured in step 1 and needs nothing extra.

### The native Android client

`android-native/` is the Android app - Compose rather than a WebView - and it
signs in with passkeys through Credential Manager. It needs steps 2 and 3, not
step 1: there is no domain to bake in, because the server is typed in by the user
at first launch and the relying party follows whatever instance the app is
connected to. So the association file has to be served **by that instance**, and
its `WEBAUTHN_ORIGINS` has to allow the origin of the certificate that signed the
installed APK.

Everything on the server side of that can be checked without a phone:

```sh
just android-native-passkey-preflight
```

It builds the server, starts an instance configured as a relying party with its
own database and `deploy/well-known/` published under `/.well-known/`, and then
asserts what the app depends on: `GET /api/config` reports passkeys as enabled,
the association file is served **as `application/json`** and names both packages
with a fingerprint each, enrolment asks for a discoverable credential bound to
the configured RP ID, login names no account and no credential, and both
ceremonies still have the shape of the recordings the client's tests are pinned
to. Run it after changing `deploy/well-known/`, the WebAuthn configuration, or
anything about the ceremony payloads.

It starts an instance of its own because an ordinary development instance is
plain HTTP on `localhost`: no relying party comes up there at all, and
`/.well-known/assetlinks.json` is answered by the SPA fallback with `200` and
`index.html` - the exact trap above, and the reason a status-code check proves
nothing.

What it cannot cover is the platform prompt: Credential Manager fetches the
association file itself, over HTTPS, from the relying party's real domain, so
registering and signing in with an actual credential needs an HTTPS instance on
a real domain and a device signed into a passkey provider. That step is a device
check, and everything on either side of it is covered here.

In the app itself the two halves sit where the web client puts them: the sign-in
screen offers a passkey button - only when the instance reports both
`passkeys.enabled` and `passkeys.available`, since a button that can only end in
an explanation is worse than no button - and **Settings → Passkeys** lists the
account's credentials and enrols a new one. The list is never cached: a stale
answer to "which devices can sign in to this account" is worse than no answer,
so an unreachable server is stated as such.

What the user sees when a prerequisite is missing is deliberately specific, and
worth reading as a diagnosis:

| On screen | What it means |
|---|---|
| No passkey button on the sign-in screen | `GET /api/config` said `passkeys.enabled` or `passkeys.available` is false: WebAuthn is not configured on that instance, or nobody has enrolled a credential yet. |
| *"This device could not verify the server for passkeys"* | The device would not accept this instance as the credential's owner. It fetched `assetlinks.json` and the file did not vouch for this app - missing, answered by the SPA fallback, naming only the other package, listing a fingerprint that is not the installed APK's, or served from a host the device cannot reach over a trusted certificate. The platform reports this check as a *data* error, the browser as a *security* error; both land on this sentence. |
| *"This device has no passkey for this account"* | The account has passkeys, but none of them lives on (or syncs to) this phone. Sign in with the password once and add one from settings. |
| *"The server did not accept that passkey"* | The ceremony finished on the device and the server refused it - most often the `android:apk-key-hash:` origin missing from `WEBAUTHN_ORIGINS`. |

## Troubleshooting

| Symptom | Cause |
|---|---|
| No passkey button on the login screen | No passkey registered yet, or the browser has no WebAuthn support (check `GET /api/config` → `passkeys.available`). |
| Registration fails immediately in the browser | Not a secure context - plain HTTP over a LAN address or IP. |
| Android: *"RP ID not found"* | The device could not fetch a valid `assetlinks.json` from the RP ID's domain: not served, served as HTML by the SPA fallback, unreadable by the container user, unreachable from the device, or behind a certificate the device does not trust. The platform folds this into its `[50152]` validation failure, which an app only sees as a `DataError` with no further detail. |
| Android: *"RP ID cannot be validated"* (`GetPublicKeyCredentialDomException` with `dom_error=DataError`) | The file was fetched but does not vouch for this app: wrong package name, a fingerprint that is not the one which signed the installed APK, or a `relation` array without `delegate_permission/common.handle_all_urls`. Google's own Digital Asset Links check reports `linked: true` on `get_login_creds` alone, so the fingerprint being right does not mean the file is. |
| Android app: the sign-in screen says the server could not be verified, in a development setup | The device fetches `https://<rp-id>/.well-known/assetlinks.json` itself, over the public internet and with its own trust store. An instance on a LAN address, an internal-only DNS name, a self-signed certificate on a development domain, or `WELL_KNOWN_PATH` left unset fails that fetch even though the app reaches the server fine - and a plain-HTTP instance can never pass it. Point the app at an HTTPS instance on a real domain that serves the file. |
| Native: `Cannot read properties of undefined (reading 'id')` | The passkey plugin is missing from the build, or the call reached it shaped as the wrong ceremony. Both are covered by `frontend/src/lib/webauthn/` and its tests - see [mobile.md](web/ios.md). |
| `401` right after the device prompt succeeds | The reported origin is not allowed: add the Android `apk-key-hash` origin to `WEBAUTHN_ORIGINS`, or check that the iOS build sends the configured HTTPS origin. |
| Everything is fixed but the device still fails | Both platforms cache the association result. Reinstall the app (Android: or clear Google Play services storage) rather than assuming the fix did not land. |
| All passkeys stopped working after a move | The RP ID changed. Sign in with the password and enrol again. |

### Android: the device will not accept the server (`DataError`)

`GetPublicKeyCredentialDomException` with `dom_error=DataError` means nothing
reached an authenticator: Credential Manager validates the association *before*
it draws the sheet, and everything it can refuse there - no association file, the
SPA's `index.html` served with `200`, a package name that is not the installed
app's, a fingerprint that is not the APK's, a host it cannot reach over a trusted
certificate - arrives as one `DataError` with no detail. The phone shows *"This
device could not verify the server for passkeys"*, and the server log holds
`auth: passkey login challenge issued` with no `passkey login ok` or `passkey
login rejected` after it, because nothing was ever posted back.

The checks, in the order worth doing them:

```sh
# 1. The file reaches the internet as JSON, from the domain the app is pointed at.
#    Look at the body: a "200" whose body is the web app proves nothing.
curl -si https://todo.example.com/.well-known/assetlinks.json

# 2. It names the native package - not the Capacitor app that no longer exists,
#    `ru.tinyops.turboist` - with the fingerprint of the certificate that signed
#    the INSTALLED APK (a debug build: this machine's debug keystore).
keytool -list -v -alias androiddebugkey -keystore ~/.android/debug.keystore \
    -storepass android | grep SHA256

# 3. Google's own validator agrees. `"linked": true` is the pass; a bare
#    `{"maxAge": "3600s"}` is "not linked", cached for an hour.
curl -sG https://digitalassetlinks.googleapis.com/v1/assetlinks:check \
    --data-urlencode source.web.site=https://todo.example.com \
    --data-urlencode relation=delegate_permission/common.get_login_creds \
    --data-urlencode target.android_app.package_name=ru.tinyops.android.turboist \
    --data-urlencode "target.android_app.certificate.sha256_fingerprint=91:99:F3:…"
```

If all three pass, the remaining candidate is the origin: the same fingerprint
converted to `android:apk-key-hash:` has to be in `WEBAUTHN_ORIGINS` (step 3
above) - but a gap there shows up as a `401` *after* the sheet succeeds, not as
this error.

Two caches stand between a corrected file and a working phone: Google's validator
keeps its verdict for up to an hour, and the device keeps its own. Reinstalling
the app, or clearing Google Play services storage, makes the device ask again,
but the validator's copy still has to expire - so a fix can take an hour to show
on a phone that has already tried, and a retry a minute later proves nothing.

## How it works

The wire protocol, error codes and endpoint list live in
[API.md](../API.md); the server-side design - discoverable
credentials, the single-use in-memory challenge store, signature-counter
write-back - is in
[architecture/backend.md](architecture/backend.md#passkeys-webauthn).

Ceremony code on the client is in `frontend/src/lib/webauthn/`: the web path goes
through `navigator.credentials`, the native path through platform APIs, and both
speak the same JSON shape to the server.

## Security notes

- **Passkeys are phishing-resistant.** The credential is bound to the RP ID, so a
  look-alike domain cannot use it, and there is no shared secret to leak.
- **`/api/v1/passkeys/*` requires a JWT session.** An API token - even one with
  `["*"]` - is rejected there: enrolling a passkey mints a password-equivalent
  credential, and a long-lived token must not be able to do that.
- **Cloned-authenticator detection.** Every assertion writes the authenticator's
  signature counter back, so a copied credential can be spotted. Synced passkeys
  legitimately report `0` and are not flagged.
- **Ceremonies expire.** A challenge is valid for 5 minutes and exactly one
  attempt; a replayed response is refused with `passkey_ceremony_invalid`.
