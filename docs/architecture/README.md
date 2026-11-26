# Architecture

This folder holds the architecture of the running system. Feature-level deep dives live beside it in `docs/`; each document starts from the behaviour a user sees and then explains the implementation.

| Document | Covers |
|---|---|
| [backend.md](backend.md) | Go/Fiber process, layers, endpoints, auth and scopes, SSE, idempotency, tasks, relations, Today lock, settings, labels and stats, Inbox processing, link titles, calendar, backup, change log and sync, search, storage, background jobs, observability |
| [frontend.md](frontend.md) | SvelteKit SPA, boot and routing, API client, stores and hooks, realtime coalescing, the offline layer, the iOS shell, UI and localization, build and tests |
| [mobile.md](../mobile.md#the-native-android-client-android-native) | The native Android client: replica, write queue, pull, drain, triggers, screens, release |
| [offline.md](../offline.md) | Offline strategy for the web and iOS bundles: read-through cache, three-op outbox, limitations |

## Feature deep dives

| Document | Covers |
|---|---|
| [task-relations.md](../task-relations.md) | `related` / `blocks`, inherited blockers, cycle rejection, drag-and-drop |
| [today-lock.md](../today-lock.md) | What the Today focus lock refuses, the week exception, exempt projects, the API |
| [inbox-processing.md](../inbox-processing.md) | The optional LLM Inbox processor: prompt, validation, journal, revert, failures |
| [link-titles.md](../link-titles.md) | Naming a task after a pasted link, templates, the renderer fallback, SSRF guards |
| [labels.md](../labels.md) | Label descriptions and the task JSON copy |
| [quick-switcher.md](../quick-switcher.md) | The command palette, recents and shared ranking |
| [troiki-system.md](../troiki-system.md) | The three-bucket daily plan |
| [google-calendar.md](../google-calendar.md) | Read-only Google Calendar: OAuth, sources, cache, re-authorization |
| [passkey.md](../passkey.md) | WebAuthn ceremonies, native association files, troubleshooting |
| [public-mode.md](../public-mode.md) | Hiding private entities on a shared screen |
| [locales.md](../locales.md) | English and Russian locale files |
| [configuration.md](../configuration.md) | Environment variables and `config.yml` |
| [install.md](../install.md), [upgrade.md](../upgrade.md), [deploy-ios.md](../deploy-ios.md) | Deployment and release procedures |
| [API.md](../../API.md) | Cross-cutting API rules; the wire contract is the generated `api/openapi.yaml` |

## Where to start

- A new HTTP endpoint: read `backend.md` (layers, endpoints, idempotency) and add the operation to `internal/httpapi/handlers/openapi.go`.
- A new client screen: read `frontend.md` (routing, API layer, stores and hooks) and the matching section of `mobile.md` if it must also exist on Android.
- A change to a task predicate or shared sort: read the list view contract in `backend.md`; the same dataset pins the web and Android implementations.
- A change to what clients replicate: read the change log and sync contract in `backend.md`; add triggers for a new replicable table in the same migration.
