import type { ConfigResponse, DayPart, Task } from '$lib/api/types';
import { dateTimeFormat, dayKeyInTz, dayStartUtcInTz } from './format';
import { get } from 'svelte/store';
import { locale, t } from '$lib/i18n';
import { flattenTree, type TaskNode } from './taskTree';

export interface DayPartInterval {
	start: number;
	end: number;
}

export interface DayPartGroup {
	part: DayPart;
	label: string;
	interval: DayPartInterval | null;
	tasks: Task[];
}

export interface DayPartGroupMeta {
	part: DayPart;
	label: string;
	interval: DayPartInterval | null;
}

const DAY_PART_ORDER: Array<{ part: DayPart; labelKey: string }> = [
	{ part: 'morning', labelKey: 'task.dayPart.morning' },
	{ part: 'afternoon', labelKey: 'task.dayPart.afternoon' },
	{ part: 'evening', labelKey: 'task.dayPart.evening' },
	{ part: 'none', labelKey: 'task.dayPart.anytime' }
];

function intervalFor(
	part: DayPart,
	dayParts: ConfigResponse['dayParts'] | undefined
): DayPartInterval | null {
	if (!dayParts || part === 'none') return null;
	return dayParts[part];
}

export function dayPartGroupMeta(dayParts?: ConfigResponse['dayParts']): DayPartGroupMeta[] {
	const tr = get(t);
	return DAY_PART_ORDER.map((g) => ({
		part: g.part,
		label: tr(g.labelKey),
		interval: intervalFor(g.part, dayParts)
	}));
}

export function groupByDayPart(
	tasks: Task[],
	dayParts?: ConfigResponse['dayParts']
): DayPartGroup[] {
	const buckets = new Map<DayPart, Task[]>();
	for (const t of tasks) {
		const key = t.dayPart ?? 'none';
		const arr = buckets.get(key);
		if (arr) arr.push(t);
		else buckets.set(key, [t]);
	}
	return dayPartGroupMeta(dayParts)
		.filter((g) => (buckets.get(g.part)?.length ?? 0) > 0)
		.map((g) => ({
			...g,
			tasks: buckets.get(g.part)!
		}));
}

// activeDayPart returns the phase whose interval contains `now` in the given
// timezone. Returns null if none matches (e.g. late night before morning starts).
export function activeDayPart(
	now: Date,
	dayParts: ConfigResponse['dayParts'] | undefined,
	tz?: string | null
): DayPart | null {
	if (!dayParts) return null;
	const hour = hourInTz(now, tz);
	for (const part of ['morning', 'afternoon', 'evening'] as const) {
		const iv = dayParts[part];
		if (hour >= iv.start && hour < iv.end) return part;
	}
	return null;
}

// nearestDayPart is the phase a task written down at `now` for today belongs to:
// the active one, the day's first before it has started, and its last once it
// is over. Null only when the phases are unknown. The native client's
// DayPartSchedule.nearestAt answers the same way.
export function nearestDayPart(
	now: Date,
	dayParts: ConfigResponse['dayParts'] | undefined,
	tz?: string | null
): DayPart | null {
	if (!dayParts) return null;
	const active = activeDayPart(now, dayParts, tz);
	if (active) return active;
	const hour = hourInTz(now, tz);
	const parts = ['morning', 'afternoon', 'evening'] as const;
	const first = parts.reduce((a, b) => (dayParts[b].start < dayParts[a].start ? b : a));
	if (hour < dayParts[first].start) return first;
	return parts.reduce((a, b) => (dayParts[b].end > dayParts[a].end ? b : a));
}

function hourInTz(date: Date, tz?: string | null): number {
	if (!tz) return date.getHours();
	const parts = dateTimeFormat('en-US', {
		hour12: false,
		hour: '2-digit',
		timeZone: tz
	}).formatToParts(date);
	const h = parts.find((p) => p.type === 'hour')?.value ?? '0';
	const n = parseInt(h, 10);
	// Intl returns "24" for midnight in some engines — normalize.
	return n === 24 ? 0 : n;
}

export interface DayGroup {
	dayKey: string;
	label: string;
	date: Date;
	tasks: Task[];
}

const DAY_MS = 24 * 60 * 60 * 1000;

