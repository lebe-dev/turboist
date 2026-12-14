import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import { ApiError } from '$lib/api/errors';
import type { LinkPreviewResponse, Project } from '$lib/api/types';
import { createOfflineBridge, statusStore } from '$lib/offline';
import { openOfflineDB, type OfflineContext } from '$lib/offline/db';
import {
	applyQuickAddMetadata,
	buildQuickAddSubmissions,
	createQuickAddDraft,
	type QuickAddDraft
} from '$lib/utils/quickAddDraft';
import { PREVIEW_DEBOUNCE_MS } from '$lib/utils/linkPreview';
import { submitPanelDraft } from './quickAddPanel';
import { createQuickAddPanel, type PanelSaveResult } from './quickAddPanel.svelte';
import type { ClipboardPayload } from './quickAddPanel';

const LINK = 'https://example.com/blog/post';
const OTHER = 'https://example.org/another';
const INSTANCE = 'https://todo.example.com';
const CONTEXT: OfflineContext = { instance: INSTANCE, userId: 7 };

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

const NO_OPTIONS = { labels: [], projects: [], projectRules: [] };

function previewResponse(url: string, title = 'Page title'): LinkPreviewResponse {
	return { url, title, description: 'Page summary', fallback: false };
}

function deferred<T>(): {
	promise: Promise<T>;
	resolve: (value: T) => void;
	reject: (reason?: unknown) => void;
} {
	let resolve!: (value: T) => void;
	let reject!: (reason?: unknown) => void;
	const promise = new Promise<T>((done, fail) => {
		resolve = done;
		reject = fail;
	});
	return { promise, resolve, reject };
}

interface PanelHarness {
	panel: ReturnType<typeof createQuickAddPanel>;
	save: ReturnType<typeof vi.fn>;
	hide: ReturnType<typeof vi.fn>;
	request: ReturnType<typeof vi.fn>;
}

function panelWith(
	options: {
		request?: (url: string) => Promise<LinkPreviewResponse>;
		enabled?: () => boolean;
		save?: (draft: QuickAddDraft) => Promise<PanelSaveResult>;
		clipboard?: ClipboardPayload;
	} = {}
): PanelHarness {
	const save = vi.fn(options.save ?? (async () => ({ count: 1, queued: false })));
	const hide = vi.fn(async () => {});
	const request = vi.fn(options.request ?? (async (url: string) => previewResponse(url)));
	const panel = createQuickAddPanel({
		readClipboard: async () => options.clipboard ?? { kind: 'empty' },
		save,
		hide,
		preview: {
			request,
			enabled: options.enabled ?? (() => true)
		}
	});
	return { panel, save, hide, request };
}

async function flushPreview(): Promise<void> {
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
	await Promise.resolve();
	await Promise.resolve();
}

