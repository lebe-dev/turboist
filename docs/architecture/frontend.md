# Frontend Architecture

The web client is a SvelteKit 2 / Svelte 5 single-page application written in TypeScript, styled with Tailwind CSS 4 and bits-ui/shadcn-svelte primitives. It builds to static files with `adapter-static` (`fallback: index.html`), is embedded into the Go binary by `//go:embed all:frontend/build`, and is served by the same process as the API. The same bundle also runs inside the Capacitor iOS shell and the Tauri macOS shell; the Android client is a separate Kotlin application and is described in [android.md](android.md).

## Boot and routing

Server-side rendering is off (`ssr = false`, `prerender = false` in `src/routes/(app)/+layout.ts`): the browser owns the whole lifecycle, and the server only serves files and the API.

- `src/routes/(app)/` is the authenticated shell: today, tomorrow, week, next-week, inbox, project(s), troiki, search, completed, label(s), context, task, settings, share.
- `src/routes/(auth)/` holds login and setup.
- `src/routes/privacy-policy/` and `src/routes/terms-of-service/` are the only public content routes. The route sets live in `lib/auth/guard.ts` (`AUTH_ROUTES`, `PUBLIC_ROUTES`).

`lib/auth/guard.ts` is a pure decision function used by the app and auth layouts. `AuthStore` bootstraps the session by refreshing the token once: a real rejection sends the user to `/login` (or `/setup`), while an unreachable server produces an offline session and the shell renders from the read-through cache instead of redirecting. The access token lives in memory only; the refresh token is an HttpOnly cookie on web and a platform-secure value on iOS.

The shell then loads the workspace with one `GET /api/v1/config` (`configStore.load()`), fans the response out to the domain stores, applies the locale, and schedules the offline cache warmer. It also owns the quick-add dialog, the quick switcher, the selection action bar, the Today banner, the offline banner and the calendar reconnect banner.

## API layer

`lib/api/client.ts` is the only HTTP entrypoint; `lib/api/endpoints/*` are thin, typed wrappers per domain and `lib/api/types.ts` mirrors the server DTOs.

- **Auth.** Every request carries the in-memory access token. A `401` that says the token aged out triggers one shared refresh (single-flight across concurrent callers) and one retry with the same request body and idempotency key. A failed refresh calls `onRefreshFailure`, which changes the auth state and clears the session.
- **Errors.** A non-2xx response is parsed into `ApiError` (`lib/api/errors.ts`) carrying `code`, `status` and `details` from the server envelope. `describeError` turns it into the sentence a dialog or toast shows.
- **Queries.** Query parameters are canonicalized so two callers build the same URL. Identical concurrent GETs are coalesced into one wire request; this is a singleflight window, not a cache.
- **Conditional reads.** `conditional: true` sends `If-None-Match` when an ETag is known and resolves to the `NOT_MODIFIED` sentinel on `304`. Only `GET /api/v1/config` uses it today, which is what makes a reconnect on an unchanged workspace cost no payload.
- **Idempotency and origin.** When the offline bridge is active, every mutation gets an `Idempotency-Key` (a fresh UUID, or the stored key of a replayed op), and every mutating request carries `X-Client-Origin` so the server can suppress this tab's own SSE echo.
- **Mutations.** A successful mutation fires `onMutation`, which feeds `lib/realtime/selfRefresh.ts`: local derived data (the sidebar bundle, lists the shell holds) is refreshed without waiting for an SSE event.

The client never talks to SQL, IndexedDB or the sync endpoints. It is online-first and reads the workspace through the REST API; the offline layer is a degradation mode around this same client.

## Data flow and stores

There is no global task store. Task lists are page-owned: a route fetches through `lib/api/endpoints/tasks.ts`, renders from local state, and mutates optimistically through `useListMutator`. Cross-page lists and counters live in `lib/stores/` as rune-based singletons: contexts, projects, labels, settings, app settings, troiki, harpoon, pinned tasks, plan stats, inbox stats, templates, recent items and recent projects.

`configStore` is special: it is the boot aggregate and the mid-session refresh. `load()` writes every slice, including `settings` and `appSettings`; `refresh()` applies only server-owned slices (plus the server-owned `todayLockUntil` and `weekLockUntil` parts of settings) and skips the rest, because they are edited optimistically and a late server copy would revert a pending PATCH. `userState` is reconciled through `reconcileFromServer`, which stands down while a local write is unacknowledged.

Page-level data uses `lib/hooks/`:

