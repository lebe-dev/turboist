# Web and iOS offline support

The web app, the iOS shell and the desktop shell share the offline layer in `frontend/src/lib/offline/`. The native Android client uses a separate [replica and sync engine](android.md).

## Reads

Successful API reads are cached in IndexedDB. When the network is unavailable, the client can show cached responses with their age. A cache warmer loads common views and pinned project boards; other views need a prior online visit. Search can fall back to the cached tasks and projects, so offline results may be incomplete.

## Writes

Only task completion, undoing completion, creating an Inbox task, and creating a task in a project or section can be queued offline. A project capture keeps its destination and replays to the same creation endpoint. The outbox applies those changes locally and replays them in order when the app reconnects. Each operation retains its idempotency key for replay; see [backend idempotency](backend.md#idempotency). Other mutations need a connection.

A task created offline cannot be completed until it syncs. A task known to be blocked cannot be completed offline. Completing a blocker offline does not immediately release its dependents in the cached views.

## Accounts and replay ownership

The web and iOS clients keep the original single database, which is still dropped when its server URL changes. The desktop shell namespaces the database by instance and user id, so two accounts or two instances never share a cache or a queue. Signing in as another account opens that account's database; the previous queue is kept, not migrated or deleted, and the app reports how many changes are waiting there.

Every window opens the same account database. Outbox replay is guarded by a time-limited lease row in that database, so exactly one window drains the queue at a time and another takes over after the owner closes or stops renewing. Each replayed operation keeps its idempotency key, so a takeover cannot double-send.

## Storage and connectivity

If IndexedDB is unavailable, offline caching and queuing are unavailable. Browser storage may be evicted. Outbox replay requires the app to be open or foregrounded; the app does not use Background Sync. The service worker supplies the web shell, while API caching and the outbox run in the shared client code.
