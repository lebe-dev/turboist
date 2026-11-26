import { describe, expect, it, vi } from 'vitest';
import type { ShareEnvelope } from '$lib/native/shareIpc';
import { createShareCapture, type ShareCaptureOptions } from './shareCapture';
import { createShareInbox, type SharedDraftRecord } from './shareInbox';

function memoryStorage() {
	let value: string | null = null;
	return {
		getItem: () => value,
		setItem: (_key: string, next: string) => {
			value = next;
		}
	};
}

function envelope(overrides: Partial<ShareEnvelope> = {}): ShareEnvelope {
	return {
		schema: 'turboist.share-draft',
		schemaVersion: 1,
		id: '123e4567-e89b-42d3-a456-426614174000',
		capturedAt: '2026-11-26T13:00:00.000Z',
		source: { name: 'Safari' },
		draft: { url: 'https://example.com/article' },
		...overrides
	};
}

function setup(overrides: Partial<ShareCaptureOptions> = {}) {
	const offered: SharedDraftRecord[] = [];
	const acknowledge = vi.fn(async () => {});
	const release = vi.fn(async () => {});
	const takePending = vi.fn(async () => [] as ShareEnvelope[]);
	const inbox = createShareInbox({ storage: memoryStorage() });
	const capture = createShareCapture({
		ipc: { takePending, acknowledge, release },
		inbox,
		offer: (record) => {
			offered.push(record);
		},
		...overrides
	});
	return { capture, inbox, offered, acknowledge, release, takePending };
}

describe('createShareCapture', () => {
	it('accepts a URL-only share and acknowledges it after persistence', async () => {
		const { capture, inbox, offered, acknowledge } = setup();
		await capture.receive(envelope());
		expect(offered).toHaveLength(1);
		expect(offered[0].url).toBe('https://example.com/article');
		expect(inbox.list()).toHaveLength(1);
		expect(acknowledge).toHaveBeenCalledTimes(1);
		expect(acknowledge).toHaveBeenCalledWith(envelope().id);
	});

	it('accepts a text-only share', async () => {
		const { capture, offered } = setup();
		await capture.receive(envelope({ draft: { text: 'Synthetic note' } }));
		expect(offered[0].title).toBe('Synthetic note');
		expect(offered[0].url).toBeNull();
	});

	it('accepts a URL with a title and text', async () => {
		const { capture, offered } = setup();
		await capture.receive(
			envelope({
				draft: {
					url: 'https://example.com/article',
					title: 'Example article',
					text: 'Selected text'
				}
			})
		);
		expect(offered[0].description).toBe('Example article\n\nSelected text');
	});

	it('releases an unsupported payload so the source can retry', async () => {
		const { capture, inbox, offered, acknowledge, release } = setup();
		await capture.receive(envelope({ draft: {} }));
		expect(inbox.list()).toEqual([]);
		expect(offered).toEqual([]);
		expect(acknowledge).not.toHaveBeenCalled();
		expect(release).toHaveBeenCalledWith(envelope().id);
	});

	it('does not create two drafts for a duplicate delivery', async () => {
		const { capture, inbox, offered, acknowledge } = setup();
		await capture.receive(envelope());
		await capture.receive(envelope());
		expect(inbox.list()).toHaveLength(1);
		expect(offered).toHaveLength(1);
		// The repeat is acknowledged again, which is idempotent.
		expect(acknowledge).toHaveBeenCalledTimes(2);
	});

	it('keeps the draft when the acknowledgement fails and retries the ack on a repeat', async () => {
		const acknowledge = vi
			.fn()
			.mockRejectedValueOnce(new Error('ipc failed'))
			.mockResolvedValue(undefined);
		const { capture, inbox, offered } = setup({
			ipc: { takePending: vi.fn(async () => []), acknowledge, release: vi.fn(async () => {}) }
		});
		await capture.receive(envelope());
		expect(inbox.list()).toHaveLength(1);
		expect(offered).toHaveLength(1);
		expect(acknowledge).toHaveBeenCalledTimes(1);

		await capture.receive(envelope());
		expect(inbox.list()).toHaveLength(1);
		expect(offered).toHaveLength(1);
		expect(acknowledge).toHaveBeenCalledTimes(2);
	});

	it('releases the envelope when the durable write fails', async () => {
		const release = vi.fn(async () => {});
		const inbox = createShareInbox({
			storage: {
				getItem: () => null,
				setItem: () => {
					throw new Error('quota exceeded');
				}
			}
		});
		const offered: SharedDraftRecord[] = [];
		const capture = createShareCapture({
			ipc: { takePending: vi.fn(async () => []), acknowledge: vi.fn(), release },
			inbox,
			offer: (record) => offered.push(record)
		});
		await capture.receive(envelope());
		expect(offered).toEqual([]);
		expect(release).toHaveBeenCalledWith(envelope().id);
	});

	it('claims every pending envelope on sync and keeps the claimed ones', async () => {
		const first = envelope();
		const second = envelope({
			id: '223e4567-e89b-42d3-a456-426614174001',
			draft: { text: 'Second' }
		});
		const { capture, inbox, offered, takePending } = setup();
		takePending.mockResolvedValue([first, second]);
		await capture.sync();
		expect(takePending).toHaveBeenCalledTimes(1);
		expect(offered).toHaveLength(2);
		expect(inbox.list()).toHaveLength(2);
	});

	it('collapses concurrent sync calls into one claim', async () => {
		const { capture, takePending } = setup();
		await Promise.all([capture.sync(), capture.sync()]);
		expect(takePending).toHaveBeenCalledTimes(1);
	});

	it('keeps working when the IPC claim itself fails', async () => {
		const onError = vi.fn();
		const { capture, takePending } = setup({ onError });
		takePending.mockRejectedValue(new Error('shell unavailable'));
		await expect(capture.sync()).resolves.toBeUndefined();
		expect(onError).toHaveBeenCalledTimes(1);
	});
});
