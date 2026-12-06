# Configuration

Two configuration sources are merged at start-up.

## Environment variables

Load from `.env` if present (copy `.env.example` to get started):

| Variable | Required | Description |
|---|---|---|
| `BIND` | ✓ | Listen address, e.g. `0.0.0.0:8080` |
| `BASE_URL` | ✓ | Public base URL used when building `Task.URL` |
| `JWT_SECRET` | ✓ | Secret for signing JWT access tokens, >= 32 bytes. Also derives the key that encrypts stored calendar credentials. Keep stable. |
| `API_TOKEN_SALT` | ✓ | HMAC salt for API tokens, >= 32 bytes. Rotating it invalidates all existing tokens. |
| `LOG_LEVEL` | - | `debug\|info\|warn\|error`, default `info` |
| `DATA_PATH` | - | Path to the SQLite database file. Default `data/turboist.db`. For a file backup, stop the service first; see [Upgrading](upgrade.md). |
| `ARGON2_MEMORY_KIB` | - | Argon2id memory cost in KiB, default `19456`. Higher values make password hashing slower and more resistant to cracking. |
| `ARGON2_TIME` | - | Argon2id iteration count, default `2`. |
| `ARGON2_THREADS` | - | Argon2id parallelism, default `1`. |
| `CALENDAR_CACHE_TTL` | - | Server-side TTL for the in-memory calendar event cache, as a Go duration (e.g. `30s`, `2m`). Default `10m`. Lower it to see edits made in Google Calendar sooner, at the cost of more API calls (and, on mobile, more radio wake-ups: the day/week views refetch events on every catch-up refresh). Must be positive. |
| `TOTP_SECRET_KEY` | - | Encryption key (≥ 32 bytes) for TOTP secrets at rest. Required to enable 2FA; if empty, `/auth/totp/*` returns an error. Keep stable - rotating invalidates all enrolled secrets. |
| `WEBAUTHN_RP_ID` | - | Relying Party ID for passkeys. Defaults to the host of `BASE_URL`. Set it only to bind credentials to a parent domain (`example.com` while the app runs on `todo.example.com`). **Changing it invalidates every registered passkey.** |
| `WEBAUTHN_ORIGINS` | - | Extra allowed origins for passkey ceremonies, comma-separated. The origin derived from `BASE_URL` is always allowed. Needed for the Android app, whose native origin is `android:apk-key-hash:<sha256>` rather than an HTTPS URL. |
| `WELL_KNOWN_PATH` | - | Directory served under `/.well-known/`. Used to publish `apple-app-site-association` and `assetlinks.json`, which iOS/Android require before the native apps may use this domain's passkeys. Leave empty when a reverse proxy already serves those paths. |
| `SENTRY_DSN` | - | Backend Sentry DSN. When set, the server reports recovered panics and every request it answers with 400 Bad Request or a 5xx, carrying the underlying cause, the route pattern, the error code and type, and the request id. A refusal answered as a 4xx (401/403/404/409/429/…) is never reported, even when a handler wrapped it in an internal error. Empty disables backend reporting. |
| `SENTRY_FRONTEND_DSN` | - | Browser and desktop Sentry DSN. Served to the SPA at runtime via `GET /api/config` (never baked into the static bundle), so toggling it needs no frontend rebuild. Desktop envelopes are relayed through `POST /api/sentry-tunnel` because the Tauri webview may only reach its pinned origin. Use a separate Sentry project from the backend. |
| `SENTRY_ANDROID_DSN` | - | Android Sentry DSN, read at build time and written into the app. Use a separate Sentry project. Empty builds an app with no reporting. |
| `SENTRY_ENVIRONMENT` | - | Environment label applied to backend, frontend and Android events (e.g. `production`, `staging`). |
| `INBOX_PROCESSING_ENABLED` | - | `true` turns on the language model job that files open Inbox tasks into projects. Default `false`. Requires `INBOX_PROCESSING_API_KEY` and `INBOX_PROCESSING_MODEL`; enabling it without them is a startup error. Task titles, descriptions and project/label names are sent to the provider. |
| `INBOX_PROCESSING_INTERVAL` | - | How often the Inbox is checked, Go duration. Default `3m`, minimum `30s`. |
| `INBOX_PROCESSING_API_URL` | - | Base URL of an OpenAI-compatible API; `/chat/completions` is appended. Default `https://openrouter.ai/api/v1`. |
| `INBOX_PROCESSING_API_KEY` | with `INBOX_PROCESSING_ENABLED=true` | Bearer key for the provider. Never logged and never returned by the API. |
| `INBOX_PROCESSING_MODEL` | with `INBOX_PROCESSING_ENABLED=true` | Model id at the provider, e.g. `openai/gpt-4.1-mini`. |
| `INBOX_PROCESSING_BATCH_LIMIT` | - | Maximum tasks sent to the model per run, `1..100`. Default `10`. |
| `INBOX_PROCESSING_TIMEOUT` | - | Timeout of a single model request, Go duration. Default `60s`. |
| `LINK_TITLES_RENDERER_URL` | - | Optional "URL → Markdown" service asked for a page title when the page itself has none (see [Link titles](link-titles.md)). The link is appended, or substituted for `{url}`. Example: `https://markdown.new/`. Empty disables the fallback. The feature itself is switched on in Settings. |
| `LINK_TITLES_RENDERER_TIMEOUT` | - | Timeout of one renderer request, Go duration. Default `30s`. |
| `MCP_ENABLED` | - | `true` mounts `/api/mcp` and exposes the API operations as MCP tools filtered by the caller's token scopes. Default `false`, which leaves `/api/mcp` unrouted. A value that is not a boolean is a startup error. See [MCP](mcp.md). |

