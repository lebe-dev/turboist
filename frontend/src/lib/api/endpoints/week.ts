import type { ApiClient } from '../client';
import type { WeekLockResponse, WeekLockState } from '../types';

export const week = {
	/** The running lock and the projects it still lets work for the current week into. */
	lockState(client: ApiClient): Promise<WeekLockState> {
		return client.fetch('/api/v1/week/lock');
	},
	/** Turns on the weekly lock until the next Monday 00:00 (server timezone). */
	lock(client: ApiClient): Promise<WeekLockResponse> {
		return client.fetch('/api/v1/week/lock', { method: 'POST' });
	}
};
