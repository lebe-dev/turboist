import { ApiError } from '$lib/api/errors';
import type { LinkPreviewResponse } from '$lib/api/types';
import {
	applyQuickAddMetadata,
	createQuickAddDraft,
	withSourceLinkInDescription,
	type QuickAddDraft
} from '$lib/utils/quickAddDraft';
import {
	applyClipboardText,
	hasDraftContent,
	planPaste,
	type ClipboardPayload
} from './quickAddPanel';
import { createLinkPreviewScheduler, requestedPreviewUrl } from '$lib/utils/linkPreview';
import { setQuickAddDraftPending } from './quickAddDraftMarker';
import type { SharedDraftRecord } from './shareInbox';

export type PanelNotice =
	| { kind: 'empty' }
	| { kind: 'unsupported' }
	| { kind: 'choice' }
	| { kind: 'shareChoice' }
	| { kind: 'emptyDraft' }
	| { kind: 'queued' }
	| { kind: 'error'; code: string };

export interface PanelTouched {
	title: boolean;
	description: boolean;
}

export interface PanelSaveResult {
	count: number;
	queued: boolean;
}

/** Preview wiring supplied by the panel window. */
export interface PanelPreviewOptions {
	request: (url: string) => Promise<LinkPreviewResponse>;
	/** Server capability and feature gate; false skips the request entirely. */
	enabled: () => boolean;
	debounceMs?: number;
}

/** Share queue callbacks supplied by the panel window. */
export interface PanelShareOptions {
	/** Remove a record after its draft was saved. */
	saved: (identifier: string) => void | Promise<void>;
	/** Remove a record the user chose not to replace their draft with. */
	dismissed: (identifier: string) => void | Promise<void>;
	/** Next durable share record to show after one is consumed. */
	next: () => SharedDraftRecord | null;
}

export interface QuickAddPanelOptions {
	/** One-shot clipboard read supplied by the shell. */
	readClipboard: () => Promise<ClipboardPayload>;
	save: (draft: QuickAddDraft) => Promise<PanelSaveResult>;
	hide: () => Promise<void> | void;
	/** Metadata preview for a bare eligible link. Absent leaves capture offline-only. */
	preview?: PanelPreviewOptions;
	/** Durable Share queue. Absent disables the Share handoff. */
	shares?: PanelShareOptions;
}

/**
 * State of the compact capture panel.
 *
 * The draft is the only thing that survives an Esc: the window is hidden, not
 * destroyed, so reopening shows the same text. Nothing here reads the clipboard
 * unless `paste` or `applyText` is called explicitly, and nothing submits on its
 * own.
 */
