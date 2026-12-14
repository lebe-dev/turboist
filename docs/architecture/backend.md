# Backend Architecture

Go 1.27 service built on Fiber v3 with an embedded SQLite store (`modernc.org/sqlite`, no CGO) and goose-managed migrations. Raw SQL throughout - no ORM. The SvelteKit SPA is embedded into the same binary (`//go:embed all:frontend/build`).

## Process and layers

`cmd/turboist/main.go` is the only entrypoint:

1. Load `.env`, then the environment (`config.LoadEnv`), then `config.yml` (`config.Load`) for timezone, day parts, planning limits and Inbox overflow.
2. Open the SQLite file at `DATA_PATH` (default `data/turboist.db`), enable WAL, and run the goose migrations from `internal/db/migrations`.
3. Build repositories, then services, then handlers. Wiring order matters only for those dependencies; services receive repositories, handlers receive services.
4. Start the background jobs on one cleanup context: session cleanup, idempotency-key pruning, change-log pruning, Inbox-processing journal pruning, the optional Inbox processor and the link-title worker.
5. Mount the routes through `handlers.Mount`, register `/.well-known/` when configured, then the SPA catch-all.
6. Listen on `BIND` and shut down on `SIGINT`/`SIGTERM`, closing the SSE hub and the HTTP server.

Layers:

- `internal/httpapi/` - Fiber adapters, DTOs, middleware and server wiring. Handlers parse and validate input, call one service, and render the DTO. Mutations with invariants never call repositories or write SQL directly.
- `internal/service/` - cross-repository rules: task creation, placement and planning cascades, completion and recurrence, troiki capacity, harpoon, templates, relations, grouping, the Today focus lock, backup/restore, plus the `calendar/`, `inboxproc/`, `linktitle/`, `passkey/`, `totp/` and `events/` packages.
- `internal/repo/` - raw SQL per entity, paging and the shared list-view queries in `views.go`.
- `internal/model/` - entities, enums, templates, user and installation settings.
- `internal/auth/`, `internal/config/`, `internal/crypto/`, `internal/db/`, `internal/logging/`, `internal/obs/` - sessions and tokens, configuration, hashing and encryption, migrations and the `casefold` SQL function, logging, Sentry.

## Runtime configuration

The only process flag is `-config <path>` (default `config.yml`). The bind address, database path, secrets, Sentry and optional integrations come from environment variables; see [Configuration](../configuration.md).

The server runs migrations on every start. The schema is created on first boot: `001_schema.sql` seeds the single `inbox` row (id=1), while the singleton `users` row is created by `POST /auth/setup` and `002_users_sessions.sql` only creates its table. Boot is idempotent - there is no separate migration command.

## Endpoints

| Group | Routes | Auth | Description |
|---|---|---|---|
| System | `GET /healthz`, `GET /version`, `GET /api/config` | none | Liveness, build info, public runtime configuration for the SPA |
| OpenAPI | `GET /api/v1/openapi.json` | API token or JWT | The generated OpenAPI 3.1 document |
| MCP | `POST /api/mcp` | API token or JWT | Opt-in MCP tool catalog over Streamable HTTP (see [MCP](../mcp.md)) |
| Auth | `POST /auth/setup`, `/auth/login`, `/auth/login/otp`, `/auth/passkey/login/{begin,finish}`, `/auth/refresh` | none | Setup, sign-in, TOTP second step, passkey sign-in, token rotation |
| Session | `POST /auth/logout`, `/auth/logout-all`, `/auth/logout-others`, `GET /auth/me`, `/auth/totp/*` | JWT | Session lifecycle, current user, TOTP enrollment |
| Account | `/api/v1/sessions`, `/api/v1/api-tokens`, `/api/v1/passkeys`, `/api/v1/backup`, `/api/v1/restore` | JWT | Device sessions, long-lived API tokens, passkeys, export and restore |
| Events | `POST /api/v1/events/ticket`, `GET /api/v1/events?ticket=` | JWT (ticket) / ticket | SSE invalidation stream |
| Tasks | `/api/v1/tasks/*` | Bearer | CRUD, subtasks, duplicate, decompose, complete/uncomplete/cancel, pin, move, plan, relations, bulk complete/move/priority, group |
| Views | `GET /api/v1/tasks/{today,tomorrow,overdue,week,backlog,pinned,completed}`, `/api/v1/stats/{sidebar,week-summary}`, `GET /api/v1/search` | Bearer | Read models and the quick-switcher search |
| Inbox | `GET /api/v1/inbox`, `POST /api/v1/inbox/tasks`, `/api/v1/inbox/processing/*` | Bearer | Inbox read/capture and the optional language model processing job |
| Projects | `/api/v1/projects/*`, `/api/v1/projects/stats` | Bearer | CRUD, bundle, sections, project tasks, status transitions, pin, troiki bucket, activity stats |
| Contexts | `/api/v1/contexts/*` | Bearer | CRUD and tasks/projects of a context |
| Labels | `/api/v1/labels/*`, `/api/v1/labels/stats` | Bearer | CRUD, usage statistics, tagged tasks/projects |
| Sections | `/api/v1/sections/*` | Bearer | CRUD, section tasks, reorder |
| Templates | `/api/v1/task-templates/*` | Bearer | Template CRUD and instantiation |
| Troiki | `/api/v1/troiki`, `/api/v1/troiki/{start,reset}` | Bearer | Daily plan board |
| Settings | `/api/v1/settings`, `/api/v1/state`, `/api/v1/harpoon/*`, `/api/v1/today/lock`, `/api/v1/week/lock`, `/api/v1/app-settings/*` | Bearer | User preferences, client UI state, jump pair, Today/Week locks, installation rules |
| Calendars | `/api/v1/calendars/*` | Bearer or JWT | Connected calendar accounts, events, Google OAuth flow |
| Sync | `GET /api/v1/sync/{changes,snapshot}` | Bearer | Delta feed and full seed for clients holding a replica |

All `/api/v1/*` data endpoints require `Authorization: Bearer <token>`. The token can be a 15-minute JWT access token or a long-lived API token (generated in Settings → API). API tokens are accepted on every `/api/v1/*` route except `/api/v1/api-tokens/*`, `/api/v1/sessions/*`, `/api/v1/passkeys/*`, `/api/v1/backup` and `/api/v1/restore`, which require a JWT session. Web clients also receive a 30-day refresh token in an HttpOnly cookie scoped to `/auth/refresh`.

