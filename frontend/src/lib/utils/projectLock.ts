import type { Project } from '../api/types';
import { dateTimeFormat, dayKeyInTz, parseIso, shiftDayKey } from './format';

/**
 * Whether a project currently has an active work lock (`now < workLockedUntil`).
 */
export function isProjectLocked(
	project: Pick<Project, 'workLockedUntil'> | null | undefined,
	now: Date = new Date()
): boolean {
	const until = parseIso(project?.workLockedUntil);
	if (!until) return false;
	return now.getTime() < until.getTime();
}

/**
 * Whether a draft task write would be refused by the target project's work lock.
 *
 * While a project work lock is active, assigning any due date (`dueKey !== ''`)
 * is refused, while undated tasks remain allowed.
 */
export function wouldProjectLockRefuse(input: {
	project: Pick<Project, 'workLockedUntil'> | null | undefined;
	dueKey: string;
	now?: Date;
}): boolean {
	if (!input.dueKey) return false;
	return isProjectLocked(input.project, input.now);
}

/**
 * Maximum allowed unlock date (`YYYY-MM-DD`): 1 calendar month from `now`
 * in the given IANA timezone, clamped to the target month's last day.
 */
export function maxProjectLockDate(now: Date = new Date(), tz?: string | null): string {
	const todayKey = dayKeyInTz(now, tz);
	const [y, m, d] = todayKey.split('-').map(Number);
	const nextYear = m === 12 ? y + 1 : y;
	const nextMonth = m === 12 ? 1 : m + 1;
	const daysInNextMonth = new Date(Date.UTC(nextYear, nextMonth, 0)).getUTCDate();
	const day = Math.min(d, daysInNextMonth);
	return `${nextYear}-${String(nextMonth).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
}

/**
 * Minimum selectable unlock date (`YYYY-MM-DD`): tomorrow for an unlocked
 * project, or the day after the current unlock date when extending an active lock.
 */
export function minProjectLockDate(
	project: Pick<Project, 'workLockedUntil'> | null | undefined,
	now: Date = new Date(),
	tz?: string | null
): string {
	const tomorrow = shiftDayKey(dayKeyInTz(now, tz), 1);
	if (!isProjectLocked(project, now)) return tomorrow;
	const currentUntil = parseIso(project?.workLockedUntil);
	if (!currentUntil) return tomorrow;
	const dayAfterCurrent = shiftDayKey(dayKeyInTz(currentUntil, tz), 1);
	return dayAfterCurrent > tomorrow ? dayAfterCurrent : tomorrow;
}

/**
 * Formats `workLockedUntil` as a localized medium calendar date in the server timezone.
 */
export function formatProjectLockUntil(
	until: string | null | undefined,
	locale?: string | null,
	tz?: string | null
): string {
	const date = parseIso(until);
	if (!date) return '';
	const lc = locale === 'ru' ? 'ru-RU' : 'en-US';
	return dateTimeFormat(lc, {
		dateStyle: 'medium',
		timeZone: tz || undefined
	}).format(date);
}
