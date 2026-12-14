import { describe, expect, it } from 'vitest';
import {
	formatProjectLockUntil,
	isProjectLocked,
	maxProjectLockDate,
	minProjectLockDate,
	wouldProjectLockRefuse
} from './projectLock';

const NOW = new Date('2026-12-14T12:00:00.000Z');

describe('isProjectLocked', () => {
	it('returns false when project is missing or workLockedUntil is unset', () => {
		expect(isProjectLocked(null, NOW)).toBe(false);
		expect(isProjectLocked(undefined, NOW)).toBe(false);
		expect(isProjectLocked({ workLockedUntil: null }, NOW)).toBe(false);
		expect(isProjectLocked({ workLockedUntil: undefined }, NOW)).toBe(false);
		expect(isProjectLocked({ workLockedUntil: 'not-a-date' }, NOW)).toBe(false);
	});

	it('returns true only when now is strictly before workLockedUntil', () => {
		expect(isProjectLocked({ workLockedUntil: '2026-12-15T00:00:00.000Z' }, NOW)).toBe(true);
		expect(isProjectLocked({ workLockedUntil: '2026-12-14T12:00:00.000Z' }, NOW)).toBe(false);
		expect(isProjectLocked({ workLockedUntil: '2026-12-14T11:59:59.000Z' }, NOW)).toBe(false);
	});
});

describe('wouldProjectLockRefuse', () => {
	const lockedProject = { workLockedUntil: '2026-12-25T00:00:00.000Z' };
	const unlockedProject = { workLockedUntil: null };

	it('refuses any due date for an actively locked project', () => {
		expect(wouldProjectLockRefuse({ project: lockedProject, dueKey: '2026-12-14', now: NOW })).toBe(
			true
		);
		expect(wouldProjectLockRefuse({ project: lockedProject, dueKey: '2026-12-20', now: NOW })).toBe(
			true
		);
		expect(wouldProjectLockRefuse({ project: lockedProject, dueKey: '2027-02-01', now: NOW })).toBe(
			true
		);
	});

	it('allows undated tasks even when the project is locked', () => {
		expect(wouldProjectLockRefuse({ project: lockedProject, dueKey: '', now: NOW })).toBe(false);
	});

	it('allows dated tasks when the project is unlocked or expired', () => {
		expect(
			wouldProjectLockRefuse({ project: unlockedProject, dueKey: '2026-12-14', now: NOW })
		).toBe(false);
		expect(wouldProjectLockRefuse({ project: null, dueKey: '2026-12-14', now: NOW })).toBe(false);
		expect(
			wouldProjectLockRefuse({
				project: { workLockedUntil: '2026-12-14T00:00:00.000Z' },
				dueKey: '2026-12-14',
				now: NOW
			})
		).toBe(false);
	});
});

describe('maxProjectLockDate', () => {
	it('adds one calendar month across year boundary', () => {
		expect(maxProjectLockDate(new Date('2026-12-14T12:00:00.000Z'), 'UTC')).toBe('2027-01-14');
	});

	it('clamps month-end overflow to the last day of the next month', () => {
		expect(maxProjectLockDate(new Date('2026-01-31T12:00:00.000Z'), 'UTC')).toBe('2026-02-28');
		expect(maxProjectLockDate(new Date('2028-01-31T12:00:00.000Z'), 'UTC')).toBe('2028-02-29');
		expect(maxProjectLockDate(new Date('2026-03-31T12:00:00.000Z'), 'UTC')).toBe('2026-04-30');
	});

	it('respects the given timezone when computing today', () => {
		// 2026-12-14T22:30Z is already 2026-12-15 in Europe/Moscow (+03:00).
		expect(maxProjectLockDate(new Date('2026-12-14T22:30:00.000Z'), 'Europe/Moscow')).toBe(
			'2027-01-15'
		);
	});
});

describe('minProjectLockDate', () => {
	it('returns tomorrow for an unlocked project', () => {
		expect(minProjectLockDate({ workLockedUntil: null }, NOW, 'UTC')).toBe('2026-12-15');
	});

	it('returns the day after the current unlock date when extending an active lock', () => {
		expect(
			minProjectLockDate({ workLockedUntil: '2026-12-20T00:00:00.000Z' }, NOW, 'UTC')
		).toBe('2026-12-21');
	});
});

describe('formatProjectLockUntil', () => {
	it('returns empty string for empty or invalid input', () => {
		expect(formatProjectLockUntil(null, 'en', 'UTC')).toBe('');
		expect(formatProjectLockUntil(undefined, 'en', 'UTC')).toBe('');
		expect(formatProjectLockUntil('invalid', 'en', 'UTC')).toBe('');
	});

	it('formats a valid timestamp in the requested locale and timezone', () => {
		const en = formatProjectLockUntil('2026-12-25T00:00:00.000Z', 'en', 'UTC');
		expect(en).toContain('Dec');
		expect(en).toContain('25');
		expect(en).toContain('2026');

		const ru = formatProjectLockUntil('2026-12-25T00:00:00.000Z', 'ru', 'UTC');
		expect(ru).toContain('25');
		expect(ru).toContain('2026');
	});
});