The canonical wire reference is the generated [`api/openapi.yaml`](../../api/openapi.yaml), also served at `GET /api/v1/openapi.json`. [API.md](../../API.md) covers only the cross-cutting rules the spec cannot express.

## API tokens and scopes

API tokens are HMAC-SHA256 hashes of a random secret, keyed by `API_TOKEN_SALT`. They carry a scope list made of `resource:action` pairs (`tasks:read`, `projects:write`, `settings:read`, `search:read`, `calendars:read`, `troiki:read`, ...) or the wildcard `*`. A `<resource>:write` scope requires its `<resource>:read` counterpart, and `*` cannot be combined with other scopes. Tokens also carry a mutually exclusive project scope (`all`, `project_type` for `generic`/`software`, or `projects` for an explicit allowlist stored in `api_token_projects` with `ON DELETE CASCADE` fail-closed semantics). Restricted tokens receive SQL-filtered project/task reads, `403` on direct access or writes outside their allowed projects, and `403` on Inbox, Sync, and global Troiki start/reset routes. JWT sessions bypass scope and project-scope checks entirely, which is why the clients are unaffected. Rotating `API_TOKEN_SALT` invalidates every issued token.

## Model Context Protocol (MCP)

`internal/mcpserver` serves the REST operations as MCP tools at `POST /api/mcp` over the Streamable HTTP transport. The endpoint is opt-in: `MountMCP` is called and the catalog is built at startup only when `MCP_ENABLED` is true (default false). `MountMCP` registers the route outside `/api/v1` but behind the same `SetupCheckMiddleware` and `APIAuthMiddleware`, before the SPA catch-all. `cmd/turboist` builds the catalog once from `handlers.Operations()` and passes it to the handler together with the version reported by `initialize`.

- **Catalog.** `BuildCatalog` keeps operations marked `openapi.AuthAPI`, drops the OpenAPI document route, then sorts by path and method. JWT-only operations never become tools. A tool name is a deterministic snake_case rendering of method and path after `/api/v1` (`GET /api/v1/tasks/:id` -> `get_tasks_id`); a malformed or duplicate name fails startup. Path parameters, query parameters and body fields are flattened into one JSON Schema object, PATCH body fields stay nullable so absent/null/value semantics survive, and `PATCH /api/v1/state` is an open object whose keys are the arguments.
- **Per-request server.** `Handler.ServerFor(AuthInfo)` builds an `mcp.Server` for each request so the advertised tool set follows the caller's credential. The transport is stateless (`Stateless: true`, `JSONResponse: true`): no session id, no server-side session, JSON responses, and only POST is served, with GET and DELETE answering `405` after authentication. `/api/mcp` bypasses the compressor next to `/api/v1/events` because compression buffers responses.
- **Scope filtering.** Every catalog tool is registered, so a direct call always reaches the API and gets the ordinary `403`; a receiving middleware narrows only `tools/list` to the tools whose every required scope the caller holds. JWT sessions and `*` tokens pass every scope check. `get_token_permissions` is always listed and callable and reports the auth method, token name, full-access flag (false when project-restricted even with `*`), granted and effective scopes, project scope restriction (`projectScopeMode`, `projectType`, `projectIds`), and the number of visible tools, never token ids, hashes, raw tokens or missing scopes.
- **Dispatch.** A tool handler decodes the flat arguments and calls `Dispatcher.Dispatch`, which builds the target URL and JSON body and runs the request through the same `fasthttp` handler as the public app, forwarding `Authorization` and `X-Request-ID`. Validation, scope checks and `PublishMiddleware` therefore run exactly as over REST, and SSE invalidation needs no separate path. A `2xx` body is returned as the tool text, an empty `2xx` body becomes `{"ok":true}`, and `4xx`/`5xx` set `isError` while preserving the API error envelope.

## Authentication

Single-user app. First request must be `POST /auth/setup` with `{username, password, clientKind}`. Login issues a 15-minute access token and 30-day refresh token. Up to 5 concurrent sessions per client kind (`web|ios|android|cli|desktop`) - older sessions are pruned automatically. The rotating refresh token is single-use: presenting an already rotated one is treated as theft and revokes the chain.

