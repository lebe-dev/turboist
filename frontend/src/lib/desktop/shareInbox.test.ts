import { describe, expect, it } from 'vitest';
import type { ShareEnvelope } from '$lib/native/shareIpc';
import {
	SHARE_INBOX_STORAGE_KEY,
	createShareInbox,
	normalizeShareEnvelope,
	type ShareInboxStorage
} from './shareInbox';

function memoryStorage(): ShareInboxStorage & { data: Map<string, string> } {
	const data = new Map<string, string>();
	return {
		data,
		getItem: (key) => data.get(key) ?? null,
		setItem: (key, value) => {
			data.set(key, value);
		}
	};
}

function envelope(overrides: Partial<ShareEnvelope> = {}): ShareEnvelope {
	return {
		schema: 'turboist.share-draft',
		schemaVersion: 1,
		id: '123e4567-e89b-42d3-a456-426614174000',
		capturedAt: '2026-11-26T13:00:00.000Z',
		source: { bundleIdentifier: 'com.apple.Safari', name: 'Safari' },
		draft: { url: 'https://example.com/article' },
		...overrides
	};
}

describe('normalizeShareEnvelope', () => {
	it('turns a URL-only envelope into a link draft', () => {
		const record = normalizeShareEnvelope(envelope());
		expect(record).not.toBeNull();
		expect(record?.title).toBe('https://example.com/article');
		expect(record?.description).toBe('');
		expect(record?.url).toBe('https://example.com/article');
		expect(record?.source).toBe('Safari');
	});

	it('turns a text-only envelope into a title', () => {
		const record = normalizeShareEnvelope(envelope({ draft: { text: '  Synthetic note  ' } }));
		expect(record?.title).toBe('Synthetic note');
		expect(record?.description).toBe('');
		expect(record?.url).toBeNull();
	});

	it('turns a URL with a title and text into one draft', () => {
		const record = normalizeShareEnvelope(
			envelope({
				draft: {
					url: 'https://example.com/article?utm_source=share',
					title: 'Example article',
					text: 'Selected text'
				}
			})
		);
		expect(record?.url).toBe('https://example.com/article');
		expect(record?.title).toBe('https://example.com/article');
		expect(record?.description).toBe('Example article\n\nSelected text');
	});

	it('turns a title-only envelope into a title', () => {
		const record = normalizeShareEnvelope(
			envelope({ draft: { title: 'Page title' }, source: null })
		);
		expect(record?.title).toBe('Page title');
		expect(record?.source).toBeNull();
	});

	it('rejects an unsupported envelope', () => {
		expect(normalizeShareEnvelope(envelope({ draft: {} }))).toBeNull();
		expect(normalizeShareEnvelope(envelope({ schema: 'other' }))).toBeNull();
		expect(normalizeShareEnvelope(envelope({ schemaVersion: 2 }))).toBeNull();
		expect(normalizeShareEnvelope(envelope({ id: 'not-a-uuid' }))).toBeNull();
		expect(normalizeShareEnvelope(envelope({ draft: { url: 'file:///tmp/a' } }))).toBeNull();
		expect(normalizeShareEnvelope(null)).toBeNull();
	});
});

describe('createShareInbox', () => {
	it('persists an accepted draft before it is acknowledged', () => {
		const storage = memoryStorage();
		const inbox = createShareInbox({ storage });
		const result = inbox.accept(envelope());
		expect(result.status).toBe('accepted');
		expect(inbox.list()).toHaveLength(1);
		expect(inbox.first()?.id).toBe(envelope().id);
		expect(storage.data.has(SHARE_INBOX_STORAGE_KEY)).toBe(true);
	});

	it('does not create a second draft for a duplicate identifier', () => {
		const inbox = createShareInbox({ storage: memoryStorage() });
		expect(inbox.accept(envelope()).status).toBe('accepted');
		expect(inbox.accept(envelope()).status).toBe('duplicate');
		expect(inbox.list()).toHaveLength(1);
	});

	it('does not create a second draft after one was consumed', () => {
		const inbox = createShareInbox({ storage: memoryStorage() });
		inbox.accept(envelope());
		inbox.remove(envelope().id);
		expect(inbox.list()).toHaveLength(0);
		expect(inbox.accept(envelope()).status).toBe('duplicate');
		expect(inbox.list()).toHaveLength(0);
	});

	it('rejects an unsupported payload without writing', () => {
		const inbox = createShareInbox({ storage: memoryStorage() });
		expect(inbox.accept(envelope({ draft: {} })).status).toBe('unsupported');
		expect(inbox.list()).toHaveLength(0);
	});

	it('restores pending drafts after a reload', () => {
		const storage = memoryStorage();
		createShareInbox({ storage }).accept(envelope());
		const restored = createShareInbox({ storage });
		expect(restored.list()).toHaveLength(1);
		expect(restored.list()[0].title).toBe('https://example.com/article');
	});

	it('ignores a corrupt queue without throwing', () => {
		const storage = memoryStorage();
		storage.setItem(SHARE_INBOX_STORAGE_KEY, '{not json');
		const inbox = createShareInbox({ storage });
		expect(inbox.list()).toEqual([]);
		expect(inbox.accept(envelope()).status).toBe('accepted');
	});

	it('keeps a draft when the queue cannot be written', () => {
		const inbox = createShareInbox({
			storage: {
				getItem: () => null,
				setItem: () => {
					throw new Error('quota exceeded');
				}
			}
		});
		expect(() => inbox.accept(envelope())).toThrow('quota exceeded');
		expect(inbox.list()).toEqual([]);
	});
});