export function createQuickAddPanel(options: QuickAddPanelOptions) {
	let draft = $state<QuickAddDraft>(createQuickAddDraft());
	let notice = $state<PanelNotice | null>(null);
	let pendingText = $state<string | null>(null);
	let busy = $state(false);
	let previewLoading = $state(false);
	let touched = $state<PanelTouched>({ title: false, description: false });
	// Share drafts that arrived while another draft was on screen.
	let shareQueue = $state<SharedDraftRecord[]>([]);
	// The share envelope the visible draft came from, if any.
	let activeShareId = $state<string | null>(null);

	// Hiding the panel keeps the draft in memory, so the main window cannot see
	// it. The shared marker is the only cross-window signal that a restart would
	// discard unsaved text; a root keeps this factory usable without a component.
	$effect.root(() => {
		$effect(() => {
			setQuickAddDraftPending(hasDraftContent(draft));
		});
	});

	/**
	 * Preview fills only untouched fields and only while the draft still shows
	 * the requested link. A bare link in the title is a placeholder, not prose:
	 * typing or pasting it must not stop the page title from replacing it. A
	 * typed link has no `url` field yet, so it is set from the accepted request
	 * to keep the source link in the description.
	 */
	const previewer = options.preview
		? createLinkPreviewScheduler({
				getRequestUrl: () => requestedPreviewUrl(draft),
				apply: (metadata) => {
					const link = requestedPreviewUrl(draft);
					if (!link) return;
					const target = draft.url === link ? draft : { ...draft, url: link };
					const fields = { ...touched, title: false };
					draft = applyQuickAddMetadata(target, metadata, fields);
				},
				request: options.preview.request,
				enabled: options.preview.enabled,
				onLoadingChange: (loading) => {
					previewLoading = loading;
				},
				debounceMs: options.preview.debounceMs
			})
		: null;

	function syncPreview(): void {
		previewer?.sync();
	}

	function cancelPreview(): void {
		previewer?.cancel();
	}

	function reset(): void {
		previewer?.cancel();
		draft = createQuickAddDraft();
		notice = null;
		pendingText = null;
		touched = { title: false, description: false };
		activeShareId = null;
	}

	function settleShare(persist: void | Promise<void>): void {
		Promise.resolve(persist).catch(() => {
			// A failed queue write must not break capture; the record stays
			// pending and is offered again on the next launch.
		});
	}

	function loadShared(record: SharedDraftRecord): void {
		const previous = activeShareId;
		previewer?.cancel();
		draft = {
			...createQuickAddDraft(),
			title: record.title,
			description: record.description,
			url: record.url
		};
		touched = { title: false, description: false };
		pendingText = null;
		notice = null;
		activeShareId = record.id;
		shareQueue = shareQueue.filter((item) => item.id !== record.id);
		// Whatever share was on screen before is settled here: it was either
		// chosen against or its draft had been emptied, and leaving the record
		// pending would offer the same item again later.
		if (previous && previous !== record.id) settleShare(options.shares?.dismissed(previous));
		syncPreview();
	}

	/**
	 * Offer a durable Share draft. The active draft is never replaced without an
	 * explicit choice: the new record is queued and the notice asks the user.
	 */
	function receiveShared(record: SharedDraftRecord): void {
		if (activeShareId === record.id || shareQueue.some((item) => item.id === record.id)) return;
		if (!hasDraftContent(draft)) {
			loadShared(record);
			return;
		}
		shareQueue = [...shareQueue, record];
		notice = { kind: 'shareChoice' };
	}

	/** Replace the visible draft with the oldest queued Share. */
	function replaceWithShared(): void {
		const record = shareQueue[0];
		if (!record) return;
		loadShared(record);
	}

	/** Keep the visible draft and drop the oldest queued Share. */
	function keepShared(): void {
		const record = shareQueue[0];
		if (!record) return;
		shareQueue = shareQueue.slice(1);
		if (shareQueue.length === 0) notice = null;
		settleShare(options.shares?.dismissed(record.id));
	}

	/** Reveal the next durable Share after the previous one was consumed. */
	function loadNextShared(): void {
		const next = shareQueue[0] ?? options.shares?.next() ?? null;
		if (next) loadShared(next);
	}

	function setTitle(value: string): void {
		draft = { ...draft, title: value };
		touched = { ...touched, title: true };
		syncPreview();
	}

	function setDescription(value: string): void {
		draft = { ...draft, description: value };
		touched = { ...touched, description: true };
	}

	/** Explicit destination. null is Inbox; a number is a project. */
	function chooseProject(projectId: number | null | undefined): void {
		draft = { ...draft, projectId, parentId: null, sectionId: null };
	}

	function chooseParent(parentId: number, projectId: number | null): void {
		draft = { ...draft, parentId, projectId, sectionId: null };
	}

	function applyPayload(payload: ClipboardPayload, replace = false): void {
		const plan = planPaste(draft, payload, { replace });
		if (plan.kind === 'empty' || plan.kind === 'unsupported') {
			// The panel stays open and the draft is untouched.
			notice = { kind: plan.kind };
			return;
		}
		if (plan.kind === 'apply') {
			const previous = activeShareId;
			draft = plan.draft;
			touched = { title: false, description: false };
			pendingText = null;
			notice = null;
			activeShareId = null;
			if (previous) settleShare(options.shares?.dismissed(previous));
			syncPreview();
			return;
		}
		pendingText = plan.text;
		notice = { kind: 'choice' };
	}

	function applyText(text: string, replace = false): void {
		applyPayload({ kind: 'text', text }, replace);
	}

	async function paste(): Promise<void> {
		try {
			applyPayload(await options.readClipboard());
		} catch {
			notice = { kind: 'unsupported' };
		}
	}

	/** Apply the preserved clipboard text after an explicit "Replace draft". */
	function replaceWithPending(): void {
		if (pendingText === null) return;
		const previous = activeShareId;
		draft = applyClipboardText(draft, pendingText);
		touched = { title: false, description: false };
		pendingText = null;
		notice = null;
		activeShareId = null;
		if (previous) settleShare(options.shares?.dismissed(previous));
		syncPreview();
	}

	function keepDraft(): void {
		pendingText = null;
		if (notice?.kind === 'choice') notice = null;
	}

	async function submit(): Promise<void> {
		if (busy) return;
		if (!hasDraftContent(draft)) {
			notice = { kind: 'emptyDraft' };
			return;
		}
		// Saving never waits for a preview, and a reply that arrives afterwards
		// must not change the draft that was sent.
		previewer?.cancel();
		busy = true;
		notice = null;
		const savedShareId = activeShareId;
		try {
			// An edited description keeps the user's text; make sure the source
			// link still reaches the payload. An untouched description is left to
			// the preview and the post-save server fallback.
			const outgoing = touched.description ? withSourceLinkInDescription(draft) : draft;
			const result = await options.save(outgoing);
			if (result.count === 0) {
				notice = { kind: 'emptyDraft' };
				return;
			}
			let consumed = true;
			if (savedShareId) {
				try {
					await options.shares?.saved(savedShareId);
				} catch {
					// The record stays pending; do not reveal another share and
					// risk the same draft twice.
					consumed = false;
				}
			}
			reset();
			await options.hide();
			if (consumed) loadNextShared();
		} catch (error) {
			notice = { kind: 'error', code: errorCode(error) };
		} finally {
			busy = false;
		}
	}

	return {
		get draft(): QuickAddDraft {
			return draft;
		},
		get notice(): PanelNotice | null {
			return notice;
		},
		get pendingText(): string | null {
			return pendingText;
		},
		get busy(): boolean {
			return busy;
		},
		get previewLoading(): boolean {
			return previewLoading;
		},
		get touched(): PanelTouched {
			return touched;
		},
		get hasContent(): boolean {
			return hasDraftContent(draft);
		},
		/** Oldest Share draft waiting for the user to choose. */
		get pendingShare(): SharedDraftRecord | null {
			return shareQueue[0] ?? null;
		},
		get queuedShareCount(): number {
			return shareQueue.length;
		},
		get activeShareId(): string | null {
			return activeShareId;
		},
		reset,
		setTitle,
		setDescription,
		chooseProject,
		chooseParent,
		applyText,
		paste,
		replaceWithPending,
		keepDraft,
		receiveShared,
		replaceWithShared,
		keepShared,
		/**
		 * Recheck the current draft, for example once the server capability
		 * arrives or a caller (Share) has just replaced the draft.
		 */
		refreshPreview: syncPreview,
		cancelPreview,
		submit
	};
}

export type QuickAddPanel = ReturnType<typeof createQuickAddPanel>;

function errorCode(error: unknown): string {
	if (error instanceof ApiError) return error.code;
	return 'failed';
}