Only `web` sessions receive the refresh token in an HttpOnly cookie; `ios`, `android`, `cli` and `desktop` receive it in the response body and store it themselves. `GET /api/config` advertises `capabilities.desktopSessions` so a desktop client can detect an older server before attempting sign-in. `capabilities.linkPreview` advertises the before-save link metadata endpoint described under [Link titles](#link-titles).

Sign-in endpoints are rate-limited per IP (10 requests per minute) by `auth.IPLimiter`.

Until the singleton user exists, `SetupCheckMiddleware` refuses every `/api/v1` request with `503 setup_required`; `/auth/setup` is mounted outside that group, so the first-run flow stays reachable. The check is latched in memory once the user exists and never re-queries the database.

Optional TOTP 2FA (RFC 6238) with single-use recovery codes. Requires `TOTP_SECRET_KEY` env var.

### Passkeys (WebAuthn)

A second, additional way in - the password stays as the recovery path. Built on
`github.com/go-webauthn/webauthn`; the service lives in `internal/service/passkey`,
the credentials in `webauthn_credentials` (migration `049`).

- **Discoverable credentials.** Registration demands a resident key, so login is
  usernameless: the authenticator returns the user handle (`webauthn_users.handle`,
  a random 32-byte value generated on first enrollment) and the server resolves
  the account from it.
- **One factor covers both.** A passkey assertion never leads to a TOTP step: the
  authenticator holds the key *and* verifies the user, so an extra code would add
  friction without adding a factor.
- **Ceremony state is server-side and single-use.** `begin` stores the challenge
  in an in-memory store keyed by an opaque `ceremonyId` (5-minute TTL) and
  `finish` consumes it - a replay gets `passkey_ceremony_invalid`. In-memory is
  deliberate: single process, worthless data after five minutes, and a restart
  mid-ceremony just means tapping the button again.
- **Counter write-back.** Every successful assertion rewrites the stored
  credential record (signature counter, backup-state flags), which is what makes
  clone detection work.
- **Relying Party from `BASE_URL`.** `WEBAUTHN_RP_ID` / `WEBAUTHN_ORIGINS` override
  it. Credentials are bound to the RP ID - changing it invalidates all of them. A
  Relying Party the library rejects disables the routes entirely (they 404)
  rather than taking the server down.
- **JWT only.** `/api/v1/passkeys/*` sits behind `RequireJWTAuth`: enrolling a
  passkey mints a password-equivalent credential, so an API token must not reach
  it. Up to 20 passkeys per account.
- **Native apps** run the ceremony through platform APIs (iOS: `@capgo/capacitor-passkey`,
  since the WebView's origin is not the server's; Android: Credential Manager); that
  path needs the association files served under `/.well-known/` (`WELL_KNOWN_PATH`) and
  the Android app's `android:apk-key-hash:` origin in `WEBAUTHN_ORIGINS`. See [Android architecture](android.md).

## Real-time invalidation (SSE)

Clients keep their views fresh over a Server-Sent Events stream. EventSource cannot send an `Authorization` header, so a client first `POST`s `/api/v1/events/ticket` (JWT only) to mint a short-lived single-use ticket, then opens `GET /api/v1/events?ticket=...`. Events carry only a coarse `scope` (`tasks`, `projects`, `plan`, `inbox`, …); the client refetches the affected views via the regular REST endpoints. There is no persistence or replay - after a reconnect the client does a one-shot catch-up refetch.

Mutations publish their scopes through `PublishMiddleware` (after a successful `2xx` on a mutating method), fanning out to every active subscriber of that user via the in-memory `events.Hub`.

### Heartbeat and reconnect

An idle stream emits `event: ping` every 25 s (`sseHeartbeatInterval`). It keeps the connection alive behind nginx (default `proxy_read_timeout` is 60 s) *and* doubles as the client's liveness signal - hence a named event rather than a `:` comment, which EventSource never surfaces to JavaScript. A phone that suspends its radio, or a proxy that drops the connection, leaves `EventSource` in `OPEN` with no `error` event ever firing, so the client's watchdog re-handshakes once the heartbeat stops arriving (`LIVENESS_TIMEOUT_MS` in `lib/realtime/events.svelte.ts`). Raising the server interval means raising that timeout with it.

The ticket lives in the stream URL and is single-use, so the browser's own EventSource retry - which reuses that exact URL - can only ever get a `401`. The client therefore never relies on it: it tears the stream down on any error and re-handshakes for a fresh ticket on its own backoff.

### SSE echo suppression

Each browser tab generates a per-tab origin id and:

- sends it on every mutating request via the `X-Client-Origin` header, and
- passes the same origin in the body of `POST /api/v1/events/ticket`, binding it to its stream.

`Hub.Publish` skips any subscriber whose origin matches the mutation's `X-Client-Origin`. The tab that made a change therefore never receives the echo of its own mutation - it already applied the change from the mutation's own response, so re-fetching would only cost a round-trip and cause a visible re-render. Other tabs and devices still receive the event. An empty origin (older clients, server-side) disables suppression. To refresh data it can no longer derive from the echo, the originating client refetches the [`GET /api/v1/stats/sidebar`](../../API.md) bundle once after its own mutation.

Inbound events are coalesced client-side over a 200 ms window before anything is refetched (`lib/realtime/scopeCoalescer.ts`). One remote change usually fans out to several scopes - a bulk move emits `tasks` + `plan` + `inbox` + `projects` - and the shell used to issue one GET per scope handler. The coalesced burst now resolves to a single aggregate request: [`GET /api/v1/config`](../../API.md) when entity lists may have moved, or the smaller `/stats/sidebar` bundle when only counters did. The same `/config` refetch backs the catch-up after an SSE reconnect and after the offline outbox drains, replacing six per-store GETs. It is a conditional request, so an unchanged workspace costs a `304` with no body - which matters on mobile, where every unlock reconnects the stream.

## Idempotency

`IdempotencyMiddleware` (`internal/httpapi/idempotency_middleware.go`) makes mutating `/api/v1/*` requests safe to retry. When a request carries an `Idempotency-Key` header, the middleware reserves the key, runs the handler once, and stores the `2xx` response; a later request with the same key replays the stored response (`X-Idempotent-Replay: true`) without re-running the handler. A concurrent duplicate (the first request still in flight) is rejected with `409 idempotency_in_flight`; non-2xx responses are released so a corrected retry re-runs the handler.

The middleware sits **after** `APIAuthMiddleware` (it needs the resolved user id) and **before** `PublishMiddleware` in the `/api/v1` group, so a replay short-circuits before Publish and never re-emits an SSE invalidation. A nil `IdempotencyRepo` disables it (used in tests). Client-facing behaviour is documented in [API.md → Idempotency](../../API.md).

Keys are persisted in the `idempotency_keys` table (migration `044_idempotency_keys.sql`: `key` PK, `user_id` FK, `method`, `path`, `status`, `response`, `created_at`; `status = 0` marks a reservation still in flight). A background prune runs in `cmd/turboist` - once at startup and then every 12 hours on the shared cleanup context - deleting rows older than 48 hours via `IdempotencyRepo.DeleteOlderThan`.

## Task relations

`task_relations` (migration `046_task_relations.sql`) stores directed edges between two tasks: `source_task_id`, `target_task_id`, `type` (`related` | `blocks`), plus a surrogate `id` so the API can address one edge (`DELETE /api/v1/tasks/:id/relations/:relationId`). Both FKs cascade - tasks are hard-deleted, so a deleted blocker takes its edges with it.

`related` is symmetric and normalised on write (lower id first), which lets the `UNIQUE (source, target, type)` constraint dedupe A↔B added from either side. `blocks` is directed and enforced: `CompleteService.completeAt` refuses a task with any `open` blocker, returning `service.TaskBlockedError` → `409 task_blocked` with the blocker ids in `details`. The guard sits at that one choke point deliberately - single complete, `bulk/complete` and the Troiki board all funnel through it. Blockers are inherited down the subtask tree: `TaskRelationsRepo.OpenBlockerIDs` walks the task's ancestor chain, so a subtask of a blocked parent is refused too (an inherited blocker sitting inside the task's own subtree is dropped - "child blocks parent" must not leave the child waiting for itself). Completed *and cancelled* blockers stop blocking, otherwise cancelling a task would deadlock its dependents forever. A cycle check (recursive CTE over `blocks` edges) rejects a pair that would leave both tasks permanently uncompletable.

