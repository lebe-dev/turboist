import 'fake-indexeddb/auto';
import { IDBFactory } from 'fake-indexeddb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import { ApiError } from '$lib/api/errors';
import type { LinkPreviewResponse } from '$lib/api/types';
import { createOfflineBridge, statusStore } from '$lib/offline';
import { openOfflineDB, type OfflineContext } from '$lib/offline/db';
import { createQuickAddDraft, type QuickAddDraft } from '$lib/utils/quickAddDraft';
import { PREVIEW_DEBOUNCE_MS } from '$lib/utils/linkPreview';
import { submitPanelDraft } from './quickAddPanel';
import { createQuickAddPanel, type PanelSaveResult } from './quickAddPanel.svelte';
import type { SharedDraftRecord } from './shareInbox';

const LINK = 'https://example.com/article';
const INSTANCE = 'https://todo.example.com';
const CONTEXT: OfflineContext = { instance: INSTANCE, userId: 7 };
const NO_OPTIONS = { labels: [], projects: [], projectRules: [] };

function record(overrides: Partial<SharedDraftRecord> = {}): SharedDraftRecord {
	return {
		id: '123e4567-e89b-42d3-a456-426614174000',
		capturedAt: '2026-11-26T13:00:00.000Z',
		source: 'Safari',
		title: LINK,
		description: '',
		url: LINK,
		...overrides
	};
}

function previewResponse(url: string, title = 'Page title'): LinkPreviewResponse {
	return { url, title, description: 'Page summary', fallback: false };
}

interface PanelHarness {
	panel: ReturnType<typeof createQuickAddPanel>;
	save: ReturnType<typeof vi.fn>;
	hide: ReturnType<typeof vi.fn>;
	request: ReturnType<typeof vi.fn>;
	shares: {
		saved: ReturnType<typeof vi.fn>;
		dismissed: ReturnType<typeof vi.fn>;
		next: ReturnType<typeof vi.fn>;
	};
}

function panelWith(
	options: {
		request?: (url: string) => Promise<LinkPreviewResponse>;
		enabled?: () => boolean;
		save?: (draft: QuickAddDraft) => Promise<PanelSaveResult>;
		next?: () => SharedDraftRecord | null;
	} = {}
): PanelHarness {
	const save = vi.fn(options.save ?? (async () => ({ count: 1, queued: false })));
	const hide = vi.fn(async () => {});
	const request = vi.fn(options.request ?? (async (url: string) => previewResponse(url)));
	const shares = {
		saved: vi.fn(async () => {}),
		dismissed: vi.fn(async () => {}),
		next: vi.fn(options.next ?? (() => null))
	};
	const panel = createQuickAddPanel({
		readClipboard: async () => ({ kind: 'empty' }),
		save,
		hide,
		preview: {
			request,
			enabled: options.enabled ?? (() => true)
		},
		shares
	});
	return { panel, save, hide, request, shares };
}

async function flushPreview(): Promise<void> {
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
	await Promise.resolve();
	await Promise.resolve();
}

