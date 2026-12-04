import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import { ApiError } from '$lib/api/errors';
import { createOfflineBridge, statusStore } from '$lib/offline';
import { offlineDbName, openOfflineDB, type OfflineContext } from '$lib/offline/db';
import type { Project } from '$lib/api/types';
import { createQuickAddDraft } from '$lib/utils/quickAddDraft';
import {
	applyClipboardText,
	createPanelSaver,
	hasDraftContent,
	planPaste,
	submitPanelDraft,
	type ClipboardPayload
} from './quickAddPanel';
import { createQuickAddPanel } from './quickAddPanel.svelte';
import { QUICK_ADD_DRAFT_KEY } from './updater.svelte';

const INSTANCE = 'https://todo.example.com';
const CONTEXT: OfflineContext = { instance: INSTANCE, userId: 7 };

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

function recordingClient(paths: string[]): ApiClient {
	return new ApiClient({
		baseUrl: INSTANCE,
		fetchImpl: async (url) => {
			paths.push(String(url));
			return new Response(JSON.stringify({ id: 9 }), {
				status: 200,
				headers: { 'content-type': 'application/json' }
			});
		},
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {}
	});
}

beforeEach(() => {
	globalThis.indexedDB = new IDBFactory();
	statusStore.noteOutcome(true);
	statusStore.setPendingOps(0);
});

describe('planPaste', () => {
	it('leaves an empty draft alone and reports the reason', () => {
		const draft = createQuickAddDraft();
		expect(planPaste(draft, { kind: 'empty' })).toEqual({ kind: 'empty' });
		expect(planPaste(draft, { kind: 'unsupported' })).toEqual({ kind: 'unsupported' });
	});

	it('fills an empty draft from a plain text clipboard', () => {
		const plan = planPaste(createQuickAddDraft(), { kind: 'text', text: 'Buy milk' });
		expect(plan.kind).toBe('apply');
		if (plan.kind !== 'apply') return;
		expect(plan.draft.title).toBe('Buy milk');
		expect(plan.draft.url).toBeNull();
	});

	it('normalizes a pasted link and strips tracking parameters', () => {
		const plan = planPaste(createQuickAddDraft(), {
			kind: 'text',
			text: 'https://example.com/post?utm_source=newsletter&id=7'
		});
		expect(plan.kind).toBe('apply');
		if (plan.kind !== 'apply') return;
		expect(plan.draft.url).toBe('https://example.com/post?id=7');
		expect(plan.draft.title).toContain('https://example.com/post?id=7');
	});

	it('never overwrites a non-empty draft without an explicit replace', () => {
		const draft = { ...createQuickAddDraft(), title: 'Typed title' };
		expect(planPaste(draft, { kind: 'text', text: 'https://example.com' })).toEqual({
			kind: 'choose',
			text: 'https://example.com'
		});
	});

	it('replaces a draft only when asked to', () => {
		const draft = { ...createQuickAddDraft(), title: 'Typed title' };
		const plan = planPaste(draft, { kind: 'text', text: 'Replacement' }, { replace: true });
		expect(plan.kind).toBe('apply');
		if (plan.kind !== 'apply') return;
		expect(plan.draft.title).toBe('Replacement');
	});

	it('keeps entrypoint fields when applying text', () => {
		const draft = {
			...createQuickAddDraft(),
			projectId: 3,
			labelIds: [1, 2],
			priority: 'high' as const
		};
		const next = applyClipboardText(draft, 'https://example.com/a');
		expect(next.projectId).toBe(3);
		expect(next.labelIds).toEqual([1, 2]);
		expect(next.priority).toBe('high');
	});
});