Reads are shaped by the "one aggregate" rule: there is no relation listing endpoint. `TaskDTO` always carries `blockedByCount` / `relationCount`, hydrated by one batch query (`TaskRelationsRepo.SummaryByTaskIDs`) in `TaskRepo.Get` and in the single list funnel `listWithBaseArgsOrdered` - `blockedByCount` counts inherited blockers too, so the padlock in the lists agrees with the guard, while `relationCount` stays the task's own relations because those are what the detail page lists - so every list view, `GET /api/v1/config`'s `pinnedTasks` and `/stats/sidebar`'s `pinned` get them without a per-task query. The full relation list is opt-in via `GET /api/v1/tasks/:id?relations=true`, and both mutations answer with the updated task so no follow-up read is needed.

The single read is `GET /api/v1/tasks/:id/relations/blocker-check?candidates=1,2,3`: a write-free dry run of "each candidate blocks :id", answered from the same checks `Add` performs, so the task page's subtask drag-and-drop can show a refusal while the pointer is still over the target. `Add` remains the authority and re-checks everything on write. Candidates are capped (`service.MaxBlockerCandidates`) and the answer keeps the request order.

## Templates and recurrence

`task_templates` (migration `041_task_templates.sql`) stores a reusable root task plus an ordered checklist. The template's name doubles as the title of the created root. Plain CRUD lives in `TemplateRepo`; `TemplateService.Instantiate` is the only service path, because creating from a template must spawn tasks through `TaskService.Create` so placement, troiki priority coercion and auto-labels behave exactly as in a normal create. Instantiation is best-effort, not transactional across tasks: a failed checklist item surfaces the error but leaves the root and already-created siblings in place. The root goes into a project as a top-level task, or, when the request names a parent, under that task with the parent's project, context and section.

Recurrence is advanced on completion, never by a scheduler. `CompleteService.advanceRecurring` reads the RRULE in the configured timezone, anchors it at the current due date when that is still ahead and otherwise at the completion moment, and moves the task to the next occurrence. A finished run of a recurring task is written as a completed row pointing back at the live task, so the history is not empty. A second completion on the same calendar day is a no-op (`HasRecurrenceCompletionOnDay`), an exhausted series closes the task for good, and an unreadable rule returns `recurrence_invalid` without changing the task. The Android client advances the same arithmetic on the device and both sides are pinned by `testdata/recurrence-contract/fixture.json`.

## Today focus lock

`service.TodayLockService` owns the lock. `POST /today/lock` writes `todayLockUntil` (the
next midnight in `cfg.Location`) into the `users.settings` blob with one conditional
`json_set` (`UserRepo.LockTodayUntil`), so a running lock is kept and a concurrent settings
PATCH cannot be the read half of a read-modify-write that drops it; the key rides through
`PATCH /settings` untouched because `settingsPatchReq` does not name it. Living in the
settings blob is what replicates it: the `users` update trigger logs a `user_settings`
upsert and the sync feed carries the new end to native clients.

`Check(before, after)` is the one rule: while the lock runs, an open task due before its
end may only land in a project returned by `TaskRepo.TodayProjectIDs` (open tasks due before
the end, the task itself left out, plus every project marked `today_lock_exempt`); a task
that already stood on Today in the same project passes. An open task that is already on the
Week screen - planned for the week, or dated a later day of the current Monday-to-Monday
week - also passes, whatever its project: the exception belongs to the task, and taking it
into Today is what puts its project into the day. It is asked by `TaskService.Create` (so
subtasks, duplicates, splits, groups and templates), `MoveService.Move`,
`CompleteService.Uncomplete`, the task PATCH handler and the inbox processor (which drops a
refused due date instead of failing). Recurrence advance is not checked. A refusal is
`service.TodayLockedError` -> `409 today_locked`; the central error handler also maps one
that a handler wrapped as an internal error, so a new caller cannot turn it into a `500`.
Sentry classifies through that same mapping, so a refusal never reaches it as a server
failure either. The lock endpoint publishes the `settings` SSE scope.

The exemption is `projects.today_lock_exempt` (migration `055_projects_today_lock_exempt.sql`),
set through `PATCH /api/v1/projects/:id` as `todayLockExempt`. It is for the projects whose
work appears spontaneously - a household project, say - and lets them take work for today
even though they have no open task there yet. The existing project change-log trigger covers
the column, so replicas learn the flag with the ordinary project upsert.

`CheckCompletion(t)` is the second half of the same rule, asked by
`CompleteService.completeAt` before it commits (so the single endpoint, the bulk action and
the Troiki board all ask it once): while the lock runs, a task may only be completed when its
project is in `TaskRepo.TodayProjectIDs` - `Check`'s one set, read without leaving the task
out, since an open task due before the end is itself a project's place on Today. That is what
lets the last task of a project be completed; the project closes afterwards, exactly as it
closes to new work. A task with no project is refused, and a task that is already closed is
not asked about at all, so a repeated completion stays idempotent.

## Week focus lock

`service.WeekLockService` owns the weekly lock (`POST /api/v1/week/lock`, `GET /api/v1/week/lock`). It writes `weekLockUntil` (next Monday 00:00 in `cfg.Location`) via `UserRepo.LockWeekUntil`, and `settingsPatchReq` ignores `weekLockUntil` while accepting `weekLockEnabled`. While active, `Check(before, after)` rejects adding tasks to `planState = "week"` and rejects scheduling open tasks of non-allowed projects (or Inbox) before `weekLockUntil`. Allowed projects come from `TaskRepo.WeekProjectIDs` (open tasks with `plan_state = 'week'`) plus projects with `projects.week_lock_exempt = 1` (migration `059_projects_week_lock_exempt.sql`). `CheckCompletion(t)` rejects completing open tasks outside the allowed projects. Every task write and completion path evaluates both `TodayLockService` and `WeekLockService` independently; a refusal returns `service.WeekLockedError` -> `409 week_locked`.

## Project work lock

