import { get } from 'svelte/store';
import { t } from '$lib/i18n';
import { toast } from 'svelte-sonner';
import type { OfflineBridge } from '../api/client';
import {
	legacyContext,
	offlineDbName,
	openOfflineDB,
	type FailedOp,
	type OfflineContext,
	type OfflineDB
} from './db';
import {
	createReplayEngine,
	enqueueOp,
	listQueue,
	retryFailedOp,
	type ReplayEngine
} from './outbox';
import { matchOp } from './ops/registry';
import { createReadCache, matchTaskDetailPath, type ReadCache } from './readCache';
import { matchSearchPath, searchFromCache, type SearchFallbackQuery } from './searchFallback';
import { statusStore } from './status.svelte';
import {
	forgetContext,
	otherContextsWithPending,
	rememberContextCounts
} from './contextRegistry';
import { createReplayLease } from './replayOwner';

export { statusStore, createStatusStore } from './status.svelte';
export type { QueuedOp, FailedOp } from './db';
export { offlineDbName } from './db';
export type { OfflineContext } from './db';
export { offlineContextKey } from './contextRegistry';
export { createReplayLease, REPLAY_LEASE_TTL_MS } from './replayOwner';
export {
	cacheWarmer,
	createCacheWarmer,
	warmTargets,
	WARM_DEBOUNCE_MS,
	type CacheWarmer,
	type CacheWarmerOptions
} from './warmCache';

export interface OfflineBridgeOptions {
	/** Server URL used to namespace the legacy web/iOS IndexedDB. */
	serverUrl?: string;
	/** Fixed context. */
	context?: OfflineContext;
	/**
	 * Resolved on every database access. The desktop shell returns the current
	 * instance and user id, so a login switches to that account's database
	 * without recreating the bridge.
	 */
	getContext?: () => OfflineContext;
}

/**
 * Assemble the concrete `OfflineBridge` around a read-through cache and the
 * outbox. The database is opened lazily for whatever context the caller reports,
 * which is what keeps cache, queue and replay owner isolated per instance and
 * per user on the desktop shell. Without IndexedDB the whole bridge degrades to
 * a pure-online pass-through.
 */
let activeContext: OfflineContext | null = null;