describe('createQuickAddPanel', () => {
	function panelWith(payload: ClipboardPayload | (() => Promise<ClipboardPayload>)) {
		const readClipboard = vi.fn(typeof payload === 'function' ? payload : async () => payload);
		const save = vi.fn(async () => ({ count: 1, queued: false }));
		const hide = vi.fn(async () => {});
		const panel = createQuickAddPanel({ readClipboard, save, hide });
		return { panel, readClipboard, save, hide };
	}

	it('does not read the clipboard while the panel is idle', () => {
		const { panel, readClipboard } = panelWith({ kind: 'text', text: 'ignored' });
		expect(panel.draft.title).toBe('');
		expect(readClipboard).not.toHaveBeenCalled();
	});

	it('reads the clipboard exactly once per explicit paste', async () => {
		const { panel, readClipboard } = panelWith({ kind: 'text', text: 'From clipboard' });
		await panel.paste();
		expect(readClipboard).toHaveBeenCalledTimes(1);
		expect(panel.draft.title).toBe('From clipboard');
	});

	it('keeps the draft and the panel on an empty clipboard', async () => {
		const { panel, save, hide } = panelWith({ kind: 'empty' });
		panel.setTitle('Keep this');
		await panel.paste();
		expect(panel.draft.title).toBe('Keep this');
		expect(panel.notice).toEqual({ kind: 'empty' });
		expect(hide).not.toHaveBeenCalled();
		expect(save).not.toHaveBeenCalled();
	});

	it('keeps the draft on an unsupported clipboard', async () => {
		const { panel } = panelWith({ kind: 'unsupported' });
		panel.setTitle('Keep this');
		await panel.paste();
		expect(panel.draft.title).toBe('Keep this');
		expect(panel.notice).toEqual({ kind: 'unsupported' });
	});

	it('turns a failed read into an unsupported notice', async () => {
		const { panel } = panelWith(async () => {
			throw new Error('pasteboard unavailable');
		});
		await panel.paste();
		expect(panel.notice).toEqual({ kind: 'unsupported' });
	});

	it('preserves a non-empty draft and offers an explicit replace', async () => {
		const { panel, readClipboard } = panelWith({ kind: 'text', text: 'Clipboard text' });
		panel.setTitle('Draft title');
		await panel.paste();
		expect(readClipboard).toHaveBeenCalledTimes(1);
		expect(panel.draft.title).toBe('Draft title');
		expect(panel.notice).toEqual({ kind: 'choice' });
		expect(panel.pendingText).toBe('Clipboard text');

		panel.replaceWithPending();
		expect(panel.draft.title).toBe('Clipboard text');
		expect(readClipboard).toHaveBeenCalledTimes(1);
		expect(panel.notice).toBeNull();
	});

	it('lets the user keep the draft after a paste offer', async () => {
		const { panel } = panelWith({ kind: 'text', text: 'Clipboard text' });
		panel.setTitle('Draft title');
		await panel.paste();
		panel.keepDraft();
		expect(panel.draft.title).toBe('Draft title');
		expect(panel.pendingText).toBeNull();
		expect(panel.notice).toBeNull();
	});

	it('keeps the draft when the panel is hidden (Esc)', async () => {
		const { panel, hide } = panelWith({ kind: 'text', text: 'Clipboard text' });
		panel.setTitle('Recovered draft');
		await hide();
		expect(panel.draft.title).toBe('Recovered draft');
		expect(hasDraftContent(panel.draft)).toBe(true);
	});

	it('never saves without an explicit submit', async () => {
		const { panel, save } = panelWith({ kind: 'text', text: 'https://example.com' });
		await panel.paste();
		panel.setDescription('notes');
		expect(save).not.toHaveBeenCalled();
		await panel.submit();
		expect(save).toHaveBeenCalledTimes(1);
	});

	it('clears the draft and hides after a successful submit', async () => {
		const { panel, hide } = panelWith({ kind: 'text', text: 'Saved task' });
		await panel.paste();
		await panel.submit();
		expect(panel.draft.title).toBe('');
		expect(hide).toHaveBeenCalledTimes(1);
	});

	it('keeps the draft and reports the code when saving fails', async () => {
		const save = vi.fn(async () => {
			throw new ApiError('offline_unsupported', 'action unavailable offline', 0);
		});
		const failing = createQuickAddPanel({
			readClipboard: async () => ({ kind: 'text', text: 'Draft to keep' }),
			save,
			hide: async () => {}
		});
		await failing.paste();
		await failing.submit();
		expect(failing.draft.title).toBe('Draft to keep');
		expect(failing.notice).toEqual({ kind: 'error', code: 'offline_unsupported' });
	});

	it('does not submit an empty draft', async () => {
		const { panel, save } = panelWith({ kind: 'empty' });
		await panel.submit();
		expect(save).not.toHaveBeenCalled();
		expect(panel.notice).toEqual({ kind: 'emptyDraft' });
	});

	it('applies dragged text with the same rules as a paste', () => {
		const { panel } = panelWith({ kind: 'empty' });
		panel.applyText('Dropped link https://example.com/x');
		expect(panel.draft.url).toBe('https://example.com/x');
		panel.applyText('second payload');
		expect(panel.notice).toEqual({ kind: 'choice' });
	});
});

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