describe('quick add preview', () => {
	beforeEach(() => {
		vi.useFakeTimers();
		globalThis.indexedDB = new IDBFactory();
		statusStore.noteOutcome(true);
		statusStore.setPendingOps(0);
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it('fills untouched fields and keeps the source link in the description', async () => {
		const { panel } = panelWith();
		panel.applyText(LINK);
		await flushPreview();
		expect(panel.draft.title).toBe('Page title');
		expect(panel.draft.url).toBe(LINK);
		expect(panel.draft.description).toBe(`Page summary\n\n${LINK}`);
	});

	it('previews a link typed into the title field', async () => {
		const { panel, request } = panelWith();
		panel.setTitle(LINK);
		await flushPreview();
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith(LINK);
		expect(panel.draft.title).toBe('Page title');
		expect(panel.draft.description).toContain(LINK);
	});

	it('keeps an edited description and does not overwrite it with metadata', async () => {
		const pending = deferred<LinkPreviewResponse>();
		const { panel } = panelWith({ request: () => pending.promise });
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		panel.setDescription('My own notes');
		pending.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe('Page title');
		expect(panel.draft.description).toBe('My own notes');
	});

	it('discards a reply after the link was replaced by other text', async () => {
		const pending = deferred<LinkPreviewResponse>();
		const { panel } = panelWith({ request: () => pending.promise });
		panel.applyText(`Read ${LINK}`);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		panel.setTitle('Edited title');
		pending.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe('Edited title');
		expect(panel.draft.description).toBe('Read');
	});

	it('drops the in-flight answer when the link changes and applies the new one', async () => {
		const first = deferred<LinkPreviewResponse>();
		const second = deferred<LinkPreviewResponse>();
		const { panel, request } = panelWith({
			request: (url) => (url === LINK ? first.promise : second.promise)
		});
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		panel.applyText(OTHER, true);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(request).toHaveBeenCalledTimes(2);

		first.resolve(previewResponse(LINK, 'Old page'));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe(OTHER);

		second.resolve(previewResponse(OTHER, 'New page'));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe('New page');
	});

	it.each([
		['timeout', new ApiError('link_preview_timeout', 'timed out', 504)],
		['unavailable', new ApiError('link_preview_unavailable', 'disabled', 503)],
		['network', new ApiError('network_error', 'offline', 0)]
	])('saves the typed link after a preview %s failure', async (_name, error) => {
		const { panel, save, hide } = panelWith({
			request: async () => {
				throw error;
			}
		});
		panel.applyText(LINK);
		await flushPreview();
		expect(panel.draft.title).toBe(LINK);
		expect(panel.draft.description).toBe('');
		expect(panel.notice).toBeNull();

		await panel.submit();
		expect(save).toHaveBeenCalledTimes(1);
		const sent = save.mock.calls[0][0] as QuickAddDraft;
		expect(sent.title).toBe(LINK);
		expect(hide).toHaveBeenCalledTimes(1);
	});

	it('never blocks an immediate submit while the preview is in flight', async () => {
		const pending = deferred<LinkPreviewResponse>();
		const { panel, save, hide } = panelWith({ request: () => pending.promise });
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);

		await panel.submit();
		expect(save).toHaveBeenCalledTimes(1);
		const sent = save.mock.calls[0][0] as QuickAddDraft;
		expect(sent.title).toBe(LINK);
		expect(hide).toHaveBeenCalledTimes(1);

		pending.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe('');
		expect(save).toHaveBeenCalledTimes(1);
	});

	it('makes no request when the capability is absent', async () => {
		const { panel, request } = panelWith({ enabled: () => false });
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 3);
		expect(request).not.toHaveBeenCalled();
		expect(panel.draft.title).toBe(LINK);
	});

	it('starts the preview once the capability is known', async () => {
		let enabled = false;
		const { panel, request } = panelWith({ enabled: () => enabled });
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 2);
		expect(request).not.toHaveBeenCalled();

		enabled = true;
		panel.refreshPreview();
		await flushPreview();
		expect(request).toHaveBeenCalledWith(LINK);
		expect(panel.draft.title).toBe('Page title');
	});

	it('never uploads plain clipboard text for type detection', async () => {
		const { panel, request } = panelWith({
			clipboard: { kind: 'text', text: 'Buy milk and call the dentist' }
		});
		await panel.paste();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 3);
		expect(request).not.toHaveBeenCalled();
		expect(panel.draft.title).toBe('Buy milk and call the dentist');
	});

	it('requests the cleaned link once for a pasted tracking link', async () => {
		const { panel, request } = panelWith();
		panel.applyText(`Look at https://example.com/post?utm_source=news&id=7#top`);
		await flushPreview();
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith('https://example.com/post?id=7#top');
	});

	it('asks for only one preview while a long title is being typed', async () => {
		const { panel, request } = panelWith();
		panel.setTitle('https://exa');
		panel.setTitle('https://example.com/pos');
		panel.setTitle(LINK);
		await flushPreview();
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith(LINK);
	});

	it('keeps the Inbox default when no project rule matches', async () => {
		const { panel, save } = panelWith();
		panel.applyText(LINK);
		await flushPreview();
		await panel.submit();
		const sent = save.mock.calls[0][0] as QuickAddDraft;
		const submissions = buildQuickAddSubmissions(sent, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'github', projectIds: [PROJECT.id], ignoreCase: true }]
		});
		expect(submissions).toHaveLength(1);
		expect(submissions[0].target.projectId).toBeNull();
	});

	it('keeps an explicit Inbox choice and rejected labels after preview', async () => {
		const { panel, save } = panelWith();
		panel.applyText(LINK);
		panel.chooseProject(null);
		await flushPreview();
		await panel.submit();
		const sent = save.mock.calls[0][0] as QuickAddDraft;
		expect(sent.projectId).toBeNull();
		expect(sent.rejectedLabelNames).toEqual([]);
		const submissions = buildQuickAddSubmissions(sent, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'Page', projectIds: [PROJECT.id], ignoreCase: true }]
		});
		expect(submissions[0].target.projectId).toBeNull();
	});

	it('leaves an explicit destination and rejected labels alone', () => {
		const draft: QuickAddDraft = {
			...createQuickAddDraft({ title: LINK }),
			projectId: 5,
			rejectedLabelNames: ['urgent']
		};
		const previewed = applyQuickAddMetadata(draft, { title: 'Page title', description: 'Summary' });
		expect(previewed.projectId).toBe(5);
		expect(previewed.rejectedLabelNames).toEqual(['urgent']);
	});

	it('runs the project rules against the previewed text', () => {
		const draft = { ...createQuickAddDraft({ title: LINK }), url: LINK };
		const previewed = applyQuickAddMetadata(draft, {
			title: 'GitHub pull request',
			description: 'Summary'
		});
		const submissions = buildQuickAddSubmissions(previewed, {
			labels: [],
			projects: [PROJECT],
			projectRules: [{ mask: 'github', projectIds: [PROJECT.id], ignoreCase: true }]
		});
		expect(submissions[0].target.projectId).toBe(PROJECT.id);
	});

	it('submits a bare link as its title when preview is not wired', async () => {
		const save = vi.fn(async (_draft: QuickAddDraft) => ({ count: 1, queued: false }));
		const panel = createQuickAddPanel({
			readClipboard: async () => ({ kind: 'empty' }),
			save,
			hide: async () => {}
		});
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await panel.submit();
		const sent = save.mock.calls[0][0] as QuickAddDraft;
		const submissions = buildQuickAddSubmissions(sent, NO_OPTIONS);
		expect(submissions[0].payload.title).toBe(LINK);
		expect(submissions[0].payload.description).toBeUndefined();
		expect(sent.url).toBe(LINK);
	});

	it('queues an offline submission after the preview request failed', async () => {
		const offline = new ApiClient({
			baseUrl: INSTANCE,
			fetchImpl: async () => {
				throw new TypeError('network down');
			},
			getAccessToken: () => null,
			setAccessToken: () => {},
			onRefreshFailure: () => {},
			offline: createOfflineBridge({ getContext: () => CONTEXT })
		});
		const { panel } = panelWith({
			request: async () => {
				throw new ApiError('network_error', 'offline', 0);
			},
			save: (draft) => submitPanelDraft(offline, draft, NO_OPTIONS)
		});
		panel.applyText(LINK);
		await flushPreview();
		vi.useRealTimers();
		await panel.submit();
		expect(panel.draft.title).toBe('');

		const db = await openOfflineDB(CONTEXT);
		const queue = await db.listOutbox();
		expect(queue).toHaveLength(1);
		expect((queue[0].payload.input as { title: string }).title).toBe(LINK);
		db.close();
	});

	it('tracks previewLoading across debounce, in-flight request, and settlement', async () => {
		const pending = deferred<LinkPreviewResponse>();
		const { panel } = panelWith({ request: () => pending.promise });
		expect(panel.previewLoading).toBe(false);

		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
		expect(panel.previewLoading).toBe(false);

		await vi.advanceTimersByTimeAsync(1);
		expect(panel.previewLoading).toBe(true);

		pending.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.previewLoading).toBe(false);
		expect(panel.draft.title).toBe('Page title');
	});

	it('clears previewLoading when the preview request fails', async () => {
		const pending = deferred<LinkPreviewResponse>();
		const { panel } = panelWith({ request: () => pending.promise });
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(panel.previewLoading).toBe(true);

		pending.reject(new ApiError('link_preview_timeout', 'timed out', 504));
		await vi.advanceTimersByTimeAsync(0);
		expect(panel.previewLoading).toBe(false);
	});

	it('clears previewLoading on cancelPreview, reset, and submit', async () => {
		const first = deferred<LinkPreviewResponse>();
		const second = deferred<LinkPreviewResponse>();
		const third = deferred<LinkPreviewResponse>();
		const queue = [first.promise, second.promise, third.promise];
		const { panel, save } = panelWith({ request: () => queue.shift()! });

		// Cancel (panel hide)
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(panel.previewLoading).toBe(true);
		panel.cancelPreview();
		expect(panel.previewLoading).toBe(false);
		first.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe(LINK);

		// Reset
		panel.applyText(OTHER, true);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(panel.previewLoading).toBe(true);
		panel.reset();
		expect(panel.previewLoading).toBe(false);
		second.resolve(previewResponse(OTHER));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.draft.title).toBe('');

		// Submit while in flight
		panel.applyText(LINK);
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(panel.previewLoading).toBe(true);
		await panel.submit();
		expect(panel.previewLoading).toBe(false);
		expect(save).toHaveBeenCalledTimes(1);
		third.resolve(previewResponse(LINK));
		await Promise.resolve();
		await Promise.resolve();
		expect(panel.previewLoading).toBe(false);
		expect(panel.draft.title).toBe('');
	});
});