export function createOfflineBridge(options: OfflineBridgeOptions): OfflineBridge {
	const resolveContext = (): OfflineContext =>
		options.getContext?.() ?? options.context ?? legacyContext(options.serverUrl ?? '');

	let active: ActiveContext | null = null;
	let notifiedOtherContexts = false;

	function notifications(context: OfflineContext): void {
		if (context.legacy || notifiedOtherContexts) return;
		const others = otherContextsWithPending(context);
		if (others.length === 0) return;
		notifiedOtherContexts = true;
		const count = others.reduce((sum, entry) => sum + entry.pending + entry.failed, 0);
		toast.info(get(t)('offline.contextPending', { values: { count } }));
	}

	function openFor(context: OfflineContext): ActiveContext {
		const dbPromise = openOfflineDB(context);
		const cachePromise: Promise<ReadCache> = dbPromise.then((db) => createReadCache(db));
		const record: ActiveContext = {
			key: offlineDbName(context),
			context,
			dbPromise,
			cachePromise
		};
		// Retain the handle at module scope so `clearOfflineData` (the confirmed
		// logout wipe) can reach the same database without another open.
		dbHandle = dbPromise;
		activeContext = context;
		void refreshCounters(record);
		notifications(context);
		return record;
	}

	function current(): ActiveContext {
		const context = resolveContext();
		const key = offlineDbName(context);
		if (!active || active.key !== key) active = openFor(context);
		return active;
	}

	// The replay engine shares whichever database is current and only drains
	// while holding the cross-window lease.
	const lease = createReplayLease({ getDb: async () => (await current()).dbPromise });
	replayEngine = createReplayEngine({
		getDb: async () => (await current()).dbPromise,
		ownsReplay: () => lease.acquire(),
		hooks: {
			setPendingOps: (n) => {
				statusStore.setPendingOps(n);
				if (active) remember(active, n, statusStore.failedOps);
			},
			noteSynced: () => statusStore.noteSynced(),
			onFailed: (count) => {
				toast.error(get(t)('offline.replayFailed', { values: { count } }));
				if (active) void refreshCounters(active);
			}
		}
	});

	// Legacy web/iOS keep the historical eager open, so the module-level handle
	// exists as soon as the bridge is assembled. Desktop opens lazily per account.
	if (resolveContext().legacy) void current();

	return {
		isOffline(): boolean {
			return !statusStore.online;
		},
		async cacheGet(path, query) {
			const { cachePromise } = current();
			const cache = await cachePromise;
			const hit =
				(await cache.get(path, query)) ??
				(await taskDetailFallback(cache, path, query)) ??
				(await searchFallback(cache, path, query));
			if (!hit) return null;
			// A cache hit is only ever consulted when live data could not be served
			// (cache-first while offline, or a network-error fallback), so the view
			// is being rendered from stale cache (§4.7).
			statusStore.markStale();
			return { payload: hit.payload, storedAt: hit.storedAt };
		},
		async cachePut(path, query, payload) {
			const { cachePromise } = current();
			const cache = await cachePromise;
			await cache.put(path, query, payload);
			// Fresh data landed -> the view is live again.
			statusStore.clearStale();
		},
		async tryEnqueue(path, method, body, idempotencyKey) {
			const record = current();
			const db = await record.dbPromise;
			// No IndexedDB (private-mode Safari): the queue cannot persist, so an
			// offline mutation is unsupported and the caller answers offline_unsupported.
			if (!db.available) return null;
			const match = matchOp(path, method, body);
			// Not a whitelisted op, or a `blocked` op on a tmp task (id < 0) whose
			// creation is itself still queued - either way, unsupported offline (§4.5).
			if (!match || match.kind !== 'op') return null;

			const { op, payload } = match;
			const cache = await record.cachePromise;
			// Op-specific precondition against the cache (e.g. task.complete refuses a
			// blocked task). Before synthesize/applyToCache so a refusal leaves no trace,
			// and reusing the same null -> `offline_unsupported` answer as a tmp-id block.
			if (op.guard && !(await op.guard(payload, cache))) return null;
			// task.createInbox: mint the stable negative id BEFORE synthesizing, so the
			// tmp task keeps the same id across a restart and is shared with applyToCache.
			if (op.type === 'task.createInbox') {
				payload.tmpId = await db.nextTmpId();
			}
			const response = await op.synthesizeResponse(payload, cache);
			// Patch cached GET responses so the change survives a restart (C4 fills these).
			await op.applyToCache(payload, cache);
			// Persist the op under the SAME idempotency key the failed foreground
			// request already sent, so the replay engine resends it and the backend
			// recognises a lost-response retry instead of re-executing (§6.3).
			await enqueueOp(db, { type: op.type, payload, idempotencyKey });
			// The outbox is the source of truth for the pending count (§4.7).
			const pending = (await listQueue(db)).length;
			statusStore.setPendingOps(pending);
			remember(record, pending, statusStore.failedOps);
			return { response };
		},
		noteRequestOutcome(ok: boolean): void {
			statusStore.noteOutcome(ok);
		}
	};
}

interface ActiveContext {
	key: string;
	context: OfflineContext;
	dbPromise: Promise<OfflineDB>;
	cachePromise: Promise<ReadCache>;
}

function remember(record: ActiveContext, pending: number, failed: number): void {
	if (record.context.legacy) return;
	rememberContextCounts(record.context, pending, failed);
}

/**
 * Last resort for `GET /api/v1/tasks/:id` (the task detail page): the detail GET
 * itself is only cached after the page has been opened online, so a task the user
 * can see in a cached list would otherwise fail to open offline. Rebuild the
 * response from the tasks the cache already holds.
 */
async function taskDetailFallback(
	cache: ReadCache,
	path: string,
	query: unknown
): Promise<{ payload: unknown; storedAt: string } | null> {
	const id = matchTaskDetailPath(path);
	if (id === null) return null;
	const wantsSubtasks = (query as { subtasks?: unknown } | undefined)?.subtasks === 'true';
	return cache.findTaskDetail(id, wantsSubtasks);
}

/**
 * Last resort for `GET /api/v1/search` while offline: the cache only holds the
 * exact queries searched before, so answer any query from every task and project
 * the cache holds (the quick switcher and the search page then work offline).
 */
async function searchFallback(
	cache: ReadCache,
	path: string,
	query: unknown
): Promise<{ payload: unknown; storedAt: string } | null> {
	if (!matchSearchPath(path)) return null;
	const entries = await cache.getAll();
	if (entries.length === 0) return null;
	const payload = searchFromCache(entries, (query ?? {}) as SearchFallbackQuery);
	const storedAt = entries.reduce((max, e) => (e.storedAt > max ? e.storedAt : max), '');
	return { payload, storedAt };
}

