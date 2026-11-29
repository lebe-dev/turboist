import type { OfflineContext } from './db';

// A small localStorage index of offline contexts (instance + user) and their
// queue sizes. IndexedDB cannot enumerate databases in WebKit and a database
// per account cannot be scanned, so this index is how the app can tell the user
// that changes from a previous account are kept and still waiting. It holds
// counts only: no task text, no secrets.

const STORAGE_KEY = 'turboist.offline.contexts';

export interface ContextSummary {
	key: string;
	instance: string;
	userId: number | null;
	pending: number;
	failed: number;
	updatedAt: string;
}

export function offlineContextKey(context: OfflineContext): string {
	return `${context.instance}|${context.userId ?? ''}`;
}

function storage(): Storage | null {
	try {
		return typeof window === 'undefined' ? null : window.localStorage;
	} catch {
		return null;
	}
}

export function readContextIndex(): ContextSummary[] {
	const raw = storage()?.getItem(STORAGE_KEY);
	if (!raw) return [];
	try {
		const parsed = JSON.parse(raw) as unknown;
		if (!Array.isArray(parsed)) return [];
		return parsed.filter((entry): entry is ContextSummary => {
			return (
				typeof entry === 'object' &&
				entry !== null &&
				typeof (entry as ContextSummary).key === 'string' &&
				typeof (entry as ContextSummary).pending === 'number'
			);
		});
	} catch {
		return [];
	}
}

function writeIndex(entries: ContextSummary[]): void {
	try {
		storage()?.setItem(STORAGE_KEY, JSON.stringify(entries));
	} catch {
		// Unavailable or full storage only costs the notice, never the queue.
	}
}

export function rememberContextCounts(
	context: OfflineContext,
	pending: number,
	failed: number
): void {
	const key = offlineContextKey(context);
	const entries = readContextIndex().filter((entry) => entry.key !== key);
	if (pending > 0 || failed > 0) {
		entries.push({
			key,
			instance: context.instance,
			userId: context.userId,
			pending,
			failed,
			updatedAt: new Date().toISOString()
		});
	}
	writeIndex(entries);
}

export function forgetContext(context: OfflineContext): void {
	const key = offlineContextKey(context);
	writeIndex(readContextIndex().filter((entry) => entry.key !== key));
}

/** Contexts other than `context` that still hold unsent work. */
export function otherContextsWithPending(context: OfflineContext): ContextSummary[] {
	const key = offlineContextKey(context);
	return readContextIndex().filter(
		(entry) => entry.key !== key && entry.pending + entry.failed > 0
	);
}