function onlineClient(id = 42): ApiClient {
	return new ApiClient({
		baseUrl: INSTANCE,
		fetchImpl: async () =>
			new Response(JSON.stringify({ id, title: 'created' }), {
				status: 200,
				headers: { 'content-type': 'application/json' }
			}),
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {}
	});
}

describe('submitPanelDraft', () => {
	it('enqueues an explicit offline submission exactly once', async () => {
		const draft = { ...createQuickAddDraft(), title: 'Offline capture' };
		const outcome = await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });

		const db = await openOfflineDB(CONTEXT);
		const queue = await db.listOutbox();
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createInbox');
		expect((queue[0].payload.input as { title: string }).title).toBe('Offline capture');
		db.close();
	});

	it('does not enqueue an online submission', async () => {
		const draft = { ...createQuickAddDraft(), title: 'Online capture' };
		const outcome = await submitPanelDraft(onlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: false });

		const db = await openOfflineDB(CONTEXT);
		expect(await db.listOutbox()).toHaveLength(0);
		db.close();
	});

	it('queues a recognized link with its explicit project and project labels', async () => {
		const draft = {
			...createQuickAddDraft(),
			title: 'Recognized video',
			description: 'Summary https://www.youtube.com/watch?v=example',
			url: 'https://www.youtube.com/watch?v=example',
			projectId: 5
		};
		const outcome = await submitPanelDraft(offlineClient(), draft, {
			...EMPTY_OPTIONS,
			projects: [
				{
					...PROJECT,
					labels: [
						{
							id: 7,
							name: 'work',
							color: 'blue',
							description: '',
							isFavourite: false,
							isPrivate: false,
							createdAt: PROJECT.createdAt,
							updatedAt: PROJECT.updatedAt
						}
					]
				}
			]
		});
		expect(outcome).toEqual({ count: 1, queued: true });

		const db = await openOfflineDB(CONTEXT);
		const queue = await db.listOutbox();
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createProject');
		expect(queue[0].payload).toMatchObject({
			projectId: 5,
			sectionId: null,
			input: { title: 'Recognized video', labels: ['work'] }
		});
		expect(queue[0].payload.tmpId as number).toBeLessThan(0);
		db.close();
	});

	it('queues an explicit Inbox submission as an inbox create', async () => {
		const draft = { ...createQuickAddDraft(), title: 'Offline inbox capture', projectId: null };
		const outcome = await submitPanelDraft(offlineClient(), draft, EMPTY_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });

		const db = await openOfflineDB(CONTEXT);
		const queue = await db.listOutbox();
		expect(queue).toHaveLength(1);
		expect(queue[0].type).toBe('task.createInbox');
		db.close();
	});

	it('routes a section destination to the section endpoint', async () => {
		const paths: string[] = [];
		const draft = {
			...createQuickAddDraft(),
			title: 'Section capture',
			projectId: 5,
			sectionId: 9
		};
		await submitPanelDraft(recordingClient(paths), draft, EMPTY_OPTIONS);
		expect(paths).toHaveLength(1);
		expect(paths[0]).toContain('/api/v1/sections/9/tasks');
	});

	it('routes an explicit project choice to the project endpoint', async () => {
		const paths: string[] = [];
		const draft = {
			...createQuickAddDraft(),
			title: 'Project capture',
			projectId: 5
		};
		await submitPanelDraft(recordingClient(paths), draft, EMPTY_OPTIONS);
		expect(paths).toHaveLength(1);
		expect(paths[0]).toContain('/api/v1/projects/5/tasks');
	});

	it('applies the first matching project rule when no destination was chosen', async () => {
		const paths: string[] = [];
		const draft = { ...createQuickAddDraft(), title: 'Review github pull request' };
		await submitPanelDraft(recordingClient(paths), draft, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'github', projectIds: [5], ignoreCase: true }]
		});
		expect(paths).toHaveLength(1);
		expect(paths[0]).toContain('/api/v1/projects/5/tasks');
	});

	it('keeps an explicit Inbox choice ahead of a matching rule', async () => {
		const paths: string[] = [];
		const draft = {
			...createQuickAddDraft(),
			title: 'Review github pull request',
			projectId: null
		};
		await submitPanelDraft(recordingClient(paths), draft, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'github', projectIds: [5], ignoreCase: true }]
		});
		expect(paths).toHaveLength(1);
		expect(paths[0]).toContain('/api/v1/inbox/tasks');
	});

	it('asks the shared replay engine for one drain after a queued submission', async () => {
		const onQueued = vi.fn();
		const saver = createPanelSaver({
			getClient: () => offlineClient(),
			getSubmitOptions: () => EMPTY_OPTIONS,
			onQueued
		});
		const result = await saver({ ...createQuickAddDraft(), title: 'Queued once' });
		expect(result.queued).toBe(true);
		expect(onQueued).toHaveBeenCalledTimes(1);
	});

	it('does not kick replay for an online submission', async () => {
		const onQueued = vi.fn();
		const saver = createPanelSaver({
			getClient: () => onlineClient(),
			getSubmitOptions: () => EMPTY_OPTIONS,
			onQueued
		});
		await saver({ ...createQuickAddDraft(), title: 'Online' });
		expect(onQueued).not.toHaveBeenCalled();
	});

	it('uses the shared per-account database name', () => {
		const name = offlineDbName(CONTEXT);
		expect(name).toContain(encodeURIComponent(INSTANCE));
		expect(name).toContain('u7');
		expect(offlineDbName({ ...CONTEXT, userId: 8 })).not.toBe(name);
	});
});