/**
 * Push both reactive counters from the database, swallowing failures. Used from
 * fire-and-forget call sites, where an IndexedDB error must stay a warning: it is
 * a stale badge, not something to surface as an unhandled rejection.
 */
async function refreshCounters(record: ActiveContext): Promise<void> {
	try {
		const db = await record.dbPromise;
		const pending = (await db.listOutbox()).length;
		const failed = (await db.listFailed()).length;
		statusStore.setPendingOps(pending);
		statusStore.setFailedOps(failed);
		remember(record, pending, failed);
	} catch (err) {
		console.warn('[offline] failed to read the outbox counters', err);
	}
}

// Singleton replay engine, assembled alongside the bridge (`createOfflineBridge`)
// so it shares the same DB handle. Null until the bridge is built; the trigger
// helpers below are safe no-ops before then.
let replayEngine: ReplayEngine | null = null;

// The shared offline-DB handle, captured when the bridge is assembled so
// `clearOfflineData` can wipe the same database on a confirmed logout.
let dbHandle: Promise<OfflineDB> | null = null;

/**
 * Discard the entire active offline database - read-through cache, outbox and
 * quarantined ops - and reset the pending counter (§4.9). Called by the logout
 * flow ONLY after the user has confirmed discarding any unsent changes. Other
 * account databases are left untouched.
 */
export async function clearOfflineData(): Promise<void> {
	if (!dbHandle) return;
	const db = await dbHandle;
	await db.clearAll();
	statusStore.setPendingOps(0);
	statusStore.setFailedOps(0);
	if (activeContext) forgetContext(activeContext);
}

/**
 * The quarantined ops surfaced in the settings "Unsent changes" recovery UI
 * (§4.7.3). Empty before the bridge is assembled or without IndexedDB.
 */
export async function listFailedOps(): Promise<FailedOp[]> {
	if (!dbHandle) return [];
	const db = await dbHandle;
	return db.listFailed();
}

/**
 * Recover a quarantined op (settings "Retry", §4.7.3): re-enqueue it (attempts
 * reset, idempotency key preserved - see `retryFailedOp`), refresh both reactive
 * counters, then drain the outbox so it is resent immediately.
 */
export async function retryFailed(seq: number): Promise<void> {
	if (!dbHandle) return;
	const db = await dbHandle;
	await retryFailedOp(db, seq);
	statusStore.setPendingOps((await db.listOutbox()).length);
	statusStore.setFailedOps((await db.listFailed()).length);
	void syncReplay();
}

/**
 * Discard a single quarantined op (settings "Remove", §4.7.3) and refresh the
 * failed counter. Only the chosen op is dropped; the queue is untouched.
 */
export async function removeFailed(seq: number): Promise<void> {
	if (!dbHandle) return;
	const db = await dbHandle;
	await db.deleteFailed(seq);
	statusStore.setFailedOps((await db.listFailed()).length);
}

/**
 * Trigger a debounced, single-flight outbox drain (§4.6) - the entry point for
 * automatic sources (`online`, `visibilitychange`, SSE reconnect, app start).
 * The drain runs only while this window holds the cross-window lease.
 */
export function kickReplay(): void {
	replayEngine?.kick();
}

/**
 * Drain the outbox immediately (manual "Sync" / offline-banner retry). Resolves
 * when the pass settles; a no-op resolving promise before the bridge is assembled.
 */
export function syncReplay(): Promise<void> {
	return replayEngine?.sync() ?? Promise.resolve();
}

/**
 * Attach the DOM/lifecycle replay triggers (§4.6): `window 'online'`,
 * `visibilitychange -> visible`, plus an immediate app-start kick to drain a
 * queue left over from a previous offline session. A low-frequency tick lets a
 * window take over after the previous owner closed without waiting for a user
 * event. Returns a disposer; a no-op on the server.
 */
export function wireReplayTriggers(): () => void {
	if (typeof window === 'undefined') return () => {};
	const onOnline = (): void => kickReplay();
	const onVisible = (): void => {
		if (document.visibilityState === 'visible') kickReplay();
	};
	const tick = setInterval(() => {
		if (statusStore.pendingOps > 0 || statusStore.failedOps > 0) kickReplay();
	}, 10_000);
	window.addEventListener('online', onOnline);
	document.addEventListener('visibilitychange', onVisible);
	kickReplay();
	return () => {
		window.removeEventListener('online', onOnline);
		document.removeEventListener('visibilitychange', onVisible);
		clearInterval(tick);
	};
}
