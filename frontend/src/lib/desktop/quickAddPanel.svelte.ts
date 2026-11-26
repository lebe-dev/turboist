import { ApiError } from '$lib/api/errors';
import { createQuickAddDraft, type QuickAddDraft } from '$lib/utils/quickAddDraft';
import {
	applyClipboardText,
	hasDraftContent,
	planPaste,
	type ClipboardPayload
} from './quickAddPanel';

export type PanelNotice =
	| { kind: 'empty' }
	| { kind: 'unsupported' }
	| { kind: 'choice' }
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

export interface QuickAddPanelOptions {
	/** One-shot clipboard read supplied by the shell. */
	readClipboard: () => Promise<ClipboardPayload>;
	save: (draft: QuickAddDraft) => Promise<PanelSaveResult>;
	hide: () => Promise<void> | void;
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
	let touched = $state<PanelTouched>({ title: false, description: false });

	function reset(): void {
		draft = createQuickAddDraft();
		notice = null;
		pendingText = null;
		touched = { title: false, description: false };
	}

	function setTitle(value: string): void {
		draft = { ...draft, title: value };
		touched = { ...touched, title: true };
	}

	function setDescription(value: string): void {
		draft = { ...draft, description: value };
		touched = { ...touched, description: true };
	}

	/** Explicit destination. null is Inbox; a number is a project. */
	function chooseProject(projectId: number | null): void {
		draft = { ...draft, projectId };
	}

	function applyPayload(payload: ClipboardPayload, replace = false): void {
		const plan = planPaste(draft, payload, { replace });
		if (plan.kind === 'empty' || plan.kind === 'unsupported') {
			// The panel stays open and the draft is untouched.
			notice = { kind: plan.kind };
			return;
		}
		if (plan.kind === 'apply') {
			draft = plan.draft;
			touched = { title: false, description: false };
			pendingText = null;
			notice = null;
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
		draft = applyClipboardText(draft, pendingText);
		touched = { title: false, description: false };
		pendingText = null;
		notice = null;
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
		busy = true;
		notice = null;
		try {
			const result = await options.save(draft);
			if (result.count === 0) {
				notice = { kind: 'emptyDraft' };
				return;
			}
			reset();
			await options.hide();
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
		get touched(): PanelTouched {
			return touched;
		},
		get hasContent(): boolean {
			return hasDraftContent(draft);
		},
		reset,
		setTitle,
		setDescription,
		chooseProject,
		applyText,
		paste,
		replaceWithPending,
		keepDraft,
		submit
	};
}

export type QuickAddPanel = ReturnType<typeof createQuickAddPanel>;

function errorCode(error: unknown): string {
	if (error instanceof ApiError) return error.code;
	return 'failed';
}
