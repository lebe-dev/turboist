import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { logout, clearOfflineData, goto, status } = vi.hoisted(() => ({
	logout: vi.fn().mockResolvedValue(undefined),
	clearOfflineData: vi.fn().mockResolvedValue(undefined),
	goto: vi.fn(),
	status: { pendingOps: 0, failedOps: 0 }
}));

vi.mock('$app/state', () => ({ page: { url: { pathname: '/today' }, params: {} } }));
vi.mock('$app/navigation', () => ({ goto }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('$lib/api/client', () => ({ getApiClient: () => ({}) }));
vi.mock('$lib/native/platform', () => ({ isDesktopPlatform: () => false }));
vi.mock('$lib/auth/store.svelte', () => ({
	getAuthStore: () => ({ user: { id: 1, username: 'eugene' }, logout })
}));
vi.mock('$lib/offline', () => ({ statusStore: status, clearOfflineData }));

import Sidebar from './Sidebar.svelte';

/** Open the user menu and choose "Log out". */
async function chooseLogOut(): Promise<HTMLElement> {
	render(Sidebar);
	const trigger = screen.getByRole('button', { name: 'eugene' });
	await fireEvent.pointerDown(trigger);
	await fireEvent.click(trigger);
	const item = await screen.findByRole('menuitem', { name: 'Log out' });
	await fireEvent.click(item);
	return await screen.findByRole('alertdialog');
}

beforeEach(() => {
	logout.mockClear();
	clearOfflineData.mockClear();
	goto.mockClear();
	status.pendingOps = 0;
	status.failedOps = 0;
});

describe('Sidebar logout', () => {
	it('asks for confirmation and keeps the session when cancelled', async () => {
		const dialog = await chooseLogOut();

		expect(dialog).toHaveTextContent('Log out?');
		expect(dialog).toHaveTextContent('You will be signed out of Turboist.');

		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

		await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
		expect(logout).not.toHaveBeenCalled();
		expect(clearOfflineData).not.toHaveBeenCalled();
		expect(goto).not.toHaveBeenCalled();
	}, 20_000);

	it('names the unsent changes in the same dialog and discards them on confirm', async () => {
		status.pendingOps = 2;
		status.failedOps = 1;

		const dialog = await chooseLogOut();
		expect(dialog).toHaveTextContent('Unsent changes');
		expect(dialog).toHaveTextContent('You have 3 unsent changes. Signing out discards them.');

		await fireEvent.click(within(dialog).getByRole('button', { name: 'Sign out and discard' }));

		await waitFor(() => expect(logout).toHaveBeenCalledOnce());
		expect(clearOfflineData).toHaveBeenCalledOnce();
	}, 20_000);
});
