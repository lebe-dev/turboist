import { describe, expect, it } from 'vitest';
import { wouldWeekLockRefuse } from './weekLock';

const base = {
	lockActive: true,
	dueKey: '2026-11-11',
	weekEndKey: '2026-11-16',
	projectId: 5,
	weekProjectIds: [5, 7]
};

describe('wouldWeekLockRefuse', () => {
	it('lets anything through while no lock runs', () => {
		expect(wouldWeekLockRefuse({ ...base, lockActive: false, projectId: 9 })).toBe(false);
		expect(wouldWeekLockRefuse({ ...base, lockActive: false, projectId: null })).toBe(false);
	});

	it('allows current-week dates in an allowed project', () => {
		expect(wouldWeekLockRefuse(base)).toBe(false);
	});

	it('refuses current-week dates in another project', () => {
		expect(wouldWeekLockRefuse({ ...base, projectId: 9 })).toBe(true);
	});

	it('refuses an overdue date the same way as a current-week date', () => {
		expect(wouldWeekLockRefuse({ ...base, dueKey: '2026-11-08', projectId: 9 })).toBe(true);
	});

	it('refuses current-week dates in the inbox even when the project set is unknown', () => {
		expect(wouldWeekLockRefuse({ ...base, projectId: null })).toBe(true);
		expect(wouldWeekLockRefuse({ ...base, projectId: null, weekProjectIds: null })).toBe(true);
	});

	it('leaves an unknown project set to the server', () => {
		expect(wouldWeekLockRefuse({ ...base, projectId: 9, weekProjectIds: null })).toBe(false);
	});

	it('refuses every project when none are allowed', () => {
		expect(wouldWeekLockRefuse({ ...base, projectId: 9, weekProjectIds: [] })).toBe(true);
	});

	it('allows next Monday or later and no date at all', () => {
		expect(wouldWeekLockRefuse({ ...base, dueKey: '2026-11-16', projectId: 9 })).toBe(false);
		expect(wouldWeekLockRefuse({ ...base, dueKey: '2026-11-20', projectId: null })).toBe(false);
		expect(wouldWeekLockRefuse({ ...base, dueKey: '', projectId: null })).toBe(false);
	});
});
