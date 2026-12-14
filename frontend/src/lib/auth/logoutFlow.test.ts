import { describe, expect, it, vi } from 'vitest';
import { runLogout } from './logoutFlow';

describe('runLogout', () => {
	it('asks to confirm even with an empty outbox, naming no unsent changes', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(true);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 0,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(true);
		expect(confirmLogout).toHaveBeenCalledWith(0);
		expect(logout).toHaveBeenCalledTimes(1);
		expect(clearOffline).toHaveBeenCalledTimes(1);
	});

	it('cancel keeps the session and the offline database', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(false);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 0,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(false);
		expect(confirmLogout).toHaveBeenCalledWith(0);
		expect(logout).not.toHaveBeenCalled();
		expect(clearOffline).not.toHaveBeenCalled();
	});

	it('names the unsent changes so the prompt can warn about discarding them', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(true);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 3,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(true);
		expect(confirmLogout).toHaveBeenCalledWith(3);
		expect(logout).toHaveBeenCalledTimes(1);
		expect(clearOffline).toHaveBeenCalledTimes(1);
	});

	it('cancelling with unsent changes does not log out and does not clear the DB', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(false);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 3,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(false);
		expect(confirmLogout).toHaveBeenCalledWith(3);
		expect(logout).not.toHaveBeenCalled();
		expect(clearOffline).not.toHaveBeenCalled();
	});

	it('logs out then clears the DB, in order', async () => {
		const order: string[] = [];
		const confirmLogout = vi.fn().mockResolvedValue(true);
		const logout = vi.fn().mockImplementation(async () => {
			order.push('logout');
		});
		const clearOffline = vi.fn().mockImplementation(async () => {
			order.push('clear');
		});

		const done = await runLogout({
			pendingOps: () => 2,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(true);
		expect(confirmLogout).toHaveBeenCalledWith(2);
		expect(order).toEqual(['logout', 'clear']);
	});

	it('names quarantined failedOps in the prompt even when the outbox is empty', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(false);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 0,
			failedOps: () => 2,
			confirmLogout,
			logout,
			clearOffline
		});

		// failedOps are never silently wiped: the user was asked, and cancelled.
		expect(done).toBe(false);
		expect(confirmLogout).toHaveBeenCalledWith(2);
		expect(logout).not.toHaveBeenCalled();
		expect(clearOffline).not.toHaveBeenCalled();
	});

	it('names the combined pending + failed count', async () => {
		const confirmLogout = vi.fn().mockResolvedValue(true);
		const logout = vi.fn().mockResolvedValue(undefined);
		const clearOffline = vi.fn().mockResolvedValue(undefined);

		const done = await runLogout({
			pendingOps: () => 3,
			failedOps: () => 2,
			confirmLogout,
			logout,
			clearOffline
		});

		expect(done).toBe(true);
		expect(confirmLogout).toHaveBeenCalledWith(5);
	});
});
