import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient } from '../api/client';
import type { Project } from '../api/types';
import { submitPanelDraft } from '../desktop/quickAddPanel';
import { createQuickAddDraft } from '../utils/quickAddDraft';
import { openOfflineDB, type OfflineDB, type OfflineContext } from './db';
import { createOfflineBridge } from './index';
import { createReplayEngine, listQueue, type ReplayClient } from './outbox';

// Destination handling across the offline queue: a Quick Add capture with an
// explicit project (or section) keeps that destination in its payload and is
// replayed to the matching creation endpoint, once. Inbox and undetermined
// destinations still use the Inbox endpoint.

const INSTANCE = 'https://todo.example.com';
const CONTEXT: OfflineContext = { instance: INSTANCE, userId: 7 };
const NOW = '2026-07-15T00:00:00.000Z';
const EMPTY_OPTIONS = { labels: [], projects: [], projectRules: [] };

const PROJECT: Project = {
	id: 5,
	contextId: 1,
	title: 'Work',
	description: '',
	color: 'blue',
	status: 'open',
	projectType: 'generic',
	isPinned: false,
	pinnedAt: null,
	isPrivate: false,
	labels: [],
	troikiCategory: null,
	createdAt: '2026-01-01T00:00:00Z',
	updatedAt: '2026-01-01T00:00:00Z'
};

beforeEach(() => {
	globalThis.indexedDB = new IDBFactory();
});

/** An ApiClient whose transport always fails, so mutations reach the outbox. */
function offlineClient(): ApiClient {
	const offline = createOfflineBridge({ getContext: () => CONTEXT });
	return new ApiClient({
		baseUrl: INSTANCE,
		fetchImpl: async () => {
			throw new TypeError('network down');
		},
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {},
		offline
	});
}

function recordingReplayClient() {
	const calls: { path: string; init?: Parameters<ReplayClient['fetch']>[1] }[] = [];
	const client: ReplayClient = {
		fetch: vi.fn(async (path, init) => {
			calls.push({ path, init });
			return { id: 101, title: 'created', status: 'open' };
		})
	};
	return { client, calls };
}

function engineFor(db: OfflineDB, client: ReplayClient) {
	return createReplayEngine({
		getDb: async () => db,
		getClient: () => client,
		hooks: { setPendingOps: vi.fn(), noteSynced: vi.fn() },
		now: () => NOW,
		debounceMs: 5
	});
}

async function queuedOps(db: OfflineDB) {
	return listQueue(db);
}

describe('offline Quick Add destination', () => {
	let db: OfflineDB;
	afterEach(() => db?.close());

	it('queues an explicit project capture with its destination and replays it there once', async () => {
		const draft = { ...createQuickAddDraft(), title: 'Offline project capture', projectId: 5 };
		const outcome = await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });

		db = await openOfflineDB(CONTEXT);
		const queue = await queuedOps(db);
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createProject');
		expect(queue[0].payload).toMatchObject({
			projectId: 5,
			sectionId: null,
			input: { title: 'Offline project capture' }
		});
		const tmpId = queue[0].payload.tmpId as number;
		expect(tmpId).toBeLessThan(0);

		const { client, calls } = recordingReplayClient();
		const engine = engineFor(db, client);
		await engine.sync();

		expect(calls).toHaveLength(1);
		expect(calls[0].path).toBe('/api/v1/projects/5/tasks');
		expect(calls[0].init).toMatchObject({
			method: 'POST',
			skipOffline: true,
			idempotencyKey: queue[0].idempotencyKey
		});
		expect(calls[0].init?.body).toMatchObject({ title: 'Offline project capture' });
		expect(await queuedOps(db)).toHaveLength(0);
		expect(engine.resolveTmpId(tmpId)).toBe(101);

		// A repeated drain finds nothing left: no second create.
		await engine.sync();
		expect(calls).toHaveLength(1);
	});

	it('replays a section capture to the section endpoint', async () => {
		const draft = {
			...createQuickAddDraft(),
			title: 'Section capture',
			projectId: 5,
			sectionId: 9
		};
		const outcome = await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });

		db = await openOfflineDB(CONTEXT);
		const queue = await queuedOps(db);
		expect(queue).toHaveLength(1);
		expect(queue[0].payload).toMatchObject({ projectId: null, sectionId: 9 });

		const { client, calls } = recordingReplayClient();
		await engineFor(db, client).sync();

		expect(calls).toHaveLength(1);
		expect(calls[0].path).toBe('/api/v1/sections/9/tasks');
		expect(calls[0].init?.body).toMatchObject({ title: 'Section capture' });
	});

	it('keeps an explicit Inbox choice ahead of a matching project rule', async () => {
		const draft = {
			...createQuickAddDraft(),
			title: 'deploy release',
			projectId: null
		};
		const outcome = await submitPanelDraft(offlineClient(), draft, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'deploy', projectIds: [5], ignoreCase: true }]
		});
		expect(outcome).toEqual({ count: 1, queued: true });

		db = await openOfflineDB(CONTEXT);
		const queue = await queuedOps(db);
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createInbox');

		const { client, calls } = recordingReplayClient();
		await engineFor(db, client).sync();
		expect(calls).toHaveLength(1);
		expect(calls[0].path).toBe('/api/v1/inbox/tasks');
	});

	it('sends an undetermined destination to the Inbox', async () => {
		const draft = { ...createQuickAddDraft(), title: 'No destination' };
		const outcome = await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });

		db = await openOfflineDB(CONTEXT);
		const queue = await queuedOps(db);
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createInbox');

		const { client, calls } = recordingReplayClient();
		await engineFor(db, client).sync();
		expect(calls).toHaveLength(1);
		expect(calls[0].path).toBe('/api/v1/inbox/tasks');
	});

	it('does not duplicate a project capture when replay runs twice', async () => {
		const draft = { ...createQuickAddDraft(), title: 'Once only', projectId: 5 };
		await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);

		db = await openOfflineDB(CONTEXT);
		const { client, calls } = recordingReplayClient();
		const engine = engineFor(db, client);
		await Promise.all([engine.sync(), engine.sync()]);
		await engine.sync();

		expect(calls).toHaveLength(1);
		expect(await queuedOps(db)).toHaveLength(0);
	});
});
