# Web and iOS offline support

The web app and iOS shell share the offline layer in `frontend/src/lib/offline/`. The native Android client uses a separate [replica and sync engine](android.md).

## Reads

Successful API reads are cached in IndexedDB. When the network is unavailable, the client can show cached responses with their age. A cache warmer loads common views and pinned project boards; other views need a prior online visit. Search can fall back to the cached tasks and projects, so offline results may be incomplete.

## Writes

Only task completion, undoing completion, and creating an Inbox task can be queued offline. The outbox applies those changes locally and replays them in order when the app reconnects. Each operation retains its idempotency key for replay; see [backend idempotency](backend.md#idempotency). Other mutations need a connection.

A task created offline cannot be completed until it syncs. A task known to be blocked cannot be completed offline. Completing a blocker offline does not immediately release its dependents in the cached views.

## Storage and connectivity

If IndexedDB is unavailable, offline caching and queuing are unavailable. Browser storage may be evicted. Outbox replay requires the app to be open or foregrounded; the app does not use Background Sync. The service worker supplies the web shell, while API caching and the outbox run in the shared client code.
