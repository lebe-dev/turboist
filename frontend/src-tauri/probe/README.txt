# Desktop transport probe

Test harness for measuring the packaged shell. It is not part of the product
and adds no behavior to the app bundle.

Files:

- `probe.html`, `probe.js` - page packaged as the window entry of a probe build.
  Measures the webview origin, same-origin route resolution, REST/SSE over the
  webview network, IndexedDB persistence, and the native transport commands.
- `observer.js` - injected into a copy of the real SPA to record what the shell
  rendered; the next probe run forwards the record.
- `harness.py` - disposable HTTPS instance: terminates TLS with a trusted
  mkcert certificate in front of a local Turboist instance on loopback, forwards
  requests unchanged, and records probe reports.
- `build.sh` - builds a probe variant of the arm64 app with a config override.

Setup:

```sh
mkcert -cert-file cert.pem -key-file key.pem 127.0.0.1 localhost

# disposable Go instance
BIND=127.0.0.1:8790 BASE_URL=https://127.0.0.1:8791 \
JWT_SECRET="$(openssl rand -hex 24)" API_TOKEN_SALT="$(openssl rand -hex 24)" \
DATA_PATH="$PWD/data/turboist.db" ./turboist -config config.yml

python3 frontend/src-tauri/probe/harness.py \
  --port 8791 --upstream-port 8790 \
  --cert cert.pem --key key.pem --report-file reports.jsonl
```

Build a probe app:

```sh
frontend/src-tauri/probe/build.sh probe probe.html \
  "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ipc: http://ipc.localhost https://127.0.0.1:8791; object-src 'none'"
```

The bundle lands in `frontend/src-tauri/target/aarch64-apple-darwin/release/bundle/macos/`.

## Session and stale-server probe (T07)

`session-probe.html`/`session-probe.js` drive the session commands directly:
capability discovery, password setup, Keychain establish, an authenticated
request, TOTP setup and OTP login, logout revocation, then (on the next launch)
restore, SSE owner delivery and logout.

```sh
# TOTP must be configured on the disposable instance
TOTP_SECRET_KEY="$(openssl rand -hex 24)" ... ./turboist -config config.yml

frontend/src-tauri/probe/build.sh t07session session-probe.html "<csp with https://127.0.0.1:8791 in connect-src>"
# install the built app, launch it, quit, launch again for the restore run
```

`stale-boot.html` seeds the desktop server URL and loads the real SPA. Run it
against a harness started with `--without-desktop-sessions`; the observer record
shows the upgrade guidance on the Connect screen. The next session-probe run
forwards the previous `t01.spaBoot` record as `spa-boot-previous`.