it('submits every title line as a child of the chosen task', async () => {
	const paths: string[] = [];
	const draft = { ...createQuickAddDraft(), title: 'First\nSecond', projectId: 5, parentId: 19 };
	const result = await submitPanelDraft(recordingClient(paths), draft, EMPTY_OPTIONS);
	expect(result).toEqual({ count: 2, queued: false });
	expect(paths.map((path) => new URL(path, INSTANCE).pathname)).toEqual([
		'/api/v1/tasks/19/subtasks',
		'/api/v1/tasks/19/subtasks'
	]);
});

describe('quick-add draft marker', () => {
	function storageMock(): Storage {
		const data = new Map<string, string>();
		return {
			get length() {
				return data.size;
			},
			clear: () => data.clear(),
			getItem: (key: string) => data.get(key) ?? null,
			key: (index: number) => [...data.keys()][index] ?? null,
			removeItem: (key: string) => void data.delete(key),
			setItem: (key: string, value: string) => void data.set(key, value)
		};
	}

	function panelWith(
		save = vi.fn(async () => ({ count: 1, queued: false }))
	): ReturnType<typeof createQuickAddPanel> {
		return createQuickAddPanel({
			readClipboard: async () => ({ kind: 'empty' }),
			save,
			hide: async () => {}
		});
	}

	beforeEach(() => {
		vi.stubGlobal('localStorage', storageMock());
	});

	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it('publishes the marker while the draft has content', async () => {
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBe('1');

		panel.setTitle('   ');
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBeNull();

		panel.setDescription('Draft description');
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBe('1');
	});

	it('clears the marker after a successful save', async () => {
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBe('1');

		await panel.submit();
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBeNull();
	});

	it('clears the marker when the draft is reset', async () => {
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();

		panel.reset();
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBeNull();
	});

	it('keeps the marker when only the panel notice changes', async () => {
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();

		panel.keepDraft();
		await tick();
		expect(localStorage.getItem(QUICK_ADD_DRAFT_KEY)).toBe('1');
	});

	it('works when storage is unavailable', async () => {
		vi.stubGlobal('localStorage', undefined);
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();
		panel.reset();
		await tick();
		expect(panel.draft.title).toBe('');
	});

	it('works when storage throws', async () => {
		vi.stubGlobal('localStorage', {
			getItem: () => {
				throw new Error('storage denied');
			},
			setItem: () => {
				throw new Error('storage denied');
			},
			removeItem: () => {
				throw new Error('storage denied');
			}
		});
		const panel = panelWith();

		panel.setTitle('Draft title');
		await tick();
		expect(() => panel.reset()).not.toThrow();
	});
});