- `usePageLoad` splits user intent (`refetch`, with spinner and error toast) from background revalidation (`revalidate`, silent). A local-mutation `epoch` lets a background response that raced a local write be discarded instead of resurrecting a just-completed task.
- `useListMutator` applies an optimistic change, advances that epoch, and reconciles with the server response.
- `useInvalidation` subscribes to the DOM `turboist:invalidate` event for one or more scopes.
- `useCatchupRefetch` runs a one-shot refresh when the SSE reconnect timestamp or the outbox drain timestamp advances.

## Realtime

`lib/realtime/events.svelte.ts` owns one SSE connection per tab. It first calls `POST /api/v1/events/ticket` for a short-lived single-use ticket, then opens `GET /api/v1/events?ticket=...`. The browser's own reconnect is never used: it would reuse the consumed ticket URL. Any drop tears the stream down and re-handshakes with capped backoff, while a watchdog re-handshakes when the 25-second server `ping` has not arrived for 70 seconds. A stream counts as healthy after 10 seconds; otherwise a flapping connection backs off.

The shell subscribes to the data scopes and feeds them into `createScopeCoalescer` (a 200 ms window). A burst resolves to one aggregate request through `refreshForScopes`: `/api/v1/config` when lists, labels, contexts, projects or settings may have moved, otherwise `/api/v1/stats/sidebar` when only counters could have changed. The same coalesced scopes are re-dispatched as `turboist:invalidate` events for page-level views. After a reconnect the server has no replay, so one `GET /api/v1/config` catches up; the same catch-up runs after the offline outbox drains.

The per-tab `clientOrigin` is sent on every mutation and bound to the stream at ticket time. `Hub.Publish` skips that origin, so the tab that made a change never receives its own echo; it already applied the change from the mutation response and refreshes derived data through `selfRefresh`.

## Offline layer

`lib/offline/` wraps `ApiClient` through the `OfflineBridge` interface. It is a read-through IndexedDB cache plus a four-operation semantic outbox:

- reads are keyed by request path (and canonical query); a successful GET is written through, and a network error serves the last copy with an "as of" timestamp;
- only `task.complete`, `task.uncomplete`, `task.createInbox` and `task.createProject` may be queued offline; a project capture keeps its destination (project, section) and replays to the same creation endpoint; replay is FIFO with the stored `Idempotency-Key`;
- the cache warmer pre-fetches the primary sidebar destinations and the boards of pinned projects;
- when IndexedDB is unavailable the bridge is a no-op and the app behaves exactly like the purely online build.

`lib/offline/readCache.ts` holds a path-to-extractor registry, because aggregate responses nest task arrays where a top-level probe cannot see them. Task detail and search have fallbacks that rebuild an answer from whatever the cache already holds. The full behaviour, acceptance checklist and limitations are in [offline.md](offline.md).

## Native iOS shell

Capacitor (`frontend/capacitor.config.ts`, `frontend/ios/`) runs the same SPA in a WKWebView. `lib/native/` isolates the platform-specific parts. `platform.ts` resolves one of three platforms - `web`, `ios` (Capacitor) and `desktop` (Tauri) - and `isCapacitorPlatform()` guards every iOS-only path so the desktop shell never takes a Capacitor branch. `secureToken.ts` stores the iOS refresh token in the platform keychain, `serverUrl.ts` holds the user-entered address, and `deepLink.ts` routes `turboist://` links and widget actions into the app graph. The Android client is not Capacitor: it is a fully native Kotlin/Compose application with its own replica and sync loop.

## Desktop shell

The Tauri 2 macOS app (`frontend/src-tauri/`) packages the same static SPA for arm64 macOS only. The webview origin is `tauri://localhost` and it has no CORS relationship with the instance, so every REST call goes through the native transport and SSE is opened in Rust. `lib/native/desktopIpc.ts` is the typed IPC surface, `desktopFetch.ts` adapts it to `fetch` for `ApiClient`, and `desktopSession.ts` connects the shell-owned session to `AuthStore`.

Sentry is enabled for the desktop shell like for the web client. The same runtime DSN comes from `GET /api/config`; events carry the `component=desktop` tag plus the host OS name, version and architecture read by `desktop_system_info`. Because the webview CSP only allows the local origin, envelopes go through the server's `POST /api/sentry-tunnel`, sent over the native transport rather than the webview's `fetch`.

| Item | Value |
|---|---|
| Bundle | `ru.tinyops.turboist.desktop`, product `Turboist`, thin arm64 |
| Share extension | `Contents/PlugIns/TurboistShare.appex`, `ru.tinyops.turboist.desktop.share` |
| Windows | `main`, plus a hidden `quick-add` panel (640x248, borderless, transparent, always on top) |
| Capabilities | `capabilities/default.json` grants `core:default` and `core:window:allow-start-dragging` to both windows; the title bar, clipboard and shortcuts are Rust commands |
| Declared floor | `LSMinimumSystemVersion` 11.0; only macOS 27.2 on arm64 has been tested |

