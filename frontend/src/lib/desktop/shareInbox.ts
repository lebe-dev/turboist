// Durable queue of captured Share drafts.
//
// The native handoff delivers at least once and keeps an envelope until the app
// acknowledges it. The app may only acknowledge after the draft survives a quit,
// so accepted drafts are written into localStorage first. The panel window is
// the only consumer; the queue is keyed by envelope identifier, which makes a
// repeated delivery harmless.

import type { ShareEnvelope } from '$lib/native/shareIpc';
import { createQuickAddDraft } from '$lib/utils/quickAddDraft';

export const SHARE_INBOX_STORAGE_KEY = 'turboist.desktop.shareInbox';
export const SHARE_SCHEMA = 'turboist.share-draft';
export const SHARE_SCHEMA_VERSION = 1;

const MAX_ACCEPTED_IDS = 200;
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

/** One captured Share, already normalized with the Quick Add rules. */
export interface SharedDraftRecord {
	/** Envelope identifier; the idempotency key for the draft. */
	id: string;
	capturedAt: string;
	/** Display name of the sharing app, informational only. */
	source: string | null;
	title: string;
	description: string;
	url: string | null;
}

interface ShareInboxSnapshot {
	version: number;
	accepted: string[];
	pending: SharedDraftRecord[];
}

export type ShareAcceptResult =
	| { status: 'accepted'; record: SharedDraftRecord }
	| { status: 'duplicate' }
	| { status: 'unsupported' };

export interface ShareInboxStorage {
	getItem(key: string): string | null;
	setItem(key: string, value: string): void;
}

export interface ShareInboxOptions {
	storage?: ShareInboxStorage;
}

function emptySnapshot(): ShareInboxSnapshot {
	return { version: 1, accepted: [], pending: [] };
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function textOrNull(value: unknown): string | null {
	return typeof value === 'string' && value.trim() ? value : null;
}

function isStoredRecord(value: unknown): value is SharedDraftRecord {
	if (!isRecord(value)) return false;
	return (
		typeof value.id === 'string' &&
		UUID_RE.test(value.id) &&
		typeof value.title === 'string' &&
		typeof value.description === 'string' &&
		(value.url === null || typeof value.url === 'string') &&
		typeof value.capturedAt === 'string'
	);
}

function parseSnapshot(raw: string | null): ShareInboxSnapshot {
	if (!raw) return emptySnapshot();
	try {
		const value: unknown = JSON.parse(raw);
		if (!isRecord(value)) return emptySnapshot();
		const accepted = Array.isArray(value.accepted)
			? value.accepted.filter((item): item is string => typeof item === 'string')
			: [];
		const pending = Array.isArray(value.pending) ? value.pending.filter(isStoredRecord) : [];
		return { version: 1, accepted, pending };
	} catch {
		// A corrupt queue must never block capture; start empty and let the
		// native side re-deliver anything it has not seen acknowledged.
		return emptySnapshot();
	}
}

/**
 * Normalize one envelope into the shared Quick Add draft. Unknown schemas,
 * identifiers, non-http links and empty payloads are unsupported and never
 * become a draft.
 */
export function normalizeShareEnvelope(envelope: unknown): SharedDraftRecord | null {
	if (!isRecord(envelope)) return null;
	if (envelope.schema !== SHARE_SCHEMA) return null;
	if (envelope.schemaVersion !== SHARE_SCHEMA_VERSION) return null;
	if (typeof envelope.id !== 'string' || !UUID_RE.test(envelope.id)) return null;
	const draft = envelope.draft;
	if (!isRecord(draft)) return null;

	const url = textOrNull(draft.url);
	if (url) {
		let parsed: URL;
		try {
			parsed = new URL(url);
		} catch {
			return null;
		}
		if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) {
			return null;
		}
	}

	const content = createQuickAddDraft({
		url,
		title: textOrNull(draft.title),
		text: textOrNull(draft.text)
	});
	if (!content.title.trim() && !content.description.trim() && !content.url) return null;

	const source = isRecord(envelope.source) ? envelope.source : null;
	return {
		id: envelope.id,
		capturedAt:
			typeof envelope.capturedAt === 'string' && envelope.capturedAt
				? envelope.capturedAt
				: new Date().toISOString(),
		source:
			source === null
				? null
				: (textOrNull(source.name) ?? textOrNull(source.bundleIdentifier) ?? null),
		title: content.title,
		description: content.description,
		url: content.url
	};
}

function browserStorage(): ShareInboxStorage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		return null;
	}
}

export interface ShareInbox {
	list(): SharedDraftRecord[];
	first(): SharedDraftRecord | null;
	hasAccepted(identifier: string): boolean;
	/** Persist the envelope before the caller acknowledges it. */
	accept(envelope: ShareEnvelope): ShareAcceptResult;
	/** Drop a draft the user saved or explicitly declined. */
	remove(identifier: string): void;
}

export function createShareInbox(options: ShareInboxOptions = {}): ShareInbox {
	const storage = options.storage ?? browserStorage();

	function read(): ShareInboxSnapshot {
		return parseSnapshot(storage?.getItem(SHARE_INBOX_STORAGE_KEY) ?? null);
	}

	function write(snapshot: ShareInboxSnapshot): void {
		if (!storage) throw new Error('share inbox storage is unavailable');
		storage.setItem(SHARE_INBOX_STORAGE_KEY, JSON.stringify(snapshot));
	}

	return {
		list() {
			return read().pending;
		},
		first() {
			return read().pending[0] ?? null;
		},
		hasAccepted(identifier) {
			return read().accepted.includes(identifier);
		},
		accept(envelope) {
			if (typeof envelope?.id !== 'string') return { status: 'unsupported' };
			const snapshot = read();
			if (
				snapshot.accepted.includes(envelope.id) ||
				snapshot.pending.some((item) => item.id === envelope.id)
			) {
				return { status: 'duplicate' };
			}
			const record = normalizeShareEnvelope(envelope);
			if (!record) return { status: 'unsupported' };
			write({
				version: 1,
				accepted: [...snapshot.accepted, record.id].slice(-MAX_ACCEPTED_IDS),
				pending: [...snapshot.pending, record]
			});
			return { status: 'accepted', record };
		},
		remove(identifier) {
			const snapshot = read();
			const pending = snapshot.pending.filter((item) => item.id !== identifier);
			if (pending.length === snapshot.pending.length) return;
			write({ ...snapshot, pending });
		}
	};
}
