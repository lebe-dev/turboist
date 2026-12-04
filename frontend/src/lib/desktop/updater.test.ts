import { afterEach, describe, expect, it, vi } from 'vitest';
import type {
	DesktopUpdaterIpc,
	UpdaterProgress,
	UpdaterStatus
} from '$lib/native/desktopUpdaterIpc';
import { createUpdaterStore, isUpdaterWindow } from './updater.svelte';

function makeStatus(overrides: Partial<UpdaterStatus> = {}): UpdaterStatus {
	return {
		autoCheck: false,
		betaChannel: false,
		currentVersion: '1.21.0',
		lastCheckedAt: null,
		skippedVersion: null,
		state: 'idle',
		available: null,
		error: null,
		loadError: null,
		configPath: '/config/updater.json',
		...overrides
	};
}

const update = {
	version: '1.22.0',
	notes: null,
	publishedAt: null,
	releaseUrl: 'https://github.com/lebe-dev/turboist/releases/tag/1.22.0',
	isPrerelease: false
};

function fakeIpc(initial: UpdaterStatus) {
	let current = initial;
	let emitState: ((next: UpdaterStatus) => void) | null = null;
	let emitProgress: ((next: UpdaterProgress) => void) | null = null;
	const ipc: DesktopUpdaterIpc = {
		status: vi.fn(async () => current),
		setPreferences: vi.fn(async (autoCheck, betaChannel) => {
			current = { ...current, autoCheck, betaChannel };
			return current;
		}),
		check: vi.fn(async () => current),
		install: vi.fn(async () => {}),
		dismiss: vi.fn(async (version) => {
			current = { ...current, skippedVersion: version };
			return current;
		}),
		listenState: vi.fn(async (handler) => {
			emitState = handler;
			return () => {
				emitState = null;
			};
		}),
		listenProgress: vi.fn(async (handler) => {
			emitProgress = handler;
			return () => {
				emitProgress = null;
			};
		})
	};

	return {
		ipc,
		push(next: Partial<UpdaterStatus>) {
			current = { ...current, ...next };
			emitState?.(current);
		},
		progress(next: UpdaterProgress) {
			emitProgress?.(next);
		}
	};
}