`service.ProjectLockService` owns per-project irreversible work locks (`POST /api/v1/projects/:id/lock`), stored in `projects.work_locked_until` (migration `060_projects_work_locked_until.sql`, exposed as `workLockedUntil` on `ProjectDTO`, backup payloads, and sync snapshots). `PATCH /api/v1/projects/:id` ignores `workLockedUntil`. `Lock` validates that the project is `open`, normalizes the requested unlock date to 00:00 in `cfg.Location` (stored in UTC), enforces `now < until <= startOfDay(now + 1 month)`, and rejects shortening an active lock while allowing extensions within the one-month cap. While active, `Check(before, after)` rejects any `dueAt != nil` unless the open task already belongs to the same project with an unchanged `dueAt`, rejects setting `planState = "week"`, and `CheckCompletion(t)` rejects completing any open task in the project. `ProjectLockService` runs alongside `TodayLockService` and `WeekLockService` on task create, update, move, reopen, plan state, completion, bulk handlers, and `inboxproc` (which strips proposed due dates when filing into a locked project), taking precedence over `todayLockExempt` and `weekLockExempt`. Refusals return `service.ProjectLockedError` -> `409 project_locked` with `{ until, projectId }` details.

## Settings

There are three persisted documents involved in settings, and they are not interchangeable:

- `users.settings` (`model.UserSettings`, migration `011_user_settings.sql`) is per-user preference: locale, public view, Today banner text and its optional day-part gate, calendar and troiki toggles, harpoon, excluded/bug label lists, pin caps, the Today and Week lock ends (`todayLockUntil`, `weekLockUntil`), `weekLockEnabled`, and so on. It is read and written through `GET`/`PATCH /api/v1/settings`; `settingsPatchReq` deliberately does not name `todayLockUntil` or `weekLockUntil`, so only `POST /api/v1/today/lock` and `POST /api/v1/week/lock` can write them. A write to `users` logs a `user_settings` sync entity, and a change to the `state` column logs `user_state` too.
- `users.state` (`GET`/`PATCH /api/v1/state`) is an opaque JSON blob for client UI state such as the active context. `PATCH` merges keys instead of replacing the document, and the current task page reconciles it without clobbering an unacknowledged local write.
- `app_settings` (single row `id=1`, `model.AppSettings`, migration `017_app_settings.sql`) is server-wide: the auto-label and project-suggestion masks, the Inbox-processing prompt and pause flag, and the link-title rules. It is written only through `PUT /api/v1/app-settings/*` (partial updates) and carries `sync_epoch` beside the JSON blob.

`GET /api/v1/config` returns both documents as `settings` and `appSettings`; `configStore.refresh()` deliberately skips them and applies only the server-owned `todayLockUntil` and `weekLockUntil` slices, because both are edited optimistically and an in-flight refresh would otherwise revert a pending PATCH. Pin caps are re-read by `PinService` on every pin; lowering a cap never unpins anything, it only blocks further pins.

## Label descriptions

`labels.description` (migration `053_labels_description.sql`, `TEXT NOT NULL DEFAULT ''`)
is plain text up to 500 characters, trimmed and length-checked in the label handler.
Every label read goes through `repo.labelCols` / `scanLabel` (or the `task_labels` /
`project_labels` hydration queries), so the field rides along wherever a `LabelDTO`
is served - including sync snapshots and change batches, which the existing
`trg_changelog_labels_upd` trigger already covers. See [Labels](../labels.md) for
the user-facing behaviour and the task JSON copy format.

## Label usage stats

`GET /api/v1/labels/stats` powers the Labels page. One `GROUP BY` over
`labels LEFT JOIN task_labels LEFT JOIN tasks` (`LabelRepo.UsageStats`) returns
every label with counters for all three rolling windows - last 7 / 30 / 90 days,
each ending at the end of today in the server timezone - plus the equally long
preceding window for the trend, and the period-independent totals (open,
overdue, all-time tasks, distinct projects, last used).

Deliberately not folded into `GET /api/v1/config`: that aggregate is refetched on
every SSE burst on every device, and this is a heavier scan needed by exactly one
screen. It stays offline-capable regardless - the frontend's read-through cache
write-throughs every `/api/v1/*` GET and serves the stale copy on a network
error, so the page opens offline once it has been visited online.

