import type { ApiClient } from '$lib/api/client';
import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
import { views } from '$lib/api/endpoints/views';
import type { Project, Task } from '$lib/api/types';
import { distinctProjectIds } from '$lib/stores/todayProjects.svelte';
import { foldCase, type RecentEntry } from '$lib/utils/quickSwitcher';
import { ApiError } from '$lib/api/errors';

const RECENT_LIMIT = 3;

/** One row the panel's destination picker can select. */
export interface DestinationItem {
	/** Selection value: empty for the Inbox, `task:<id>` for a parent task, a project id otherwise. */
	value: string;
	title: string;
}

/** Destination rows under one heading; an empty label renders the rows unlabeled. */
export interface DestinationGroup {
	/** Stable identity for keyed rendering. */
	id: string;
	label: string;
	items: DestinationItem[];
}

/** The groups that survive `query`, dropping any group left without rows. */
export function filterDestinationGroups(
	groups: readonly DestinationGroup[],
	query: string
): DestinationGroup[] {
	const q = foldCase(query.trim());
	return groups
		.map((group) => ({
			...group,
			items: q ? group.items.filter((item) => foldCase(item.title).includes(q)) : group.items
		}))
		.filter((group) => group.items.length > 0);
}

export function groupPanelProjects(
	projects: readonly Project[],
	history: readonly RecentEntry[],
	todayIds: readonly number[]
) {
	const byId = new Map(projects.map((project) => [project.id, project]));
	const available = (ids: Iterable<number>) =>
		Array.from(new Set(ids)).flatMap((id) => {
			const project = byId.get(id);
			return project ? [project] : [];
		});
	const recent = available(
		history.flatMap((entry) => {
			if (entry.kind === 'project') return [entry.id];
			if (entry.kind === 'task' && typeof entry.projectId === 'number') return [entry.projectId];
			return [];
		})
	).slice(0, RECENT_LIMIT);
	const used = new Set(recent.map(({ id }) => id));
	const today = available(todayIds).filter(({ id }) => !used.has(id));
	for (const { id } of today) used.add(id);
	return { recent, today, other: projects.filter(({ id }) => !used.has(id)) };
}

export async function loadPanelTodayProjects(
	client: ApiClient,
	contextId?: number
): Promise<number[]> {
	const overdue: Task[] = [];
	const today: Task[] = [];
	let offset = 0;
	while (true) {
		const bundle = await views
			.today(client, offset ? { contextId, offset } : { contextId })
			.catch((error) => {
				if (offset === 0) throw error;
				return null; // An offline cache may have the first page only.
			});
		if (!bundle) break;
		overdue.push(...bundle.overdue.items);
		today.push(...bundle.today.items);
		const count = Math.max(bundle.overdue.items.length, bundle.today.items.length);
		offset += count;
		if (!count || offset >= Math.max(bundle.overdue.total, bundle.today.total)) break;
	}
	return distinctProjectIds([...overdue, ...today]);
}

export async function loadPanelRecentTasks(
	client: ApiClient,
	history: readonly RecentEntry[],
	projects: readonly Project[],
	publicView: boolean
): Promise<Task[]> {
	const ids = [
		...new Set(history.filter(({ kind, id }) => kind === 'task' && id > 0).map(({ id }) => id))
	];
	const parents: Task[] = [];
	const projectsById = new Map(projects.map((project) => [project.id, project]));
	const requests = new Map<number, Promise<Task>>();
	function getTask(id: number): Promise<Task> {
		const cached = requests.get(id);
		if (cached) return cached;
		const request = tasksApi.get(client, id);
		requests.set(id, request);
		return request;
	}

	async function eligible(id: number): Promise<Task | null> {
		const task = await getTask(id);
		const project = task.projectId === null ? null : projectsById.get(task.projectId);
		if (task.inboxId !== null || task.status !== 'open' || project?.status === 'completed')
			return null;
		if (!publicView) return task;
		if (task.isPrivate || (task.projectId !== null && (!project || project.isPrivate))) return null;
		// In Public view, even a public child can belong to a hidden parent.
		const seen = new Set([id]);
		let ancestorId = task.parentId;
		while (ancestorId !== null && !seen.has(ancestorId)) {
			seen.add(ancestorId);
			const ancestor = await getTask(ancestorId);
			if (ancestor.isPrivate) return null;
			ancestorId = ancestor.parentId;
		}
		return task;
	}

	while (ids.length > 0 && parents.length < RECENT_LIMIT) {
		const results = await Promise.allSettled(
			ids.splice(0, RECENT_LIMIT - parents.length).map(eligible)
		);
		for (const result of results) {
			if (result.status === 'fulfilled' && result.value) parents.push(result.value);
		}
		// Backfill missing/deleted entries, but avoid a request storm on connection errors.
		if (
			results.every(
				(result) =>
					result.status === 'rejected' &&
					!(result.reason instanceof ApiError && result.reason.status === 404)
			)
		)
			break;
	}
	return parents;
}
