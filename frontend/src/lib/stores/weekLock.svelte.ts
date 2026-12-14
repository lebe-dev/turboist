// The weekly lock: until it runs out (the next Monday 00:00 in the server
// timezone), current-week scheduling, week-plan additions, and completions are
// restricted to projects planned for the week or marked weekLockExempt. The
// server enforces it (409 `week_locked`); this store mirrors when it ends and
// caches the live allowed project set while a dialog is open.
//
// Server-owned: it is never written optimistically, only from the server's
// answer - the lock endpoint's response and `settings.weekLockUntil` in every
// /config read, boot and refresh alike - so a refresh can never clobber it.

import { week as weekApi } from '../api/endpoints/week';
import { getApiClient } from '../api/client';

/** Whether a lock ending at `until` still runs at `now`. */
export function isWeekLockActive(until: string | null | undefined, now: Date): boolean {
	if (!until) return false;
	const end = Date.parse(until);
	return Number.isFinite(end) && end > now.getTime();
}

function createWeekLockStore() {
	let until = $state<string | null>(null);
	let allowed = $state<number[] | null>(null);

	return {
		/** When the lock ends, or null if it was never turned on. */
		get until(): string | null {
			return until;
		},
		isActive(now: Date): boolean {
			return isWeekLockActive(until, now);
		},
		setUntil(next: string | null | undefined): void {
			until = next ?? null;
		},
		/** Projects the server lets current-week work into, as last read; null when unknown. */
		get allowedProjectIds(): number[] | null {
			return allowed;
		},
		/** Reads the live set from the server. A failure leaves the set unknown: the server decides. */
		async refreshAllowed(): Promise<void> {
			try {
				const state = await weekApi.lockState(getApiClient());
				allowed = state.active ? state.projectIds : null;
			} catch {
				allowed = null;
			}
		},
		/** Drops the last read so a stale set never judges the next draft. */
		forgetAllowed(): void {
			allowed = null;
		},
		/** Turns the lock on. Locking again while it runs keeps its end. */
		async lock(): Promise<void> {
			const res = await weekApi.lock(getApiClient());
			until = res.lockedUntil;
		},
		clear(): void {
			until = null;
			allowed = null;
		}
	};
}

export const weekLockStore = createWeekLockStore();