function labelFor(key: string, todayKey: string, tz?: string | null): string {
	const todayStart = dayStartUtcInTz(todayKey, tz);
	const target = dayStartUtcInTz(key, tz);
	const diff = Math.round((target.getTime() - todayStart.getTime()) / DAY_MS);
	const tr = get(t);
	if (diff === 0) return tr('common.today');
	if (diff === 1) return tr('common.tomorrow');
	if (diff === -1) return tr('common.yesterday');
	const lc = get(locale) ?? 'en';
	return target.toLocaleDateString(lc === 'ru' ? 'ru-RU' : 'en-US', {
		timeZone: tz || undefined,
		weekday: 'short',
		month: 'short',
		day: 'numeric'
	});
}

export function groupByCompletedDay(
	tasks: Task[],
	tz?: string | null,
	now: Date = new Date()
): DayGroup[] {
	const buckets = new Map<string, { date: Date; tasks: Task[] }>();
	for (const t of tasks) {
		if (!t.completedAt) continue;
		const d = new Date(t.completedAt);
		const key = dayKeyInTz(d, tz);
		const bucket = buckets.get(key);
		if (bucket) bucket.tasks.push(t);
		else buckets.set(key, { date: dayStartUtcInTz(key, tz), tasks: [t] });
	}
	const todayKey = dayKeyInTz(now, tz);
	return [...buckets.entries()]
		.sort(([a], [b]) => (a > b ? -1 : a < b ? 1 : 0))
		.map(([key, v]) => ({
			dayKey: key,
			label: labelFor(key, todayKey, tz),
			date: v.date,
			tasks: v.tasks
		}));
}

export function groupByDay(tasks: Task[], tz?: string | null, now: Date = new Date()): DayGroup[] {
	const buckets = new Map<string, { date: Date; tasks: Task[] }>();
	const noDate: Task[] = [];
	for (const t of tasks) {
		if (!t.dueAt) {
			noDate.push(t);
			continue;
		}
		const d = new Date(t.dueAt);
		const key = dayKeyInTz(d, tz);
		const bucket = buckets.get(key);
		if (bucket) bucket.tasks.push(t);
		else buckets.set(key, { date: dayStartUtcInTz(key, tz), tasks: [t] });
	}
	const todayKey = dayKeyInTz(now, tz);
	const groups: DayGroup[] = [...buckets.entries()]
		.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
		.map(([key, v]) => ({
			dayKey: key,
			label: labelFor(key, todayKey, tz),
			date: v.date,
			tasks: v.tasks
		}));
	if (noDate.length) {
		groups.push({
			dayKey: 'no-date',
			label: get(t)('common.noDate'),
			date: new Date(0),
			tasks: noDate
		});
	}
	return groups;
}

// groupTreeByDay buckets whole task subtrees by their root's due date, instead
// of each task's own due date. This keeps a subtask nested under its parent's
// day group even when the subtask itself has no due date (or one that falls
// on a different day / outside the fetched range) — e.g. the /week view,
// where subtasks are fetched regardless of their own schedule so they stay
// visible alongside a parent that belongs to the week.
export function groupTreeByDay(
	roots: TaskNode[],
	tz?: string | null,
	now: Date = new Date()
): DayGroup[] {
	const buckets = new Map<string, { date: Date; tasks: Task[] }>();
	const noDate: Task[] = [];
	for (const root of roots) {
		const subtree = flattenTree([root]);
		if (!root.task.dueAt) {
			noDate.push(...subtree);
			continue;
		}
		const d = new Date(root.task.dueAt);
		const key = dayKeyInTz(d, tz);
		const bucket = buckets.get(key);
		if (bucket) bucket.tasks.push(...subtree);
		else buckets.set(key, { date: dayStartUtcInTz(key, tz), tasks: subtree });
	}
	const todayKey = dayKeyInTz(now, tz);
	const groups: DayGroup[] = [...buckets.entries()]
		.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
		.map(([key, v]) => ({
			dayKey: key,
			label: labelFor(key, todayKey, tz),
			date: v.date,
			tasks: v.tasks
		}));
	if (noDate.length) {
		groups.push({
			dayKey: 'no-date',
			label: get(t)('common.noDate'),
			date: new Date(0),
			tasks: noDate
		});
	}
	return groups;
}
