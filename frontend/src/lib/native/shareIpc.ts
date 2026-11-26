// Typed access to the Share handoff commands of the desktop shell. The native
// side owns the App Group container, the envelope directories and the claim
// bookkeeping; this module only moves envelopes and identifiers across IPC.

export interface ShareEnvelopeSource {
	bundleIdentifier?: string | null;
	name?: string | null;
}

export interface ShareEnvelopeDraft {
	url?: string | null;
	title?: string | null;
	text?: string | null;
}

/** Envelope version 1, written by the Share extension and claimed by the shell. */
export interface ShareEnvelope {
	schema: string;
	schemaVersion: number;
	id: string;
	capturedAt: string;
	source?: ShareEnvelopeSource | null;
	draft: ShareEnvelopeDraft;
}

export interface ShareIpc {
	/** Claim pending envelopes and return all of them that are not acknowledged. */
	takePending(limit?: number): Promise<ShareEnvelope[]>;
	acknowledge(identifier: string): Promise<void>;
	release(identifier: string): Promise<void>;
	pendingIdentifiers(): Promise<string[]>;
	listen(handler: (envelope: ShareEnvelope) => void): Promise<() => void>;
}

async function tauriInvoke<T>(command: string, args?: Record<string, unknown>): Promise<T> {
	const { invoke } = await import('@tauri-apps/api/core');
	return invoke<T>(command, args);
}

export const tauriShareIpc: ShareIpc = {
	takePending(limit) {
		return tauriInvoke<ShareEnvelope[]>('desktop_share_take_pending', { limit: limit ?? null });
	},
	async acknowledge(identifier) {
		await tauriInvoke<void>('desktop_share_acknowledge', { identifier });
	},
	async release(identifier) {
		await tauriInvoke<void>('desktop_share_release', { identifier });
	},
	pendingIdentifiers() {
		return tauriInvoke<string[]>('desktop_share_pending');
	},
	async listen(handler) {
		const { listen } = await import('@tauri-apps/api/event');
		return listen<ShareEnvelope>('desktop-share', (event) => handler(event.payload));
	}
};
