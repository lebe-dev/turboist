import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest';
import {
	recentItemsStore,
	RECENT_ITEMS_MEMORY,
	readRecentItems,
	recentItemsWorkspaceKey,
	taskToRecentEntry,
	visitRecentItemInStorage
} from './recentItems.svelte';

function createStorageMock(): Storage {
	const store = new Map<string, string>();
	return {
		getItem: (k) => store.get(k) ?? null,
		setItem: (k, v) => void store.set(k, String(v)),
		removeItem: (k) => void store.delete(k),
		clear: () => store.clear(),
		key: (i) => [...store.keys()][i] ?? null,
		get length() {
			return store.size;
		}
	} as Storage;
}

describe('recentItemsStore', () => {
	beforeEach(() => {
		vi.stubGlobal('localStorage', createStorageMock());
		recentItemsStore.clear();
	});
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it('keeps tasks and projects in one most-recent-first list', () => {
		recentItemsStore.visit({ kind: 'task', id: 1, title: 'a', labels: [] });
		recentItemsStore.visit({ kind: 'project', id: 1, title: 'p', labels: [] });
		recentItemsStore.visit({ kind: 'task', id: 2, title: 'b', labels: [] });
		expect(recentItemsStore.entries.map((e) => `${e.kind}:${e.id}`)).toEqual([
			'task:2',
			'project:1',
			'task:1'
		]);
	});

	it('moves a revisited entry to the front and refreshes its snapshot', () => {
		recentItemsStore.visit({ kind: 'task', id: 1, title: 'old', labels: [] });
		recentItemsStore.visit({ kind: 'task', id: 2, title: 'b', labels: [] });
		recentItemsStore.visit({ kind: 'task', id: 1, title: 'new', labels: ['x'] });
		expect(recentItemsStore.entries).toHaveLength(2);
		expect(recentItemsStore.entries[0]).toEqual({ kind: 'task', id: 1, title: 'new', labels: ['x'] });
	});

	it('caps the memory', () => {
		for (let i = 1; i <= RECENT_ITEMS_MEMORY + 5; i++) {
			recentItemsStore.visit({ kind: 'task', id: i, title: String(i), labels: [] });
		}
		expect(recentItemsStore.entries).toHaveLength(RECENT_ITEMS_MEMORY);
	});

	it('forgets an entry and persists', () => {
		recentItemsStore.visit({ kind: 'task', id: 1, title: 'a', labels: [] });
		recentItemsStore.visit({ kind: 'project', id: 1, title: 'p', labels: [] });
		recentItemsStore.forget('task', 1);
		expect(recentItemsStore.entries.map((e) => e.kind)).toEqual(['project']);
		expect(JSON.parse(localStorage.getItem('turboist:recentItems')!)).toHaveLength(1);
	});

	it('remembers the project with a task', () => {
		recentItemsStore.visitTask({
			id: 5,
			title: 'Plant tulips',
			labels: [],
			projectId: 7,
			projectTitle: 'Garden'
		});

		expect(recentItemsStore.entries[0]).toEqual({
			kind: 'task',
			id: 5,
			title: 'Plant tulips',
			labels: [],
			projectId: 7,
			projectTitle: 'Garden'
		});
	});

	it('remembers that a task has no project', () => {
		recentItemsStore.visitTask({ id: 5, title: 'Call mom', labels: [], projectId: null });
		expect(recentItemsStore.entries[0].projectId).toBeNull();
	});

	it('keeps the remembered project when the task is visited again without it', () => {
		recentItemsStore.visitTask({ id: 5, title: 'Plant tulips', labels: [], projectId: 7 });
		recentItemsStore.visit({ kind: 'task', id: 5, title: 'Plant tulips v2', labels: [] });

		expect(recentItemsStore.entries[0]).toMatchObject({
			id: 5,
			title: 'Plant tulips v2',
			projectId: 7
		});
	});

	it('loads entries stored before projects were remembered', () => {
		localStorage.setItem(
			'turboist:recentItems',
			JSON.stringify([
				{ kind: 'task', id: 1, title: 'Legacy task', labels: ['work'] },
				{ kind: 'project', id: 2, title: 'Legacy project', labels: [] }
			])
		);

		expect(readRecentItems()).toEqual([
			{ kind: 'task', id: 1, title: 'Legacy task', labels: ['work'] },
			{ kind: 'project', id: 2, title: 'Legacy project', labels: [] }
		]);
	});

	it('drops an entry whose project fields have the wrong shape', () => {
		localStorage.setItem(
			'turboist:recentItems',
			JSON.stringify([
				{ kind: 'task', id: 1, title: 'Broken', labels: [], projectId: 'garden' },
				{ kind: 'task', id: 2, title: 'Fine', labels: [], projectId: 7, projectTitle: 'Garden' }
			])
		);

		expect(readRecentItems().map((e) => e.id)).toEqual([2]);
	});

	it('records a task snapshot and reloads entries persisted from another window', () => {
		const key = recentItemsWorkspaceKey('https://app.example', 9);
		recentItemsStore.useStorageKey(key);
		recentItemsStore.visitTask({
			id: 10,
			title: 'First',
			labels: [{ name: 'work' }],
			projectId: 7
		});

		visitRecentItemInStorage(
			key,
			taskToRecentEntry({ id: 11, title: 'From Quick Add', labels: [] })
		);
		recentItemsStore.reload();

		expect(recentItemsStore.entries.map((e) => `${e.kind}:${e.id}:${e.title}`)).toEqual([
			'task:11:From Quick Add',
			'task:10:First'
		]);
		recentItemsStore.useStorageKey('turboist:recentItems');
	});
});

describe('taskToRecentEntry', () => {
	it('copies the project fields of the task', () => {
		expect(
			taskToRecentEntry({
				id: 5,
				title: 'Plant tulips',
				labels: [{ name: 'garden' }],
				projectId: 7,
				projectTitle: 'Garden'
			})
		).toEqual({
			kind: 'task',
			id: 5,
			title: 'Plant tulips',
			labels: ['garden'],
			projectId: 7,
			projectTitle: 'Garden'
		});
	});

	it('leaves the project fields out when the snapshot does not know them', () => {
		expect(taskToRecentEntry({ id: 5, title: 'Call mom' })).toEqual({
			kind: 'task',
			id: 5,
			title: 'Call mom',
			labels: []
		});
	});
});

it('keeps the desktop visit history separate by server and account', () => {
	vi.stubGlobal('localStorage', createStorageMock());
	const first = recentItemsWorkspaceKey('https://first.example', 1);
	const second = recentItemsWorkspaceKey('https://second.example', 1);
	const otherUser = recentItemsWorkspaceKey('https://first.example', 2);
	try {
		recentItemsStore.useStorageKey(first);
		recentItemsStore.visit({ kind: 'project', id: 1, title: 'First project', labels: [] });
		for (let id = 1; id <= RECENT_ITEMS_MEMORY + 1; id++) {
			recentItemsStore.visit({ kind: 'task', id, title: String(id), labels: [] });
		}
		// A reader in the other window reads persisted history, not the store instance.
		expect(readRecentItems(first).at(-1)?.title).toBe('First project');
		for (const key of [second, otherUser, null]) {
			recentItemsStore.useStorageKey(key);
			expect(recentItemsStore.entries).toEqual([]);
		}
		recentItemsStore.useStorageKey(first);
		expect(recentItemsStore.entries.at(-1)?.title).toBe('First project');
	} finally {
		recentItemsStore.useStorageKey('turboist:recentItems');
		vi.unstubAllGlobals();
	}
});
