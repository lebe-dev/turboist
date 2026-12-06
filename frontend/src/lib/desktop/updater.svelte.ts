import {
	tauriDesktopUpdaterIpc,
	type AvailableUpdate,
	type DesktopUpdaterIpc,
	type UpdaterProgress,
	type UpdaterStatus
} from '$lib/native/desktopUpdaterIpc';
import { isDesktopPlatform } from '$lib/native/platform';
import { statusStore } from '$lib/offline/status.svelte';
import { readQuickAddDraftPending } from './quickAddDraftMarker';

export { QUICK_ADD_DRAFT_KEY } from './quickAddDraftMarker';

/**
 * Reactive updater state for the desktop shell.
 *
 * The shell owns every decision: both preferences default to off, a check only
 * happens when Rust starts one, and the available release arrives with the
 * status. This store only mirrors the latest `desktop-update-state` payload and
 * forwards explicit user actions, so no update UI can invent an update.
 *
 * It stays inert outside the desktop shell and inside the quick-add panel,
 * which is a separate window and never shows update UI.
 */

/** Unsent work that a relaunch would discard. */
export interface UpdatePendingWork {
	/** The quick-add window holds a draft the user has not saved. */
	draft: boolean;
	/** Mutations waiting in the offline outbox. */
	outbox: number;
}

/** Wiring for the updater store; production uses the shell and shared status. */
export interface UpdaterStoreOptions {
	/** Whether this window should talk to the shell at all. */
	enabled?: () => boolean;
	/** Unsaved quick-add draft probe, injected by tests and window wiring. */
	pendingDraft?: () => boolean;
	/** Pending offline outbox length; the shared status store by default. */
	pendingOutbox?: () => number;
}

export function isUpdaterWindow(): boolean {
	if (!isDesktopPlatform()) return false;
	if (typeof window === 'undefined') return false;
	return !window.location.pathname.startsWith('/quick-add-panel');
}

function messageOf(error: unknown): string {
	if (typeof error === 'string') return error;
	if (error instanceof Error) return error.message;
	return String(error);
}

function percentOf(progress: UpdaterProgress | null): number | null {
	if (!progress || progress.totalBytes === null || progress.totalBytes <= 0) return null;
	const ratio = progress.downloadedBytes / progress.totalBytes;
	return Math.min(100, Math.max(0, Math.round(ratio * 100)));
}

export function createUpdaterStore(ipc: DesktopUpdaterIpc, options: UpdaterStoreOptions = {}) {
	const enabled = options.enabled ?? isUpdaterWindow;
	const pendingOutbox = options.pendingOutbox ?? (() => statusStore.pendingOps);
	const pendingDraft = options.pendingDraft ?? readQuickAddDraftPending;

	let status = $state<UpdaterStatus | null>(null);
	let progress = $state<UpdaterProgress | null>(null);
	let loading = $state(false);
	let installPending = $state(false);
	let lastError = $state<string | null>(null);

	let loadingPromise: Promise<void> | null = null;
	let loaded = false;
	let subscribing: Promise<void> | null = null;
	let unsubscribers: Array<() => void> = [];

	async function subscribe(): Promise<void> {
		if (subscribing) return subscribing;
		subscribing = (async () => {
			try {
				const stopState = await ipc.listenState((next) => {
					status = next;
					// Progress belongs to the download that is running now.
					if (next.state !== 'downloading' && next.state !== 'installing') progress = null;
				});
				const stopProgress = await ipc.listenProgress((next) => {
					progress = next;
				});
				if (enabled()) {
					unsubscribers = [stopState, stopProgress];
				} else {
					stopState();
					stopProgress();
				}
			} catch (error) {
				lastError = messageOf(error);
			}
		})();
		return subscribing;
	}

	async function load(): Promise<void> {
		if (!enabled()) return;
		if (loadingPromise) return loadingPromise;
		if (loaded) return;
		loadingPromise = (async () => {
			loading = true;
			lastError = null;
			try {
				status = await ipc.status();
				loaded = true;
				await subscribe();
			} catch (error) {
				lastError = messageOf(error);
			} finally {
				loading = false;
				loadingPromise = null;
			}
		})();
		return loadingPromise;
	}

	return {
		get supported(): boolean {
			return enabled();
		},
		get status(): UpdaterStatus | null {
			return status;
		},
		get loading(): boolean {
			return loading;
		},
		get lastError(): string | null {
			return lastError;
		},
		get autoCheck(): boolean {
			return status?.autoCheck ?? false;
		},
		get betaChannel(): boolean {
			return status?.betaChannel ?? false;
		},
		get currentVersion(): string {
			return status?.currentVersion ?? '';
		},
		get state(): UpdaterStatus['state'] {
			return status?.state ?? 'idle';
		},
		get available(): AvailableUpdate | null {
			return status?.available ?? null;
		},
		get progress(): UpdaterProgress | null {
			return progress;
		},
		get progressPercent(): number | null {
			return percentOf(progress);
		},
		get busy(): boolean {
			return (
				installPending ||
				status?.state === 'checking' ||
				status?.state === 'downloading' ||
				status?.state === 'installing' ||
				(loading && !status)
			);
		},
		/** An available release the user has not deferred in the main window. */
		get bannerVisible(): boolean {
			const current = status;
			if (!current || !current.available) return false;
			if (current.available.version === current.skippedVersion) return false;
			return current.state === 'available' || current.state === 'downloading';
		},
		load,
		async setPreferences(autoCheck: boolean, betaChannel: boolean): Promise<void> {
			if (!enabled()) return;
			lastError = null;
			try {
				status = await ipc.setPreferences(autoCheck, betaChannel);
			} catch (error) {
				lastError = messageOf(error);
			}
		},
		/** Manual check; always allowed, regardless of the automatic toggle. */
		async checkNow(): Promise<void> {
			if (!enabled()) return;
			lastError = null;
			progress = null;
			try {
				status = await ipc.check();
			} catch (error) {
				lastError = messageOf(error);
			}
		},
		/** Download, verify and install; the shell relaunches the app. */
		async install(): Promise<void> {
			if (!enabled() || installPending) return;
			lastError = null;
			installPending = true;
			try {
				await ipc.install();
			} catch (error) {
				lastError = messageOf(error);
			} finally {
				installPending = false;
			}
		},
		async dismiss(version?: string): Promise<void> {
			if (!enabled()) return;
			const target = version ?? status?.available?.version;
			if (!target) return;
			lastError = null;
			try {
				status = await ipc.dismiss(target);
			} catch (error) {
				lastError = messageOf(error);
			}
		},
		/** Snapshot unsent work for the pre-install warning. */
		pendingWork(): UpdatePendingWork {
			return { draft: pendingDraft(), outbox: pendingOutbox() };
		},
		dispose(): void {
			for (const unsubscribe of unsubscribers) unsubscribe();
			unsubscribers = [];
			loaded = false;
			subscribing = null;
		}
	};
}

export type UpdaterStore = ReturnType<typeof createUpdaterStore>;

export const updaterStore = createUpdaterStore(tauriDesktopUpdaterIpc);