describe('updater store', () => {
	it('mirrors the shell defaults and subscribes to both events', async () => {
		const { ipc } = fakeIpc(makeStatus());
		const store = createUpdaterStore(ipc, { enabled: () => true });

		await store.load();

		expect(store.autoCheck).toBe(false);
		expect(store.betaChannel).toBe(false);
		expect(store.currentVersion).toBe('1.21.0');
		expect(store.bannerVisible).toBe(false);
		expect(ipc.status).toHaveBeenCalledTimes(1);
		expect(ipc.listenState).toHaveBeenCalledTimes(1);
		expect(ipc.listenProgress).toHaveBeenCalledTimes(1);
	});

	it('stays inert when the window is not allowed to show updates', async () => {
		const { ipc } = fakeIpc(makeStatus({ state: 'available', available: update }));
		const store = createUpdaterStore(ipc, { enabled: () => false });

		await store.load();
		await store.checkNow();
		await store.dismiss();

		expect(store.status).toBeNull();
		expect(store.bannerVisible).toBe(false);
		expect(ipc.status).not.toHaveBeenCalled();
		expect(ipc.listenState).not.toHaveBeenCalled();
		expect(ipc.check).not.toHaveBeenCalled();
		expect(ipc.dismiss).not.toHaveBeenCalled();
	});

	it('persists both toggles through the shell instead of local state', async () => {
		const { ipc } = fakeIpc(makeStatus());
		const store = createUpdaterStore(ipc, { enabled: () => true });
		await store.load();

		await store.setPreferences(true, false);

		expect(ipc.setPreferences).toHaveBeenCalledWith(true, false);
		expect(store.autoCheck).toBe(true);
		expect(store.betaChannel).toBe(false);

		await store.setPreferences(true, true);

		expect(ipc.setPreferences).toHaveBeenLastCalledWith(true, true);
		expect(store.betaChannel).toBe(true);
	});

	it('runs a manual check regardless of the automatic toggle', async () => {
		const { ipc } = fakeIpc(makeStatus());
		const store = createUpdaterStore(ipc, { enabled: () => true });
		await store.load();

		expect(store.autoCheck).toBe(false);
		await store.checkNow();

		expect(ipc.check).toHaveBeenCalledTimes(1);
	});

	it('follows state events and exposes the available release', async () => {
		const events = fakeIpc(makeStatus());
		const store = createUpdaterStore(events.ipc, { enabled: () => true });
		await store.load();

		events.push({ state: 'checking' });
		expect(store.state).toBe('checking');
		expect(store.bannerVisible).toBe(false);

		events.push({ state: 'available', available: update, lastCheckedAt: 1_700_000_000_000 });
		expect(store.available?.version).toBe('1.22.0');
		expect(store.bannerVisible).toBe(true);
	});

	it('reports download progress and clears it once the download ends', async () => {
		const events = fakeIpc(makeStatus());
		const store = createUpdaterStore(events.ipc, { enabled: () => true });
		await store.load();
		events.push({ state: 'available', available: update });

		events.push({ state: 'downloading' });
		events.progress({ downloadedBytes: 50, totalBytes: 200 });

		expect(store.progress).toEqual({ downloadedBytes: 50, totalBytes: 200 });
		expect(store.progressPercent).toBe(25);

		events.progress({ downloadedBytes: 20, totalBytes: null });
		expect(store.progressPercent).toBeNull();

		events.push({ state: 'available' });
		expect(store.progress).toBeNull();
		expect(store.progressPercent).toBeNull();
	});

	it('hides the banner for the skipped release and forwards dismissal', async () => {
		const events = fakeIpc(
			makeStatus({ state: 'available', available: update, skippedVersion: '1.22.0' })
		);
		const store = createUpdaterStore(events.ipc, { enabled: () => true });
		await store.load();

		expect(store.bannerVisible).toBe(false);

		events.push({ skippedVersion: null });
		expect(store.bannerVisible).toBe(true);

		await store.dismiss();

		expect(events.ipc.dismiss).toHaveBeenCalledWith('1.22.0');
		expect(store.status?.skippedVersion).toBe('1.22.0');
		expect(store.bannerVisible).toBe(false);
	});

	it('installs only when asked and surfaces failures', async () => {
		const events = fakeIpc(makeStatus({ state: 'available', available: update }));
		const store = createUpdaterStore(events.ipc, { enabled: () => true });
		await store.load();

		expect(events.ipc.install).not.toHaveBeenCalled();
		await store.install();
		expect(events.ipc.install).toHaveBeenCalledTimes(1);

		vi.mocked(events.ipc.install).mockRejectedValueOnce('no update is available');
		await store.install();
		expect(store.lastError).toBe('no update is available');
	});

	it('reports unsent quick-add and offline work before installing', async () => {
		const { ipc } = fakeIpc(makeStatus());
		const clean = createUpdaterStore(ipc, {
			enabled: () => true,
			pendingDraft: () => false,
			pendingOutbox: () => 0
		});
		const dirty = createUpdaterStore(ipc, {
			enabled: () => true,
			pendingDraft: () => true,
			pendingOutbox: () => 2
		});

		expect(clean.pendingWork()).toEqual({ draft: false, outbox: 0 });
		expect(dirty.pendingWork()).toEqual({ draft: true, outbox: 2 });
	});
});

describe('isUpdaterWindow', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
		window.history.replaceState({}, '', '/');
	});

	it('accepts only the main window of the desktop shell', () => {
		expect(isUpdaterWindow()).toBe(false);

		vi.stubGlobal('__TAURI_INTERNALS__', {});
		window.history.replaceState({}, '', '/quick-add-panel');
		expect(isUpdaterWindow()).toBe(false);

		window.history.replaceState({}, '', '/today');
		expect(isUpdaterWindow()).toBe(true);
	});
});
