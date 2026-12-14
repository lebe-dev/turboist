import { beforeEach, describe, expect, it, vi } from 'vitest';

const fetchMock = vi.fn();
vi.mock('../api/client', () => ({ getApiClient: () => ({ fetch: fetchMock }) }));

import { isWeekLockActive, weekLockStore } from './weekLock.svelte';

const NOW = new Date('2026-11-11T14:00:00.000Z');

describe('isWeekLockActive', () => {
	it('is off when the lock was never turned on', () => {
		expect(isWeekLockActive(null, NOW)).toBe(false);
		expect(isWeekLockActive(undefined, NOW)).toBe(false);
		expect(isWeekLockActive('', NOW)).toBe(false);
	});

	it('runs until its end and stops exactly at it', () => {
		expect(isWeekLockActive('2026-11-16T00:00:00.000Z', NOW)).toBe(true);
		expect(isWeekLockActive('2026-11-11T14:00:00.000Z', NOW)).toBe(false);
		expect(isWeekLockActive('2026-11-10T21:00:00.000Z', NOW)).toBe(false);
	});

	it('treats an unreadable end as no lock', () => {
		expect(isWeekLockActive('not a time', NOW)).toBe(false);
	});
});

describe('weekLockStore', () => {
	beforeEach(() => {
		fetchMock.mockReset();
		weekLockStore.clear();
	});

	it('takes the end from the server settings', () => {
		weekLockStore.setUntil('2026-11-16T00:00:00.000Z');
		expect(weekLockStore.until).toBe('2026-11-16T00:00:00.000Z');
		expect(weekLockStore.isActive(NOW)).toBe(true);
		weekLockStore.setUntil(null);
		expect(weekLockStore.isActive(NOW)).toBe(false);
		weekLockStore.setUntil(undefined);
		expect(weekLockStore.until).toBeNull();
	});

	it('locks through the endpoint and keeps the answer', async () => {
		fetchMock.mockResolvedValue({ lockedUntil: '2026-11-16T00:00:00.000Z' });
		await weekLockStore.lock();
		expect(fetchMock).toHaveBeenCalledWith('/api/v1/week/lock', { method: 'POST' });
		expect(weekLockStore.until).toBe('2026-11-16T00:00:00.000Z');
		expect(weekLockStore.isActive(NOW)).toBe(true);
	});

	it('leaves the state alone when locking fails', async () => {
		fetchMock.mockRejectedValue(new Error('offline'));
		await expect(weekLockStore.lock()).rejects.toThrow('offline');
		expect(weekLockStore.until).toBeNull();
	});

	it('reads the live set of projects a running lock lets work into', async () => {
		fetchMock.mockResolvedValue({
			active: true,
			lockedUntil: '2026-11-16T00:00:00.000Z',
			projectIds: [2, 7]
		});
		await weekLockStore.refreshAllowed();
		expect(fetchMock).toHaveBeenCalledWith('/api/v1/week/lock');
		expect(weekLockStore.allowedProjectIds).toEqual([2, 7]);
	});

	it('forgets the set once no lock runs, so a stale one cannot judge a draft', async () => {
		fetchMock.mockResolvedValue({ active: false, lockedUntil: null, projectIds: [] });
		await weekLockStore.refreshAllowed();
		expect(weekLockStore.allowedProjectIds).toBeNull();
	});

	it('leaves the set unknown when the read fails, and the server decides', async () => {
		weekLockStore.forgetAllowed();
		expect(weekLockStore.allowedProjectIds).toBeNull();
		fetchMock.mockRejectedValue(new Error('offline'));
		await weekLockStore.refreshAllowed();
		expect(weekLockStore.allowedProjectIds).toBeNull();
	});

	it('drops the last read on demand', async () => {
		fetchMock.mockResolvedValue({
			active: true,
			lockedUntil: '2026-11-16T00:00:00.000Z',
			projectIds: [2]
		});
		await weekLockStore.refreshAllowed();
		expect(weekLockStore.allowedProjectIds).toEqual([2]);
		weekLockStore.forgetAllowed();
		expect(weekLockStore.allowedProjectIds).toBeNull();
	});
});
