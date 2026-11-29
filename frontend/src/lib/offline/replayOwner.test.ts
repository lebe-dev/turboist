import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { openOfflineDB, type OfflineDB } from './db';
import { createReplayEngine, enqueueOp } from './outbox';
import { createReplayLease } from './replayOwner';

const CONTEXT = { instance: 'https://todo.example.com', userId: 1 };

let db: OfflineDB;

beforeEach(async () => {
	globalThis.indexedDB = new IDBFactory();
	db = await openOfflineDB(CONTEXT);
});

describe('replay lease', () => {
	it('lets exactly one owner hold the queue and expires so another can take over', async () => {
		let now = 1_000;
		const a = createReplayLease({ getDb: async () => db, ownerId: 'a', now: () => now, ttlMs: 100 });
		const b = createReplayLease({ getDb: async () => db, ownerId: 'b', now: () => now, ttlMs: 100 });

		expect(await a.acquire()).toBe(true);
		expect(await b.acquire()).toBe(false);
		// The owner renews while it is alive.
		expect(await a.acquire()).toBe(true);

		now = 1_050;
		expect(await b.acquire()).toBe(false);

		// The owner window closed: no renewal, so the lease expires.
		now = 1_101;
		expect(await b.acquire()).toBe(true);
		expect(await a.acquire()).toBe(false);
	});

	it('releases ownership explicitly', async () => {
		const a = createReplayLease({ getDb: async () => db, ownerId: 'a' });
		const b = createReplayLease({ getDb: async () => db, ownerId: 'b' });
		expect(await a.acquire()).toBe(true);
		await a.release();
		expect(await b.acquire()).toBe(true);
	});

	it('drains the outbox once across two windows', async () => {
		await enqueueOp(db, { type: 'task.complete', payload: { taskId: 1 } });
		const fetchMock = vi.fn(async () => ({ id: 1 }));
		const hooks = { setPendingOps: vi.fn(), noteSynced: vi.fn() };

		const leaseA = createReplayLease({ getDb: async () => db, ownerId: 'window-a' });
		const leaseB = createReplayLease({ getDb: async () => db, ownerId: 'window-b' });
		const engine = (lease: ReturnType<typeof createReplayLease>) =>
			createReplayEngine({
				getDb: async () => db,
				getClient: () => ({ fetch: fetchMock }),
				ownsReplay: () => lease.acquire(),
				hooks,
				debounceMs: 5
			});

		const engineA = engine(leaseA);
		const engineB = engine(leaseB);
		await Promise.all([engineA.sync(), engineB.sync()]);

		expect(fetchMock).toHaveBeenCalledTimes(1);
		expect(await db.listOutbox()).toHaveLength(0);
		expect(hooks.setPendingOps).toHaveBeenCalledWith(0);
	});

	it('leaves the queue untouched for a window without the lease', async () => {
		await enqueueOp(db, { type: 'task.complete', payload: { taskId: 1 } });
		const fetchMock = vi.fn(async () => ({ id: 1 }));
		const engine = createReplayEngine({
			getDb: async () => db,
			getClient: () => ({ fetch: fetchMock }),
			ownsReplay: async () => false,
			hooks: { setPendingOps: vi.fn(), noteSynced: vi.fn() }
		});

		await engine.sync();

		expect(fetchMock).not.toHaveBeenCalled();
		expect(await db.listOutbox()).toHaveLength(1);
	});
});
