import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { openOfflineDB, type OfflineDB } from '../db';
import { createReadCache, type ReadCache } from '../readCache';
import { taskCreateProject } from './taskCreateProject';

const SERVER = 'https://x.example.com';
const NOW = '2026-06-06T00:00:00.000Z';

beforeEach(() => {
	globalThis.indexedDB = new IDBFactory();
});

describe('taskCreateProject.match', () => {
	it('matches POST /projects/:id/tasks and captures the input and project', () => {
		expect(
			taskCreateProject.match('/api/v1/projects/5/tasks', 'POST', { title: 'Ship it' })
		).toEqual({ input: { title: 'Ship it' }, projectId: 5, sectionId: null });
	});

	it('matches POST /sections/:id/tasks and captures the section', () => {
		expect(
			taskCreateProject.match('/api/v1/sections/9/tasks', 'POST', { title: 'Ship it' })
		).toEqual({ input: { title: 'Ship it' }, projectId: null, sectionId: 9 });
	});

	it('ignores other paths and methods', () => {
		expect(taskCreateProject.match('/api/v1/projects/5/tasks', 'GET', undefined)).toBeNull();
		expect(taskCreateProject.match('/api/v1/projects/5', 'POST', {})).toBeNull();
		expect(taskCreateProject.match('/api/v1/inbox/tasks', 'POST', {})).toBeNull();
		expect(taskCreateProject.match('/api/v1/tasks/5/complete', 'POST', {})).toBeNull();
	});
});

describe('taskCreateProject.buildRequest', () => {
	it('replays a project creation to the project endpoint', () => {
		expect(
			taskCreateProject.buildRequest({
				input: { title: 'x' },
				projectId: 5,
				sectionId: null,
				tmpId: -1
			})
		).toEqual({ path: '/api/v1/projects/5/tasks', method: 'POST', body: { title: 'x' } });
	});

	it('replays a section creation to the section endpoint', () => {
		expect(
			taskCreateProject.buildRequest({
				input: { title: 'x' },
				projectId: null,
				sectionId: 9,
				tmpId: -1
			})
		).toEqual({ path: '/api/v1/sections/9/tasks', method: 'POST', body: { title: 'x' } });
	});
});

describe('taskCreateProject.synthesizeResponse', () => {
	let db: OfflineDB;
	let cache: ReadCache;
	afterEach(() => db?.close());

	it('synthesizes a tmp Task placed in the project', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);

		const res = (await taskCreateProject.synthesizeResponse(
			{ input: { title: 'Ship it', priority: 'high' }, projectId: 5, sectionId: null, tmpId: -3 },
			cache,
			() => NOW
		)) as Record<string, unknown>;

		expect(res).toMatchObject({
			id: -3,
			title: 'Ship it',
			priority: 'high',
			projectId: 5,
			sectionId: null,
			contextId: null,
			status: 'open'
		});
	});

	it('takes the context from a cached project bundle', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);
		await cache.put('/api/v1/projects/5/bundle', undefined, {
			project: { id: 5, contextId: 2 },
			sections: { items: [], total: 0, limit: 0, offset: 0 },
			tasks: { items: [], total: 0, limit: 0, offset: 0 }
		});

		const res = (await taskCreateProject.synthesizeResponse(
			{ input: { title: 'x' }, projectId: 5, sectionId: null, tmpId: -1 },
			cache,
			() => NOW
		)) as Record<string, unknown>;

		expect(res).toMatchObject({ projectId: 5, contextId: 2 });
	});

	it('synthesizes a section task with its section and no known project', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);

		const res = (await taskCreateProject.synthesizeResponse(
			{ input: { title: 'x' }, projectId: null, sectionId: 9, tmpId: -2 },
			cache,
			() => NOW
		)) as Record<string, unknown>;

		expect(res).toMatchObject({ id: -2, projectId: null, sectionId: 9 });
	});
});

describe('taskCreateProject.applyToCache', () => {
	let db: OfflineDB;
	let cache: ReadCache;
	afterEach(() => db?.close());

	it('inserts the tmp task into the cached project bundle and task page', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);
		await cache.put('/api/v1/projects/5/bundle', undefined, {
			project: { id: 5, contextId: 2 },
			sections: { items: [], total: 0, limit: 0, offset: 0 },
			tasks: { items: [], total: 0, limit: 50, offset: 0 }
		});
		await cache.put('/api/v1/projects/5/tasks', { limit: 50 }, {
			items: [],
			total: 0,
			limit: 50,
			offset: 0
		});

		await taskCreateProject.applyToCache(
			{ input: { title: 'Ship it' }, projectId: 5, sectionId: null, tmpId: -3 },
			cache,
			() => NOW
		);

		const bundle = (await cache.get('/api/v1/projects/5/bundle'))?.payload as {
			tasks: { items: { id: number; projectId: number }[]; total: number };
		};
		expect(bundle.tasks.total).toBe(1);
		expect(bundle.tasks.items[0]).toMatchObject({ id: -3, title: 'Ship it', projectId: 5 });

		const page = (await cache.get('/api/v1/projects/5/tasks', { limit: 50 }))?.payload as {
			items: { id: number }[];
			total: number;
		};
		expect(page.total).toBe(1);
		expect(page.items[0].id).toBe(-3);
	});

	it('inserts into the cached section task page', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);
		await cache.put('/api/v1/sections/9/tasks', undefined, {
			items: [],
			total: 0,
			limit: 50,
			offset: 0
		});

		await taskCreateProject.applyToCache(
			{ input: { title: 'Section task' }, projectId: null, sectionId: 9, tmpId: -4 },
			cache,
			() => NOW
		);

		const page = (await cache.get('/api/v1/sections/9/tasks'))?.payload as {
			items: { id: number; sectionId: number }[];
			total: number;
		};
		expect(page.total).toBe(1);
		expect(page.items[0]).toMatchObject({ id: -4, sectionId: 9 });
	});

	it('leaves other projects untouched and is idempotent', async () => {
		db = await openOfflineDB(SERVER);
		cache = createReadCache(db);
		await cache.put('/api/v1/projects/5/tasks', undefined, {
			items: [],
			total: 0,
			limit: 50,
			offset: 0
		});
		await cache.put('/api/v1/projects/6/tasks', undefined, {
			items: [],
			total: 0,
			limit: 50,
			offset: 0
		});

		const payload = { input: { title: 'x' }, projectId: 5, sectionId: null, tmpId: -1 };
		await taskCreateProject.applyToCache(payload, cache, () => NOW);
		await taskCreateProject.applyToCache(payload, cache, () => NOW);

		const target = (await cache.get('/api/v1/projects/5/tasks'))?.payload as {
			items: unknown[];
			total: number;
		};
		expect(target.items).toHaveLength(1);
		expect(target.total).toBe(1);

		const other = (await cache.get('/api/v1/projects/6/tasks'))?.payload as {
			items: unknown[];
			total: number;
		};
		expect(other.items).toHaveLength(0);
		expect(other.total).toBe(0);
	});
});
