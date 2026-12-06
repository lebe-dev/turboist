import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type {
	DesktopUpdaterIpc,
	UpdaterProgress,
	UpdaterStatus
} from '$lib/native/desktopUpdaterIpc';
import { createUpdaterStore, type UpdaterStore } from '$lib/desktop/updater.svelte';
import DesktopUpdatesSection from './DesktopUpdatesSection.svelte';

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
	version: '1.22.0-beta.1',
	notes: null,
	publishedAt: null,
	releaseUrl: 'https://github.com/lebe-dev/turboist/releases/tag/1.22.0-beta.1',
	isPrerelease: true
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

async function mount(
	initial: UpdaterStatus,
	options: { pendingDraft?: () => boolean; pendingOutbox?: () => number } = {}
): Promise<{
	store: UpdaterStore;
	ipc: DesktopUpdaterIpc;
	push: (next: Partial<UpdaterStatus>) => void;
	progress: (next: UpdaterProgress) => void;
}> {
	const events = fakeIpc(initial);
	const store = createUpdaterStore(events.ipc, { enabled: () => true, ...options });
	// Load before rendering so the event handlers are registered before a test
	// pushes anything, matching the shell's order.
	await store.load();
	render(DesktopUpdatesSection, { store });
	return { store, ipc: events.ipc, push: events.push, progress: events.progress };
}

describe('DesktopUpdatesSection', () => {
	it('shows the shell version and both toggles off by default', async () => {
		await mount(makeStatus());

		expect(await screen.findByText('Current version 1.21.0')).toBeInTheDocument();
		expect(
			screen.getByRole('switch', { name: 'Check for updates automatically' })
		).not.toBeChecked();
		expect(screen.getByRole('switch', { name: 'Include beta releases' })).not.toBeChecked();
		expect(screen.getByText('Never checked')).toBeInTheDocument();
	});

	it('saves the automatic-check toggle through the shell', async () => {
		const { ipc } = await mount(makeStatus());
		const toggle = await screen.findByRole('switch', {
			name: 'Check for updates automatically'
		});

		await fireEvent.click(toggle);

		expect(ipc.setPreferences).toHaveBeenCalledWith(true, false);
		expect(toggle).toBeChecked();
	});

	it('saves the beta-channel toggle independently', async () => {
		const { ipc } = await mount(makeStatus());
		const toggle = await screen.findByRole('switch', { name: 'Include beta releases' });

		await fireEvent.click(toggle);

		expect(ipc.setPreferences).toHaveBeenCalledWith(false, true);
		expect(toggle).toBeChecked();
	});

	it('checks for updates even when automatic checks are off', async () => {
		const { ipc, push } = await mount(makeStatus());
		const button = await screen.findByRole('button', { name: 'Check for updates' });

		await fireEvent.click(button);
		push({ state: 'upToDate', lastCheckedAt: 1_700_000_000_000 });

		expect(ipc.check).toHaveBeenCalledTimes(1);
		expect(await screen.findByText("You're on the latest version.")).toBeInTheDocument();
		expect(screen.getByText(/^Last checked /)).toBeInTheDocument();
	});

	it('shows an available beta release and live download progress', async () => {
		const { push, progress } = await mount(
			makeStatus({ state: 'available', available: update, lastCheckedAt: 1_700_000_000_000 })
		);

		expect(await screen.findByText('Version 1.22.0-beta.1 is available')).toBeInTheDocument();
		expect(screen.getByText('Beta')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Install and restart' })).toBeEnabled();

		push({ state: 'downloading' });
		progress({ downloadedBytes: 42, totalBytes: 100 });

		expect(await screen.findByText('Downloading update… 42%')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Check for updates' })).toBeDisabled();
	});

	it('reports a failed check with a retry action', async () => {
		const { ipc, push } = await mount(makeStatus({ state: 'checking' }));

		push({ state: 'error', error: 'GitHub rate limit reached, try again later' });

		expect(
			await screen.findByText('GitHub is limiting update checks. Try again later.')
		).toBeInTheDocument();
		const retry = screen.getByRole('button', { name: 'Retry' });
		await fireEvent.click(retry);
		expect(ipc.check).toHaveBeenCalledTimes(1);
	});

	it('asks before installing when offline changes are pending', async () => {
		const { ipc } = await mount(makeStatus({ state: 'available', available: update }), {
			pendingOutbox: () => 2
		});

		await fireEvent.click(await screen.findByRole('button', { name: 'Install and restart' }));

		expect(ipc.install).not.toHaveBeenCalled();
		const dialog = await screen.findByRole('alertdialog');
		expect(within(dialog).getByText(/unsent offline changes/)).toBeInTheDocument();

		await fireEvent.click(within(dialog).getByRole('button', { name: 'Install and restart' }));
		expect(ipc.install).toHaveBeenCalledTimes(1);
		await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
		// Let the dialog portal finish its deferred removal before cleanup.
		await new Promise((resolve) => setTimeout(resolve, 30));
	});

	it('asks before installing when the quick-add draft is unsaved', async () => {
		const { ipc } = await mount(makeStatus({ state: 'available', available: update }), {
			pendingDraft: () => true
		});

		await fireEvent.click(await screen.findByRole('button', { name: 'Install and restart' }));

		const dialog = await screen.findByRole('alertdialog');
		expect(ipc.install).not.toHaveBeenCalled();
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
		// Let the dialog portal finish its deferred removal before cleanup.
		await new Promise((resolve) => setTimeout(resolve, 30));
	});

	it('installs without a warning when nothing is pending', async () => {
		const { ipc } = await mount(makeStatus({ state: 'available', available: update }), {
			pendingOutbox: () => 0,
			pendingDraft: () => false
		});

		await fireEvent.click(await screen.findByRole('button', { name: 'Install and restart' }));

		expect(ipc.install).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
	});

	it('renders nothing outside the desktop shell', async () => {
		const { ipc } = fakeIpc(makeStatus({ state: 'available', available: update }));
		const store = createUpdaterStore(ipc, { enabled: () => false });
		const { container } = render(DesktopUpdatesSection, { store });

		expect(container.textContent?.trim()).toBe('');
		expect(ipc.status).not.toHaveBeenCalled();
	});
});