The webview has no IPC permissions beyond `core:default` and the window drag permission above; the commands in `src-tauri/src/` are app commands, not plugin permissions. The content security policy in `tauri.conf.json` is:

```text
default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ipc: http://ipc.localhost; manifest-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'
```

`script-src` allows inline scripts because SvelteKit injects its bootstrap inline; every other directive stays strict and `connect-src` is local, so the webview cannot reach the instance directly.

The main window keeps its native resizable frame. Before showing it, `src-tauri/src/window_chrome.rs` extends the content into the title bar and hides the native controls without removing them from accessibility, so tiling managers can still recognize a standard window. `lib/stores/windowChrome.svelte.ts` keeps the title bar choice in localStorage; the sidebar header, the top bar and the auth screens carry `data-tauri-drag-region` while the title bar is hidden. The floating Quick Add panel is separate.

Both desktop windows leave drag-and-drop to WebKit (`dragDropEnabled: false`). Tauri’s native file-drop handler otherwise consumes DOM drag events needed to move tasks and drop text into Quick Add.

The native About panel is built from `frontend/src-tauri/build.rs`, which stamps the root `VERSION` and, for a dev build, the git short hash (`TURBOIST_APP_VERSION` and `TURBOIST_APP_BUILD`), and embeds `icons/icon.png` so the panel shows the rounded macOS icon without a bundle.

### Connection

The Connect screen pins one confirmed HTTPS origin and requires `capabilities.desktopSessions`. A server without it renders upgrade guidance and no login request is attempted; an unreachable server with a stored session still boots into the offline session. `capabilities.linkPreview` controls the before-save preview: an absent flag means no preview request, and the draft saves as typed.

### Native transport

`desktop_request` sends `{method, path, headers, body}` to the pinned origin and returns the status, selected response headers and body. `desktop_events_open` opens an SSE stream in Rust and forwards its blocks as `desktop-events`. The transport enforces:

- HTTPS only, one bare origin pinned by `desktop_set_api_origin`; the app never opens another host.
- `GET`, `POST`, `PUT`, `PATCH` and `DELETE` only, and only paths that resolve to the pinned origin.
- An allowlist of request headers: `accept`, `authorization`, `content-type`, `idempotency-key`, `if-match`, `if-none-match` and `x-client-origin`.
- No redirects, no cookie jar, a 30 s timeout; the response exposes `content-type`, `etag`, `cache-control` and `location`.

A `401` from a non-auth path rotates the session once and retries. Login, setup, OTP and refresh never trigger a rotation.

### Session and Keychain

| Item | Value |
|---|---|
| Keychain service | `ru.tinyops.turboist.desktop.session` |
| Token account | `token\|<origin>\|<userId>`, value `{refresh, user_id, username}` |
| Active marker | `active\|<origin>`, value the user id |
| Access token | Rust process memory only |

Rust holds the access token and attaches it to `desktop_request`; it is never returned to a webview. The rotating refresh token stays in the Keychain, so no window can start a second rotation. A refresh runs once behind a single-flight gate; a rejected refresh deletes the token and emits `desktop-session` with `expired`. Changing the origin stops the event owner and resets the in-memory session.

### Events and replay

One Rust task owns the SSE stream for the whole app. It performs the ticket handshake and reconnects with the browser rules (capped backoff, a stream counts as healthy after 10 s, liveness timeout 70 s), survives the main window being closed, and broadcasts `desktop-events` to every window. The stream is bound to no client origin, so every window sees every scope; local self-refresh still runs in the window that made a change.

Replay is owned through `meta.replayOwner` in the account database: a 15 s lease, renewed on every drain, checked atomically and retried on a 10 s tick while work is pending. Only the lease holder drains, and the stored idempotency key protects a takeover from sending a task twice.

### Offline database

The desktop shell selects one IndexedDB database per instance and user: `turboist-offline::<encodeURIComponent(origin)>::u<userId or none>`. The legacy `turboist-offline` database stays with web and iOS, which still drop it when the server URL changes. Switching account opens another database and never migrates or deletes the previous queue; `turboist.offline.contexts` in localStorage keeps counts only. Confirmed logout clears only the active account database.

### Quick Add panel

The shell creates a second window, `quick-add`, at startup. It is hidden, has no decorations and stays over other apps, and it loads the `/quick-add-panel` route of the same SPA. Closing the main window hides it instead of destroying it, so the global shortcut keeps working; the Dock icon shows the main window again. The panel hides on Esc and the draft stays in the window until it is submitted.