Google Calendar OAuth credentials are not configured through environment variables. The client id and secret are entered per user in **Settings → Calendars** and stored encrypted in the database with a key derived from `JWT_SECRET`; the redirect URI is `<BASE_URL>/api/v1/calendars/google/callback`.

### Sentry error reporting

Both planes are errors-only (no performance tracing) and fully optional - leave a DSN blank to disable that side. The backend captures recovered panics and any request it answers with 400 Bad Request or a 5xx, plus background-goroutine and startup failures. What is reported is what the client was answered with, so a business refusal rendered as a 4xx never arrives as a server error, and each event is grouped by route pattern, error code and error type instead of by the stacktrace of the middleware that captured it. The frontend captures uncaught browser errors, unhandled promise rejections, and errors surfaced through SvelteKit's client pipeline; it fetches its DSN from the public `GET /api/config` endpoint on startup. The desktop shell uses the same DSN, tags its events with `component=desktop` and the host OS name, version and architecture, and posts envelopes to the same-origin tunnel included in this server.

The Android client differs: it has no server to ask, so its DSN is written into the build. Gradle reads `SENTRY_ANDROID_DSN` and `SENTRY_ENVIRONMENT` from the environment, then from the repository's `.env`, and writes them into the app. A build with no DSN has no reporting and does not offer the setting. Reporting stays off until the user turns on **Settings → This device → Send error reports to the developer**; see [Android architecture](architecture/android.md).

For release builds, `SENTRY_AUTH_TOKEN`, `SENTRY_ORG` and `SENTRY_PROJECT` (plus `SENTRY_URL` for a self-hosted Sentry) enable the upload of the ProGuard mapping that makes minified stack traces readable. Without all three the build still runs and skips the upload. They are build-time only and never reach the app.

### Passkeys (WebAuthn)

Passkeys are on by default: the Relying Party is derived from `BASE_URL`, so a
standard single-domain install needs no configuration. A `BASE_URL` the parser
cannot read a host from fails start-up; a Relying Party the WebAuthn library
rejects disables the feature (logged at WARN) and leaves password login working.

WebAuthn requires a secure context - HTTPS, or `localhost` for development. A
passkey is an additional login method, never a replacement: the password stays
as the recovery path, and a passkey login skips the TOTP step because the
authenticator already verified the user.

For the iOS app, also set `plugins.CapacitorPasskey.origin`/`domains` in
`frontend/capacitor.config.ts`, and for both native apps serve the association files. Full setup
and troubleshooting: [passkey.md](passkey.md).

### Log levels

What each level emits:

- **debug** - handler entry/exit with key params, service inputs and decision branches, repo query bind values and `sql.ErrNoRows` lookups, JWT issue/verify lifecycle, allowed rate-limit requests, access log for successful (<400) responses
- **info** - significant state changes: successful auth events, session creation/rotation, successful mutations with resulting id, backup export/restore start/finish with row counts, access log for 4xx responses
- **warn** - recoverable failures: validation errors, wrong password, expired/used/invalid tokens, rate-limit hits with client IP, business-rule rejections (plan cap exceeded, troiki slot full, forbidden placement, invalid RRULE), deferred `io.Closer` errors, access log for 5xx responses
- **error** - unexpected failures: SQL errors that are not `sql.ErrNoRows`, transaction aborts, panics

## config.yml

Business configuration: timezone, day-parts, limits, auto-labels, inbox overflow, pin caps.

```sh
cp config.example.yml config.yml
```

See `config.example.yml` for the full schema.