describe('quick add Share handoff', () => {
	beforeEach(() => {
		vi.useFakeTimers();
		globalThis.indexedDB = new IDBFactory();
		statusStore.noteOutcome(true);
		statusStore.setPendingOps(0);
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it('fills an empty draft and refreshes the preview once', async () => {
		const { panel, request, save, hide } = panelWith();
		panel.receiveShared(record());
		expect(panel.draft.title).toBe(LINK);
		expect(panel.activeShareId).toBe(record().id);
		await flushPreview();
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith(LINK);
		expect(panel.draft.title).toBe('Page title');
		expect(panel.draft.description).toContain(LINK);
		expect(save).not.toHaveBeenCalled();
		expect(hide).not.toHaveBeenCalled();
	});

	it('fills an empty draft from a text-only share', () => {
		const { panel } = panelWith();
		panel.receiveShared(record({ title: 'Synthetic note', description: '', url: null }));
		expect(panel.draft.title).toBe('Synthetic note');
		expect(panel.draft.url).toBeNull();
	});

	it('previews a link typed into the title field', async () => {
		const { panel, request } = panelWith();
		panel.setTitle(LINK);
		await flushPreview();
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith(LINK);
		expect(panel.draft.title).toBe('Page title');
	});

	it('never replaces an active draft without an explicit choice', () => {
		const { panel, save } = panelWith();
		panel.setTitle('Typed draft');
		panel.receiveShared(record());
		expect(panel.draft.title).toBe('Typed draft');
		expect(panel.notice).toEqual({ kind: 'shareChoice' });
		expect(panel.pendingShare?.id).toBe(record().id);
		expect(panel.activeShareId).toBeNull();
		expect(save).not.toHaveBeenCalled();
	});

	it('replaces the draft only when the shared item is chosen', () => {
		const { panel, shares } = panelWith();
		panel.setTitle('Typed draft');
		panel.receiveShared(record());
		panel.replaceWithShared();
		expect(panel.draft.title).toBe(LINK);
		expect(panel.draft.url).toBe(LINK);
		expect(panel.notice).toBeNull();
		expect(panel.pendingShare).toBeNull();
		expect(panel.activeShareId).toBe(record().id);
		expect(shares.dismissed).not.toHaveBeenCalled();
	});

	it('keeps the active draft when the shared item is declined', () => {
		const { panel, shares } = panelWith();
		panel.setTitle('Typed draft');
		panel.receiveShared(record());
		panel.keepShared();
		expect(panel.draft.title).toBe('Typed draft');
		expect(panel.notice).toBeNull();
		expect(panel.pendingShare).toBeNull();
		expect(shares.dismissed).toHaveBeenCalledWith(record().id);
	});

	it('ignores a repeated share record', () => {
		const { panel } = panelWith();
		panel.receiveShared(record());
		panel.receiveShared(record());
		expect(panel.queuedShareCount).toBe(0);
		expect(panel.draft.title).toBe(LINK);
	});

	it('settles the replaced share when a queued one is chosen', () => {
		const first = record();
		const second = record({
			id: '223e4567-e89b-42d3-a456-426614174002',
			title: 'Queued note',
			description: '',
			url: null
		});
		const { panel, shares } = panelWith();
		panel.receiveShared(first);
		panel.setTitle('Typed draft');
		panel.receiveShared(second);
		expect(panel.pendingShare?.id).toBe(second.id);

		panel.replaceWithShared();
		expect(panel.activeShareId).toBe(second.id);
		expect(panel.draft.title).toBe('Queued note');
		expect(shares.dismissed).toHaveBeenCalledExactlyOnceWith(first.id);
	});

	it('settles a share whose emptied draft is replaced by the next one', () => {
		const first = record({
			id: '223e4567-e89b-42d3-a456-426614174003',
			title: 'First note',
			description: '',
			url: null
		});
		const second = record({
			id: '223e4567-e89b-42d3-a456-426614174004',
			title: 'Second note',
			description: '',
			url: null
		});
		const { panel, shares } = panelWith();
		panel.receiveShared(first);
		panel.setTitle('');
		expect(panel.hasContent).toBe(false);

		panel.receiveShared(second);
		expect(panel.draft.title).toBe('Second note');
		expect(panel.activeShareId).toBe(second.id);
		expect(shares.dismissed).toHaveBeenCalledExactlyOnceWith(first.id);
	});

	it('saves a shared draft once and consumes the record', async () => {
		const next = record({
			id: '223e4567-e89b-42d3-a456-426614174001',
			title: 'Next shared title',
			description: '',
			url: null
		});
		const { panel, save, hide, shares } = panelWith({ next: () => next });
		panel.receiveShared(record());
		await panel.submit();
		expect(save).toHaveBeenCalledTimes(1);
		expect(shares.saved).toHaveBeenCalledWith(record().id);
		expect(shares.saved).not.toHaveBeenCalledWith(next.id);
		expect(hide).toHaveBeenCalledTimes(1);
		expect(panel.draft.title).toBe('Next shared title');
	});

	it('keeps the record and the draft when saving fails', async () => {
		const { panel, shares } = panelWith({
			save: async () => {
				throw new ApiError('offline_unsupported', 'action unavailable offline', 0);
			}
		});
		panel.receiveShared(record());
		await panel.submit();
		expect(shares.saved).not.toHaveBeenCalled();
		expect(panel.draft.title).toBe(LINK);
		expect(panel.activeShareId).toBe(record().id);
		expect(panel.notice).toEqual({ kind: 'error', code: 'offline_unsupported' });
	});

	it('appends the source link once when an edited description lost it', async () => {
		const { panel, save } = panelWith();
		panel.applyText(LINK);
		panel.setDescription('My own notes');
		await panel.submit();
		const saved = save.mock.calls[0][0] as QuickAddDraft;
		expect(saved.description).toBe(`My own notes\n\n${LINK}`);
		expect(saved.title).toBe(LINK);
	});

	it('leaves a description that already contains the link unchanged', async () => {
		const { panel, save } = panelWith();
		panel.applyText(LINK);
		panel.setDescription(`My notes ${LINK}`);
		await panel.submit();
		const saved = save.mock.calls[0][0] as QuickAddDraft;
		expect(saved.description).toBe(`My notes ${LINK}`);
	});

	it('leaves an untouched description unchanged', async () => {
		const { panel, save } = panelWith();
		panel.applyText(LINK);
		await panel.submit();
		const saved = save.mock.calls[0][0] as QuickAddDraft;
		// The bare link stays in the title for the post-save server fallback.
		expect(saved.description).toBe('');
		expect(saved.title).toBe(LINK);
	});

	it('does not duplicate the link when the draft has no link', async () => {
		const { panel, save } = panelWith();
		panel.setTitle('Plain task');
		await panel.submit();
		const saved = save.mock.calls[0][0] as QuickAddDraft;
		expect(saved.description).toBe('');
	});
});

describe('share draft offline submit', () => {
	beforeEach(() => {
		globalThis.indexedDB = new IDBFactory();
		statusStore.noteOutcome(true);
		statusStore.setPendingOps(0);
	});

	it('reports a queued offline share draft once', async () => {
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
		const draft = { ...createQuickAddDraft(), title: LINK, url: LINK };
		const outcome = await submitPanelDraft(offline, draft, NO_OPTIONS);
		expect(outcome).toEqual({ count: 1, queued: true });
		const db = await openOfflineDB(CONTEXT);
		expect(await db.listOutbox()).toHaveLength(1);
		db.close();
	});
});
