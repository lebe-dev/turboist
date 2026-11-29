import type { OfflineDB } from './db';

// One outbox replay owner across windows.
//
// Every window opens the same IndexedDB for its account, so the ownership
// handshake lives in that database: an atomic `acquireLease` on a meta row.
// Only the holder drains the queue or takes over after the lease expires. Closing
// the owner window simply stops renewals, so another window (for example the
// Quick Add panel after the main window is closed) takes over within one TTL.
// Writing the lease in IndexedDB rather than memory is what makes this work
// across independent webviews.

export const REPLAY_LEASE_KEY = 'replayOwner';
export const REPLAY_LEASE_TTL_MS = 15_000;

export interface ReplayLease {
	readonly ownerId: string;
	acquire(): Promise<boolean>;
	release(): Promise<void>;
	isOwner(): boolean;
}

export interface ReplayLeaseOptions {
	getDb: () => Promise<OfflineDB>;
	ownerId?: string;
	now?: () => number;
	ttlMs?: number;
}

export function createReplayLease(options: ReplayLeaseOptions): ReplayLease {
	const ownerId = options.ownerId ?? crypto.randomUUID();
	const now = options.now ?? (() => Date.now());
	const ttlMs = options.ttlMs ?? REPLAY_LEASE_TTL_MS;
	let owner = false;

	return {
		ownerId,
		async acquire() {
			try {
				const db = await options.getDb();
				owner = await db.acquireLease(REPLAY_LEASE_KEY, ownerId, now(), ttlMs);
			} catch (err) {
				// A broken database cannot replay anything anyway; behaving as a
				// non-owner keeps other windows authoritative.
				console.warn('[offline] replay lease unavailable', err);
				owner = false;
			}
			return owner;
		},
		async release() {
			if (!owner) return;
			owner = false;
			try {
				const db = await options.getDb();
				await db.releaseLease(REPLAY_LEASE_KEY, ownerId);
			} catch {
				// The lease expires on its own.
			}
		},
		isOwner() {
			return owner;
		}
	};
}
