// Most-recently-opened tasks and projects, kept client-side for the quick
// switcher (⌘/Ctrl+P).
//
// One list for both kinds, so "most recent first" means the same thing across
// them. Each entry carries a snapshot of the title, label names and owning
// project: the switcher shows the recents the instant it opens — before any
// request, and with no network at all — and filters them locally while the
// search is in flight.
// The snapshot is refreshed every time the page is opened again, and a search
// answer that names the same row replaces it on screen.
//
// Device-local (localStorage) for the same reason the project pickers' MRU is: a
// navigation habit, not workspace data worth a server round-trip.

import type { RecentEntry, SwitcherKind } from '$lib/utils/quickSwitcher';

const STORAGE_KEY = 'turboist:recentItems';

/** How many entries are remembered. */
export const RECENT_ITEMS_MEMORY = 30;

/** How many the switcher shows for an empty query. */
export const RECENT_ITEMS_SHOWN = 8;

export function recentItemsWorkspaceKey(instance: string, userId: number): string {
	return `${STORAGE_KEY}:${userId}:${instance}`;
}

function limitEntries(entries: RecentEntry[], key: string | null): RecentEntry[] {
	if (key === STORAGE_KEY) return entries.slice(0, RECENT_ITEMS_MEMORY);
	const count = { project: 0, task: 0 };
	return entries.filter(({ kind }) => count[kind]++ < RECENT_ITEMS_MEMORY);
}

/** Optional project fields, so an entry stored before they existed still loads. */
function hasValidProject(e: Record<string, unknown>): boolean {
	const id = e.projectId;
	const title = e.projectTitle;
	const validId =
		id === undefined || id === null || (typeof id === 'number' && Number.isFinite(id));
	return validId && (title === undefined || typeof title === 'string');
}

function isEntry(v: unknown): v is RecentEntry {
	if (!v || typeof v !== 'object') return false;
	const e = v as Record<string, unknown>;
	return (
		(e.kind === 'task' || e.kind === 'project') &&
		typeof e.id === 'number' &&
		Number.isFinite(e.id) &&
		typeof e.title === 'string' &&
		Array.isArray(e.labels) &&
		e.labels.every((l) => typeof l === 'string') &&
		hasValidProject(e)
	);
}

export function readRecentItems(key: string = STORAGE_KEY): RecentEntry[] {
	if (typeof localStorage === 'undefined') return [];
	try {
		const raw = localStorage.getItem(key);
		if (!raw) return [];
		const parsed: unknown = JSON.parse(raw);
		if (!Array.isArray(parsed)) return [];
		return limitEntries(parsed.filter(isEntry), key);
	} catch {
		return [];
	}
}

export interface RecentTaskSnapshot {
	id: number;
	title: string;
	labels?: readonly { name: string }[];
	/** The owning project; `null` means the task has none, absent means unknown. */
	projectId?: number | null;
	/** The project title at the time of remembering, shown when the project is gone. */
	projectTitle?: string | null;
}

export function taskToRecentEntry(task: RecentTaskSnapshot): RecentEntry {
	const entry: RecentEntry = {
		kind: 'task',
		id: task.id,
		title: task.title,
		labels: (task.labels ?? []).map((l) => l.name)
	};
	if (task.projectId !== undefined) entry.projectId = task.projectId;
	if (task.projectTitle) entry.projectTitle = task.projectTitle;
	return entry;
}

function sameEntry(a: RecentEntry, b: RecentEntry): boolean {
	return (
		a.kind === b.kind &&
		a.id === b.id &&
		a.title === b.title &&
		a.labels.join('\n') === b.labels.join('\n') &&
		a.projectId === b.projectId &&
		a.projectTitle === b.projectTitle
	);
}

function prependRecentEntry(
	entries: RecentEntry[],
	entry: RecentEntry,
	key: string | null
): RecentEntry[] | null {
	if (!Number.isFinite(entry.id)) return null;
	const known = entries.find((e) => e.kind === entry.kind && e.id === entry.id);
	const snapshot: RecentEntry = {
		kind: entry.kind,
		id: entry.id,
		title: entry.title,
		labels: [...entry.labels]
	};
	// A caller that does not know the project (an older build, or a code path
	// that only holds the title) keeps what was remembered before.
	const projectId = entry.projectId !== undefined ? entry.projectId : known?.projectId;
	const projectTitle = entry.projectTitle || known?.projectTitle;
	if (projectId !== undefined) snapshot.projectId = projectId;
	if (projectTitle !== undefined) snapshot.projectTitle = projectTitle;
	const first = entries[0];
	if (first && sameEntry(first, snapshot)) {
		return null;
	}
	const next = [
		snapshot,
		...entries.filter((e) => !(e.kind === snapshot.kind && e.id === snapshot.id))
	];
	return limitEntries(next, key);
}

/** Update a workspace's persisted recent-items list from another window (e.g. Quick Add panel). */
export function visitRecentItemInStorage(key: string, entry: RecentEntry): void {
	if (typeof localStorage === 'undefined') return;
	const next = prependRecentEntry(readRecentItems(key), entry, key);
	if (!next) return;
	try {
		localStorage.setItem(key, JSON.stringify(next));
	} catch {
		// ignore (quota / disabled storage)
	}
}

class RecentItemsStore {
	private key: string | null = STORAGE_KEY;

	/** Most recent first. */
	entries = $state<RecentEntry[]>(readRecentItems());

	/** Record that the user opened a task or project; moves it to the front. */
	visit(entry: RecentEntry): void {
		const next = prependRecentEntry(this.entries, entry, this.key);
		if (!next) return;
		this.entries = next;
		this.persist();
	}

	visitTask(task: RecentTaskSnapshot): void {
		this.visit(taskToRecentEntry(task));
	}

	reload(): void {
		if (
			this.key === null ||
			typeof localStorage === 'undefined' ||
			typeof localStorage.getItem !== 'function'
		) {
			return;
		}
		this.entries = readRecentItems(this.key);
	}

	/** Drop an entry whose row is gone (deleted, or not found when opened). */
	forget(kind: SwitcherKind, id: number): void {
		const next = this.entries.filter((e) => !(e.kind === kind && e.id === id));
		if (next.length === this.entries.length) return;
		this.entries = next;
		this.persist();
	}

	clear(): void {
		this.entries = [];
		this.persist();
	}

	private persist(): void {
		if (this.key === null || typeof localStorage === 'undefined') return;
		try {
			localStorage.setItem(this.key, JSON.stringify(this.entries));
		} catch {
			// ignore (quota / disabled storage)
		}
	}

	useStorageKey(key: string | null): void {
		if (key === this.key) return;
		this.key = key;
		this.entries = key ? readRecentItems(key) : [];
	}
}

export const recentItemsStore = new RecentItemsStore();
