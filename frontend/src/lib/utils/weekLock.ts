/**
 * Whether a task about to be written would be refused by the weekly lock.
 *
 * Mirrors the server rule (service.WeekLockService) as far as the client can
 * see it: while the lock runs, a task dated before next Monday (`weekEndKey`)
 * may only land in a project that has open week-planned work or is marked
 * `weekLockExempt` - never in the inbox or an unplanned project.
 *
 * `weekEndKey` is the half-open Monday `YYYY-MM-DD` from `weekRangeKeys`.
 */
export function wouldWeekLockRefuse(input: {
	lockActive: boolean;
	dueKey: string;
	weekEndKey: string;
	projectId: number | null;
	weekProjectIds: number[] | null;
}): boolean {
	if (!input.lockActive || !input.dueKey || input.dueKey >= input.weekEndKey) return false;
	if (input.projectId === null) return true;
	if (input.weekProjectIds === null) return false;
	return !input.weekProjectIds.includes(input.projectId);
}
