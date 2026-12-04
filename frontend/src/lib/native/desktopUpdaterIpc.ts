// Typed access to the desktop shell's updater IPC surface. The Tauri API is
// imported lazily so the browser and iOS bundles never load it, and every call
// is injected through `DesktopUpdaterIpc` so the store and component tests stay
// hermetic.

export type UpdaterPhase =
	'idle' | 'checking' | 'available' | 'downloading' | 'installing' | 'upToDate' | 'error';

export interface AvailableUpdate {
	version: string;
	notes: string | null;
	publishedAt: string | null;
	releaseUrl: string | null;
	isPrerelease: boolean;
}

/** Full updater state, mirrored by the `desktop-update-state` event. */
export interface UpdaterStatus {
	autoCheck: boolean;
	betaChannel: boolean;
	currentVersion: string;
	/** Epoch milliseconds of the last completed check. */
	lastCheckedAt: number | null;
	skippedVersion: string | null;
	state: UpdaterPhase;
	available: AvailableUpdate | null;
	error: string | null;
	loadError: string | null;
	configPath: string;
}

/** Payload of the `desktop-update-progress` event. */
export interface UpdaterProgress {
	downloadedBytes: number;
	totalBytes: number | null;
}

export interface DesktopUpdaterIpc {
	status(): Promise<UpdaterStatus>;
	setPreferences(autoCheck: boolean, betaChannel: boolean): Promise<UpdaterStatus>;
	check(): Promise<UpdaterStatus>;
	install(): Promise<void>;
	dismiss(version: string): Promise<UpdaterStatus>;
	listenState(handler: (status: UpdaterStatus) => void): Promise<() => void>;
	listenProgress(handler: (progress: UpdaterProgress) => void): Promise<() => void>;
}

async function tauriInvoke<T>(command: string, args?: Record<string, unknown>): Promise<T> {
	const { invoke } = await import('@tauri-apps/api/core');
	return invoke<T>(command, args);
}

async function tauriListen<T>(event: string, handler: (payload: T) => void): Promise<() => void> {
	const { listen } = await import('@tauri-apps/api/event');
	return listen<T>(event, (message) => handler(message.payload));
}

export const tauriDesktopUpdaterIpc: DesktopUpdaterIpc = {
	status() {
		return tauriInvoke<UpdaterStatus>('desktop_updater_status');
	},
	setPreferences(autoCheck, betaChannel) {
		return tauriInvoke<UpdaterStatus>('desktop_updater_set_preferences', {
			autoCheck,
			betaChannel
		});
	},
	check() {
		return tauriInvoke<UpdaterStatus>('desktop_updater_check');
	},
	async install() {
		await tauriInvoke<void>('desktop_updater_install');
	},
	dismiss(version) {
		return tauriInvoke<UpdaterStatus>('desktop_updater_dismiss', { version });
	},
	listenState(handler) {
		return tauriListen<UpdaterStatus>('desktop-update-state', handler);
	},
	listenProgress(handler) {
		return tauriListen<UpdaterProgress>('desktop-update-progress', handler);
	}
};