The tagging timestamp it buckets by is `task_labels.created_at`
(migration `047_task_labels_created_at.sql`, nullable + backfilled from the
task's creation time). `TaskLabelsRepo.SetForTask` is therefore a diff, not a
delete-and-reinsert: surviving rows keep their timestamp, so editing an unrelated
field on a task does not move all of its tagging events into the current week.

## Project activity stats

`GET /api/v1/projects/stats` powers the collapsed activity radar on the
Projects page. `ProjectRepo.ActivityStats` is one `GROUP BY project_id` over
completed tasks (cancelled ones do not count) and returns, per project, how many
tasks were finished in each of the same rolling 7 / 30 / 90-day windows the label
stats use, plus the equally long preceding window for the comparison outline.
Only projects with a completion in the widest window pair are present; the
client joins them to the project list it already holds. The route is registered
before `/projects/:id`, and the page only requests it when the radar is first
expanded. The Android client counts the same windows from its replica instead of
fetching.

## Inbox processing

`internal/service/inboxproc` is an optional background job that files open Inbox tasks into projects
with an OpenAI-compatible chat model (`OpenAIClient`, plain `net/http`). It is configured from the
`INBOX_PROCESSING_*` environment variables (`config.InboxProcessing`) and is off by default. The
`Processor` is constructed either way - the journal, revert and prompt preview work without a key  -
but `Run` is started on the shared cleanup context only when the feature is enabled.

A run (`Processor.runOnce`) is guarded by `sync.Mutex.TryLock`, so a scheduled tick and a manual
`POST /api/v1/inbox/processing/run` never overlap. A scheduled tick first reads
`app_settings.inboxProcessing.paused` and returns when the settings page paused processing; a manual
run skips that check. It asks `InboxProcessingRepo.ListPending` for open
Inbox tasks that need a decision - never looked at, edited since (the fingerprint is sha256 of title
and description), or failed with a due retry - and returns without touching the catalogue or the
provider when there are none, which is what nearly every tick does. Otherwise it loads the catalogue
once (contexts, open projects, labels), renders the saved prompt (`app_settings.inboxProcessing.prompt`,
empty = `DefaultPrompt`) with `text/template` and the fixed output contract appended, and sends one
request per task. The answer is parsed (`ParseDecision` tolerates fences and prose) and validated
against the same catalogue (`Decision.Validate`), so an id the model was never shown can never be
applied.

Applying goes through the services, not SQL: `MoveService.Move` (so the Troiki priority invariant
holds), `TaskLabelsRepo.SetForTask` with the union of current and decided labels, and one
`TaskRepo.Update` that fills priority and due date only where the task has none and sets
`auto_sorted_at`. There is no transaction across those calls - as with the HTTP handlers - and the
task is re-read first: if it left the Inbox or its wording changed during the request, the answer is
dropped. `TaskRepo.Move` clears `auto_sorted_at` on every move, so a manual relocation removes the
marker. Provider-level failures (429, 5xx, network, timeout, rejected key) abort the run without
charging attempts and pause scheduled runs with an exponential backoff capped at 30 minutes;
technical task-level failures back off per task and sleep after five attempts until the task is
edited. An answer that places the task nowhere - `keep`, low confidence, or a project id outside the
catalogue - stamps `tasks.auto_sort_undecided_at` (migration `052`) instead; `ListPending` never
returns such a task, and `TaskRepo.Update` clears the stamp when the title or description actually
changes (a `CASE` over the old row), as does every `TaskRepo.Move`. When `ListPending` is empty the
run returns before `finish`, so it neither loads the catalogue nor counts as a run, and a manual run
is refused with `409 inbox_processing_nothing_pending`.

Because the job has no originating request, `PublishMiddleware` cannot announce its changes: the
processor publishes `tasks`, `inbox` and `plan` on the hub itself (no origin, so every client
refetches) after a run that filed something. `scopesForPath` maps `inbox/processing/run`,
`inbox/processing/preview` and `app-settings/inbox-processing` to no scopes; revert stays under the
`inbox` domain and publishes as any task mutation.

Storage (migration `051_inbox_processing.sql`): `tasks.auto_sorted_at` is covered by the existing
task change-log trigger, so replicas see the marker through the ordinary task upsert.
`inbox_processing_state` (per-task memory for tasks still in the Inbox, `ON DELETE CASCADE`) and
`inbox_processing_log` (the decision journal, `ON DELETE SET NULL` with a copy of the title) are
server-side bookkeeping with **no** change-log triggers and are not part of backups.
`startInboxProcessingPrune` in `cmd/turboist` deletes journal rows older than 90 days and state rows
of tasks that left the Inbox, at startup and daily.

## Link titles

`internal/service/linktitle` renames a task created with a bare public `https://`
URL as its title (see [Link titles](../link-titles.md) for the behaviour). It is
always wired; `app_settings.linkTitles.enabled` decides whether it acts.

`TaskService.Create` calls a `TaskCreatedHook` after every create; the
link-title service is that hook. It checks the title (`DetectURL`), reads the
settings and inserts a row into `link_title_queue` (migration `054`), then wakes
the worker through a buffered channel. The row exists only while the task waits:
the worker deletes it once the task was rewritten, given up on, edited or
deleted (`ON DELETE CASCADE`). Like `inbox_processing_state` it is server-side
bookkeeping without change-log triggers; replicas see the outcome through the
ordinary task upsert. `InboxProcessingRepo.pending` skips queued tasks.

`POST /api/v1/link-preview` (`LinkPreviewHandler`) answers the same question
before a task exists: it validates the URL with `DetectURL`, reads the enabled
settings and the user's locale, and asks a `PageFetcher` for `Page`. It applies
`ResolveTemplate` and `RenderTitle`, returns the page summary and a `fallback`
flag, and writes nothing. Preview is bounded by a 5 s deadline and is wired to
the same `DirectFetcher` as the worker, never to the renderer, so composing a
link does not disclose it to a third-party service. A disabled feature or an
unreadable page answers `503 link_preview_unavailable`; a missed deadline
answers `504 link_preview_timeout`.

The worker (`Service.Run`) makes a pass on start, on every wake-up and when the
earliest `next_attempt_at` falls due (sleeping at most 5 minutes otherwise). A
pass with the feature switched off clears the queue. Each job is checked twice
against the live task - before the fetch and right before the write - and is
dropped when the title is no longer the queued link, so an edit made while the
page loads always wins. Writes go through `TaskRepo.Update` (title +
description); after a pass that changed something the worker publishes `tasks`,
`inbox` and `plan` with no origin, like the Inbox processor.

Fetching is `ChainFetcher{DirectFetcher, Renderer}`. `DirectFetcher` uses its
own `http.Transport` with `Proxy: nil` and a `net.Dialer.Control` hook
(`guardDial`) that refuses any non-public resolved address, so DNS rebinding is
covered; `CheckRedirect` re-validates every hop. It streams the body through
`x/net/html/charset` into an `x/net/html` tokenizer and stops at `</head>`.
`Renderer` (from `LINK_TITLES_RENDERER_URL`) is asked only when the page gave
no title and the failure was not a blocked address. Transient failures (network,
timeout, 429, 5xx - `FetchError.Transient`) are retried with a 1 m / 5 m backoff
up to three attempts; everything else falls back to `host/path` at once.

## Calendar

The external calendar is read-only and deliberately outside the task model: events are fetched from Google Calendar for one requested range and never written to the database. `calendar.Service` holds an in-memory `EventCache` with a TTL (`CALENDAR_CACHE_TTL`, default 10 minutes) so repeated day/week loads do not hit Google on every refetch; the cache is process-local and lost on restart. `POST /api/v1/calendars/google/sync` refreshes the account's calendar list without pre-fetching events.

OAuth credentials are configured per user from Settings, not from environment variables: `calendar_oauth_configs` stores the client id and secret and `calendar_accounts` the tokens, all encrypted at rest with `crypto.TokenCipher` keyed by `JWT_SECRET`. A revoked or expired grant is reported as `409 calendar_reauth_required` from both the events and sync endpoints, and the SPA shows a reconnect banner instead of silently dropping events. Connecting an account is a web-app flow; the Android client only reads events when its replicated `calendarEnabled` preference is on.

## Backup and restore

`BackupService.Export` reads the user-owned tables (contexts, labels, projects, sections, tasks, task labels and project labels, task relations) into a versioned `BackupPayload`, optionally with the two settings documents. The read is sequential rather than one transaction: WAL gives each statement a consistent snapshot, and a backup is best-effort. `GET /api/v1/backup?settings=1` gzips the payload and downloads it.

`POST /api/v1/restore` accepts a plain or gzipped payload up to 64 MiB, preserves ids verbatim, and runs the whole wipe-and-reinsert in one transaction. The wipe clears only user-owned data; the inbox row, the user row, sessions, API tokens and `app_settings` survive unless the payload explicitly carries settings. Foreign-key integrity is checked inside the transaction before commit, so a malformed backup rolls back cleanly instead of leaving half a dataset. Both endpoints require a JWT session: export reveals the whole dataset and restore is destructive, so a long-lived API token must not reach either.

Restore also calls `repo.ResetSyncHistory` in the same transaction, which bumps `app_settings.sync_epoch` and empties `change_log`: every pre-restore replica cursor is refused instead of resuming onto a replaced dataset.

## Change log

`change_log` (migration `050_change_log.sql`) is an append-only record of every
committed mutation of a replicable entity: `seq` (an `AUTOINCREMENT` cursor),
`entity`, `entity_id`, `op` (`upsert` | `delete`) and `changed_at`. A client
holding a full local copy of the data reads it forward from the last `seq` it
saw and learns what changed - deletions included, since the entity tables keep
their hard deletes and a `delete` row is the only tombstone there is.

The rows are written by SQLite `AFTER INSERT/UPDATE/DELETE` triggers, not by Go
code. Rows change through paths no single caller names: service cascades
(`CascadeBacklogToDescendants` rewrites a whole subtask subtree in one bulk
statement), group and bulk endpoints, and foreign-key cascades that fire with no
Go code involved at all. As triggers, logging is a property of the schema - a row
cannot change without being logged, today or through a write path added later.
**Adding a table therefore means deciding whether it is replicable, and if so
creating its three triggers in the same migration.**

The log stores pointers, never payloads: readers join back to the live tables for
the current state. That makes a redundant row (an `updated_at` bump that changed
nothing user-visible) cost one refetch and nothing else, and multiple rows per
entity are expected - readers dedupe by `(entity, entity_id)` keeping the highest
`seq`. `AUTOINCREMENT` rather than a bare rowid primary key so that pruning old
rows can never hand a stale cursor a `seq` pointing at a newer change.

Entities are the resources the API already serves, not the tables: `task`,
`project`, `section`, `context`, `label`, `task_relation`, `task_template`,
`user_settings`, `user_state`, `app_settings`. Join and child tables whose
contents the API serves inside their owner's payload have no entity of their own
 -  `task_labels` and `project_labels` log an upsert of the task or project, the
template subtask and label tables log an upsert of the template. Their delete
triggers are guarded by the owner still existing, so a child removed by a cascade
never logs an upsert of the row that is itself on its way out. `users` backs two
resources: any write logs a `user_settings` upsert, and a write touching the
`state` column logs `user_state` as well. Sessions, API tokens, TOTP recovery
codes, the WebAuthn tables, the idempotency replay cache and the calendar tables
are deliberately not logged - none of it belongs on a client replica.

`app_settings.sync_epoch` (default `1`, read and advanced through
`AppSettingsRepo.SyncEpoch` / `BumpSyncEpoch`) invalidates every cursor at once.
It is bumped whenever the history stops describing the data - a restore replaces
the rows wholesale - so a client presenting a cursor stamped with an older epoch
is told to start over instead of silently diverging. The bump touches only its
own column, never the settings blob, and is not itself logged as a settings
change.

### Reading it: the delta feed and the snapshot

Two endpoints serve the log to clients that keep a full local copy of the
workspace (`internal/httpapi/handlers/sync.go`, `sync_snapshot.go` over
`internal/repo/changelog.go`, `sync_snapshot.go`). The wire contract - parameters,
payloads, error bodies, the loop a client runs - is in
[API.md](../../API.md); what follows is why the server side looks the way it
does.

`GET /api/v1/sync/changes` reads one page inside a single read transaction: the
epoch, the log window and every hydrated row come from one snapshot of the
database, so a page can never claim a cursor newer than the rows it carries. The
window is collapsed to one row per `(entity, entity_id)` - the highest `seq`,
the only one whose `op` still describes reality - and the surviving rows are then
hydrated from the live tables through the very loaders the REST endpoints use, so
a task served in a delta is indistinguishable from the same task served by
`GET /api/v1/tasks/:id`. An upsert whose row has since disappeared is rewritten
into a delete rather than dropped: the page must never tell a client to keep a row
the server no longer has. Paging asks for one row more than the limit to decide
`hasMore` without a second count.

`GET /api/v1/sync/snapshot` is the bootstrap the delta loop starts from and the
recovery a client falls back to when the feed refuses to resume. It is
deliberately unpaged: the dataset belongs to one person, and the completed-task
window keeps the only unbounded collection in check. Its cursor is read in the
same transaction as the rows, so a write that lands mid-read either is already
reflected or arrives with the next delta page - the worst case is one row applied
twice, which is free.

The completed-task window is `repo.SyncHistoryWindow` measured back from the
request. Two closures keep the seed referentially whole: the recursive task query
pulls in the ancestors of every kept task however old they are, so an open subtask
never arrives pointing at a parent the client has never seen, and the relation
query serves only edges whose both endpoints are inside the window.

Both endpoints require every read scope (`tasks`, `projects`, `sections`,
`contexts`, `labels`, `templates`, `settings`) rather than one of them: a single
response can carry the whole workspace, and reading it here must not be cheaper
than reading it endpoint by endpoint. JWT sessions bypass scope checks as usual,
so the apps are unaffected.

Nothing is pushed through these endpoints. Client writes go through the existing
mutation endpoints with an `Idempotency-Key`, which keeps every invariant enforced
exactly once, in `internal/service`.

### Retention

The log is trimmed to `repo.SyncHistoryWindow` (90 days) - the same window the
snapshot seeds completed tasks over, so a client is handed exactly the stretch of
history it is allowed to catch up across. `ChangeLogRepo.Prune` runs once at
startup and then daily on the shared cleanup context, alongside the session and
idempotency-key jobs (`cmd/turboist/cleanup.go`).

It deletes a contiguous prefix - every row up to the highest `seq` older than the
cutoff - rather than every row whose `changed_at` is old. The two are the same
log until a clock steps backwards, and only the prefix form keeps the expiry
answer honest: a resuming client is refused purely on `MIN(seq)`, so a hole
punched in the middle of the log would let a cursor below it resume and never
learn about the rows that were removed above. Nothing resets `sqlite_sequence`,
so a pruned-away `seq` is never handed out again, and a cursor sitting on the
last surviving row keeps resuming - routine trimming costs an up-to-date client
nothing.

### Restore

A restore replaces the dataset wholesale, so `repo.ResetSyncHistory` runs inside
the restore's own transaction (`BackupService.Restore`): it bumps the epoch and
then empties the log, in that order, so the rows the restore itself logged - the
wipe and every re-insert - go with the history they belong to instead of reaching
clients as a change-by-change replay. A restore that rolls back leaves both the
data and the log exactly as they were.

The two refusals a client meets are the same two states from the other side: a
cursor carrying a pre-restore epoch, and a cursor older than everything the log
still holds. Either way the remedy is a fresh snapshot.

## Search

`GET /api/v1/search` (`repo.SearchRepo`) matches a substring of a task's or project's
title, of a label name it carries, or of its description. Matching goes through
`casefold(...)`, a deterministic SQL function `internal/db/casefold.go` registers with the
SQLite driver: SQLite's own `LIKE`/`lower()` fold ASCII only, so without it `отп` would
never find `Отпуск`. The pattern is folded in Go the same way (`db.Casefold`). The `q`
filter of the list views uses the same predicate.

Results are ranked by where the words hit - title, then a label, then the description  -
then open before finished, then the shared list sort. The web quick switcher, the offline
fallback in `frontend/src/lib/offline/searchFallback.ts` and the Android replica search
(`SearchDao.switcherTasks`/`switcherProjects`) all rank the same way. See
[../quick-switcher.md](../quick-switcher.md).

## List view contract

The list views in `internal/repo/views.go` are re-implemented as local queries by
the native mobile client, which renders its lists offline instead of asking the
server. Two implementations of the same predicates drift silently, so both sides
are pinned to one shared dataset:

- `testdata/sync-contract/fixture.json` - contexts, projects, sections, labels
  and tasks covering every plan state, due/deadline shape, priority, pin, status,
  troiki category and subtask depth, plus the frozen clock every dated view takes
  its boundaries from. Entities are addressed by stable string keys, never by
  database ids, because each implementation assigns its own. Each task carries a
  `notes` field naming the invariant it exercises, and a distinct `createdAt`
  (completed tasks a distinct `completedAt`) so the shared sort is a total order.
- `testdata/sync-contract/golden/*.json` - the expected ordered task keys and
  count per view.
- `internal/repo/view_contract_test.go` - replays the fixture through the
  repositories, renders every view and diffs against the goldens. The mobile
  client renders the same fixture through its own queries and diffs the same
  files.

Changing a view predicate or the shared task sort turns this test red on purpose.
Rewrite the goldens with `go test ./internal/repo -run TestViewContract -update`
and read the diff: every changed line is a behaviour change the mobile client has
to follow. Never edit the fixture just to make a golden agree with new code.

## Storage and migrations

All data lives in the SQLite file at `DATA_PATH`. WAL mode is enabled - back up `*.db`, `*.db-wal` and `*.db-shm` together, or use `VACUUM INTO` for a single-file snapshot.

Migrations are goose `.sql` files (plus the one-off Go migration `045_drop_federation_leftovers.go`) in `internal/db/migrations`. Numbering is global and files are never renumbered: `001`-`023`, then `041` onwards after the abandoned federation branch was removed, with `056_relog_app_settings.sql` as the latest. The next free number is `057`. A new table also needs a decision about replication: if it is replicable, its three change-log triggers belong in the same migration.

## Background jobs

The cleanup context in `cmd/turboist/main.go` owns every periodic task, and graceful shutdown cancels it first:

- session cleanup (`auth.StartSessionCleanup`);
- idempotency-key pruning every 12 hours, keeping 48 hours (`startIdempotencyCleanup`);
- change-log pruning daily to `repo.SyncHistoryWindow` (`startChangeLogPrune`);
- Inbox-processing journal pruning daily (`startInboxProcessingPrune`);
- the optional Inbox processor (`Processor.Run`) and the always-wired link-title worker (`linktitle.Service.Run`), each started only when its feature is configured/on.

## Observability

Logging is `slog` JSON to stdout, level from `LOG_LEVEL`. `RequestIDMiddleware` puts a request-scoped logger into the context, so handlers, services and repositories share one request id; `logging.LogClose` reports deferred `Close` failures at warn. Levels are intentional: debug carries handler entry/exit, bind values and decision branches, info carries successful mutations and auth events, warn carries business refusals and recoverable failures, error carries unexpected failures.

Sentry is opt-in through `SENTRY_DSN`. When it is set, `SentryMiddleware` reports recovered panics and requests answered with `400` or a `5xx`, classified through the same `resolveAppError` the error handler uses, so a business refusal rendered as `401`/`403`/`404`/`409`/`429` is never reported as a server failure. Events are grouped by route pattern, error code and error type, carry the request id and no request body or headers, and are flushed on shutdown. Background jobs and startup failures go through `obs.CaptureError`. The browser DSN is served at runtime by `GET /api/config`, so enabling or changing frontend reporting needs no rebuild.

## Development

### Requirements

- Go 1.27+
- `golangci-lint` (for `just lint-backend`)
- `just` task runner

### Commands

```sh
just test-backend   # go test ./...
just lint-backend   # golangci-lint run ./...
just coverage       # writes coverage.out and coverage.html
just build          # builds ./turboist
just openapi        # regenerates api/openapi.yaml from the route table and DTOs
```

Repository tests run against an in-memory SQLite database with migrations applied; HTTP handlers are exercised via Fiber's `app.Test`. A route or DTO change needs a matching entry in `handlers.Operations()` and a regenerated `api/openapi.yaml`; `TestOpenAPIDocument_IsUpToDate` fails while the file is stale.
