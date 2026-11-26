// Consumes the native Share handoff into the durable queue.
//
// The order matters: persist first, acknowledge second. A crash between the two
// only repeats the envelope, which the identifier-based queue ignores. A failed
// persistence releases the claim so the next launch or activation can retry it.

import type { ShareEnvelope, ShareIpc } from '$lib/native/shareIpc';
import type { ShareInbox, SharedDraftRecord } from './shareInbox';

export interface ShareCaptureOptions {
	ipc: Pick<ShareIpc, 'takePending' | 'acknowledge' | 'release'>;
	inbox: ShareInbox;
	/** Hand an accepted draft to the panel; must not throw for a valid record. */
	offer: (record: SharedDraftRecord) => void;
	limit?: number;
	onError?: (error: unknown) => void;
}

export interface ShareCapture {
	/** Claim and accept everything the native side currently holds. */
	sync(): Promise<void>;
	/** Accept one envelope; exported for tests and event payloads. */
	receive(envelope: ShareEnvelope): Promise<void>;
}

export function createShareCapture(options: ShareCaptureOptions): ShareCapture {
	let syncing: Promise<void> | null = null;
	const report = (error: unknown): void => options.onError?.(error);

	async function acknowledge(identifier: string): Promise<void> {
		try {
			await options.ipc.acknowledge(identifier);
		} catch (error) {
			// The draft is already durable. Leave the envelope claimed so a later
			// delivery repeats the identifier and the queue skips it.
			report(error);
		}
	}

	async function release(identifier: string): Promise<void> {
		try {
			await options.ipc.release(identifier);
		} catch (error) {
			report(error);
		}
	}

	async function receive(envelope: ShareEnvelope): Promise<void> {
		let result;
		try {
			result = options.inbox.accept(envelope);
		} catch (error) {
			report(error);
			await release(envelope.id);
			return;
		}
		if (result.status === 'duplicate') {
			await acknowledge(envelope.id);
			return;
		}
		if (result.status === 'unsupported') {
			// Nothing usable reached the app; return it so the source can be
			// retried instead of silently losing the capture.
			await release(envelope.id);
			return;
		}
		try {
			options.offer(result.record);
		} catch (error) {
			report(error);
			await release(envelope.id);
			return;
		}
		await acknowledge(envelope.id);
	}

	async function sync(): Promise<void> {
		if (syncing) return syncing;
		syncing = (async () => {
			const envelopes = await options.ipc.takePending(options.limit ?? 16);
			for (const envelope of envelopes) await receive(envelope);
		})()
			.catch(report)
			.finally(() => {
				syncing = null;
			});
		return syncing;
	}

	return { sync, receive };
}