- **Placement.** Every open recenters the panel in the work area of the screen holding the pointer. The configured startup position is only a fallback, so a screen that was reconfigured, added or removed after launch cannot leave the panel off-center.
- **Shortcuts.** Two global shortcuts are registered in Rust: `CommandOrControl+Shift+Space` opens the panel, and `CommandOrControl+Alt+Shift+Space` opens it with one explicit clipboard paste. Settings live in `shortcuts.json` under the app config directory, are read at startup and can be replaced through a command; an invalid or occupied combination is reported in the shortcut status and leaves the other action registered. The webview has no shortcut permissions.
- **Clipboard.** `desktop_clipboard_read_text` reads the clipboard once per explicit paste button, paste shortcut or open-with-paste action. Opening alone never reads it. Empty and unreadable payloads leave the panel and the draft untouched; a non-empty payload never replaces a draft without an explicit "Replace draft" choice.
- **Shared capture model.** The panel uses the same `QuickAddDraft` and submission mapping as the main Quick Add, including the Inbox default and explicit project precedence. Drag and drop of text or a link goes through the same explicit apply rules.
- **Destination picker.** The footer opens the panel's own destination picker, never a native select, because the list has to be searchable. The picker covers the whole card (the window is 248 points tall, so an anchored popover would be clipped) and lists the Inbox, up to three recent projects (from recently opened projects and tasks), recent tasks as subtask parents, Today projects and the rest. The search field takes focus on open and filters titles case-insensitively; the arrows move, Enter selects and Esc closes the picker before it reaches the panel's own Esc. Choosing a destination closes the picker and returns the caret to the title.
- **Preview.** A title that is exactly one public `https://` link is previewed through `POST /api/v1/link-preview` after a 600 ms debounce, and only when the server advertises `capabilities.linkPreview`. The reply fills untouched fields while the draft still shows that link, and the source link stays in the description. Saving never waits for it: a timeout, a disabled feature, an old server or an offline state keeps the link as typed, and the post-save link-title worker remains the fallback for a bare link. If the user edited the description before the reply, the source link is appended on its own line at save time instead of overwriting that text.
- **No second owner.** The panel reads `desktop_session_status` instead of restoring or establishing a session, so it never rotates the refresh token and never receives one. It does not start an event stream or a replay timer. A queued submission asks the shared replay engine for one lease-gated drain, and the lease decides which window sends.

### Share handoff

The extension is a sandboxed Swift appex with no network code and no credentials. It writes one versioned envelope into the App Group `<TEAM_ID>.ru.tinyops.turboist.desktop.share` and completes; the shell reads it. The container holds `inbox`, `claims`, `processing`, `delivered` and `rejected` directories. An envelope is linked into `inbox` atomically, claimed with `O_EXCL`, moved to `processing`, and then to `delivered` after the panel persists the draft. A dead claim is recovered on a later run, so delivery is at least once; the envelope id is the deduplication key.

The envelope is `turboist.share-draft` version 1 with `id`, `capturedAt`, `source` and a `draft` of `url`, `title` and `text`; empty fields are omitted. The shell passes `draft` through `normalizeQuickAddSource`, so Share and Quick Add produce the same draft. A malformed or oversized envelope is quarantined and never delivered.

Native pickup runs at startup and on main-window focus; the panel claims at mount and on every open. There is no container watcher, so while the screen is locked or no window can take focus a new share waits for the next panel open or launch. The panel stores an accepted share in `localStorage` before acknowledging it, so a quit does not lose the capture and a repeated identifier is ignored.

## UI and localization

`lib/components/` is organised by area (`app/`, `task/`, `project/`, `view/`, `dialog/`, `calendar/`, `settings/`, `label/`, `context/`, `ui/`). `lib/components/ui/` wraps bits-ui primitives; `lib/utils/` holds pure helpers such as task trees, view grouping, markdown rendering, reconciliation and error description. `lib/actions/` contains DOM actions and `lib/context/` the Svelte context keys.

Every user-visible string lives in `frontend/locales/{en,ru}.json`, accessed through `$t('key')` from `lib/i18n.ts` (`svelte-intl-precompile`). English is the source of truth and the fallback; the language comes from the user setting, then the browser, then English.

## Build and tests

```sh
just dev              # Go API + Vite dev server
just build-frontend   # static build into frontend/build, embedded by the Go binary
just test-frontend    # vitest
just lint-frontend    # svelte-check + eslint
```

Unit and component tests live beside the code as `*.test.ts` and are run with Vitest in jsdom. The service worker (`src/service-worker.ts`) only delivers the shell and never touches `/api/*`; the SPA detects a stale deployed build and forces a reload before navigating into chunks it no longer has.
