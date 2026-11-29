import type { AuthLoginSuccessResponse, User } from '$lib/api/types';
import type { DesktopIpc, DesktopSessionEvent, DesktopSessionStatus } from './desktopIpc';

/**
 * Session driver for the desktop shell. The shell owns the tokens; this module
 * only forwards the one-time login answer to Rust and reads status back. The
 * refresh token never enters localStorage, IndexedDB or a second window.
 */
export interface DesktopSessionDriver {
	/** Load (and rotate once when needed) the stored session. */
	restore(): Promise<DesktopSessionStatus['state']>;
	/** Hand a login/setup/OTP answer to the shell. */
	establish(result: AuthLoginSuccessResponse): Promise<void>;
	/** Revoke the server session and delete the stored token. */
	logout(all: boolean): Promise<void>;
	/** Last known user; survives an offline restore. */
	user(): User | null;
	userId(): number | null;
	/** Observe `expired` / `signed_out` emitted by the shell. */
	subscribe(handler: (event: DesktopSessionEvent) => void): () => void;
}

function toUser(status: DesktopSessionStatus): User | null {
	if (!status.user) return null;
	return {
		id: status.user.id,
		username: status.user.username,
		totpEnabled: false
	};
}

export function createDesktopSessionDriver(ipc: DesktopIpc): DesktopSessionDriver {
	let current: User | null = null;
	let restored: Promise<DesktopSessionStatus['state']> | null = null;
	const listeners = new Set<(event: DesktopSessionEvent) => void>();
	let subscribing: Promise<void> | null = null;
	let active = false;

	async function ensureSubscribed(): Promise<void> {
		if (subscribing) return subscribing;
		subscribing = (async () => {
			const stop = await ipc.listenSessionEvents((event) => {
				if (!active) return;
				if (event.state === 'expired' || event.state === 'signed_out') {
					current = null;
					restored = null;
				} else if (event.user) {
					current = { ...event.user, totpEnabled: false };
				}
				for (const listener of listeners) listener(event);
			});
			if (!active) stop();
		})();
		return subscribing;
	}

	return {
		async restore() {
			active = true;
			void ensureSubscribed();
			restored ??= ipc.sessionRestore().then((status) => {
				current = toUser(status);
				return status.state;
			});
			return restored;
		},
		async establish(result) {
			const status = await ipc.sessionEstablish(result.access, result.refresh, {
				id: result.user.id,
				username: result.user.username
			});
			current = toUser(status) ?? { ...result.user };
			restored = Promise.resolve(status.state);
		},
		async logout(all) {
			try {
				await ipc.sessionLogout(all);
			} finally {
				current = null;
				restored = Promise.resolve('anonymous');
			}
		},
		user() {
			return current;
		},
		userId() {
			return current?.id ?? null;
		},
		subscribe(handler) {
			active = true;
			listeners.add(handler);
			void ensureSubscribed();
			return () => {
				listeners.delete(handler);
			};
		}
	};
}
