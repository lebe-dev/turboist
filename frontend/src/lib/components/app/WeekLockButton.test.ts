import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { toastMock, lockMock } = vi.hoisted(() => ({
	toastMock: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
	lockMock: vi.fn()
}));

vi.mock('svelte-sonner', () => ({ toast: toastMock }));
vi.mock('$lib/api/client', () => ({ getApiClient: () => ({}) }));
vi.mock('$lib/api/endpoints/week', () => ({ week: { lock: lockMock } }));

import { ApiError } from '$lib/api/errors';
import { weekLockStore } from '$lib/stores/weekLock.svelte';
import WeekLockButton from './WeekLockButton.svelte';

function future(hours: number): string {
	return new Date(Date.now() + hours * 3_600_000).toISOString();
}

function lockButton(): HTMLButtonElement {
	return screen.getByTestId('week-lock') as HTMLButtonElement;
}

beforeEach(() => {
	weekLockStore.clear();
});

afterEach(() => {
	lockMock.mockReset();
	toastMock.success.mockReset();
	toastMock.error.mockReset();
	toastMock.info.mockReset();
});

describe('WeekLockButton', () => {
	it('offers to lock the week when no lock runs', () => {
		render(WeekLockButton);
		const button = lockButton();
		expect(button.getAttribute('aria-label')).toBe('Lock week to planned projects');
		expect(button.getAttribute('aria-pressed')).toBe('false');
	});

	it('asks for confirmation before locking and locks on confirm', async () => {
		lockMock.mockResolvedValue({ lockedUntil: future(24) });
		render(WeekLockButton);
		await fireEvent.click(lockButton());

		const dialog = await screen.findByRole('alertdialog');
		expect(dialog.textContent).toContain('Lock week to planned projects?');
		expect(dialog.textContent).toContain('cannot be lifted early');
		expect(lockMock).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: 'Lock week' }));
		await waitFor(() => expect(lockMock).toHaveBeenCalledOnce());
		await waitFor(() => expect(toastMock.success).toHaveBeenCalledOnce());
		await waitFor(() => expect(lockButton().getAttribute('aria-pressed')).toBe('true'));
	});

	it('does nothing when the confirmation is cancelled', async () => {
		render(WeekLockButton);
		await fireEvent.click(lockButton());
		await screen.findByRole('alertdialog');
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
		expect(lockMock).not.toHaveBeenCalled();
		expect(lockButton().getAttribute('aria-pressed')).toBe('false');
	});

	it('reports a failed lock and stays unlocked', async () => {
		lockMock.mockRejectedValue(new ApiError('network_error', 'Load failed', 0));
		render(WeekLockButton);
		await fireEvent.click(lockButton());
		await fireEvent.click(await screen.findByRole('button', { name: 'Lock week' }));
		await waitFor(() => expect(toastMock.error).toHaveBeenCalledOnce());
		expect(toastMock.success).not.toHaveBeenCalled();
		expect(lockButton().getAttribute('aria-pressed')).toBe('false');
	});

	it('shows a running lock and only explains it when tapped', async () => {
		weekLockStore.setUntil(future(12));
		render(WeekLockButton);
		const button = lockButton();
		expect(button.getAttribute('aria-pressed')).toBe('true');
		await fireEvent.click(button);
		expect(toastMock.info).toHaveBeenCalledWith(
			'Week is locked until Monday 00:00 to planned and exempt projects'
		);
		expect(screen.queryByRole('alertdialog')).toBeNull();
	});

	it('treats a lock that already ran out as off', () => {
		weekLockStore.setUntil(new Date(Date.now() - 60_000).toISOString());
		render(WeekLockButton);
		expect(lockButton().getAttribute('aria-pressed')).toBe('false');
	});
});
