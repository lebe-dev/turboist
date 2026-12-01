import type { DayPart, Task } from '../api/types';

export interface TaskNode {
	task: Task;
	children: TaskNode[];
}

/**
 * Build a tree of tasks from a flat list using `parentId` links.
 * Sibling order is preserved as encountered in the input. Tasks whose
 * `parentId` does not resolve in the input are treated as roots so that
 * partial fetches still render coherently.
 */
export function buildTree(tasks: Task[]): TaskNode[] {
	const byId = new Map<number, TaskNode>();
	for (const task of tasks) {
		byId.set(task.id, { task, children: [] });
	}

	const roots: TaskNode[] = [];
	for (const task of tasks) {
		const node = byId.get(task.id)!;
		if (task.parentId !== null && byId.has(task.parentId)) {
			byId.get(task.parentId)!.children.push(node);
		} else {
			roots.push(node);
		}
	}

	return roots;
}

/**
 * Split a flat task list into two buckets based on the completion status of
 * each task's top-most ancestor in the same list. Descendants of a completed
 * root go to `done`; everything else stays in `open` (so completed children
 * under an open parent are still rendered inline by their parent's tree).
 */
export function splitByRootCompletion(items: Task[]): { open: Task[]; done: Task[] } {
	const byId = new Map(items.map((t) => [t.id, t] as const));
	const open: Task[] = [];
	const done: Task[] = [];
	for (const task of items) {
		let root = task;
		while (root.parentId !== null && byId.has(root.parentId)) {
			root = byId.get(root.parentId)!;
		}
		if (root.status === 'completed') done.push(task);
		else open.push(task);
	}
	return { open, done };
}

/**
 * Whether `task` itself or any of its ancestors present in `items` satisfies
 * `pred`. Views that pull in a matched task's whole subtree (the week view) use
 * it as their `belongs` predicate: a subtask is in the list on its parent's
 * behalf, so judging it on its own membership would evict it on the first edit.
 * An ancestor missing from `items` ends the walk — a partial fetch never
 * promotes a task to belonging.
 */
export function matchesSelfOrAncestor(
	task: Task,
	items: Task[],
	pred: (t: Task) => boolean
): boolean {
	const byId = new Map(items.map((t) => [t.id, t] as const));
	const seen = new Set<number>();
	let current: Task | undefined = task;
	while (current && !seen.has(current.id)) {
		seen.add(current.id);
		if (pred(current)) return true;
		current = current.parentId !== null ? byId.get(current.parentId) : undefined;
	}
	return false;
}

export function flattenTree(nodes: TaskNode[]): Task[] {
	const out: Task[] = [];
	const walk = (list: TaskNode[]) => {
		for (const n of list) {
			out.push(n.task);
			if (n.children.length) walk(n.children);
		}
	};
	walk(nodes);
	return out;
}

/**
 * Collect `rootId` together with every descendant present in `items`, parents
 * before their children. Used by views that mirror a server-side cascade (delete,
 * park in backlog, plan for the week) and have to move or drop a whole subtree at
 * once. Returns an empty array when the root itself is not in the list.
 */
export function collectSubtree(items: Task[], rootId: number): Task[] {
	const root = items.find((t) => t.id === rootId);
	if (!root) return [];
	const childrenOf = new Map<number, Task[]>();
	for (const task of items) {
		if (task.parentId === null) continue;
		const siblings = childrenOf.get(task.parentId);
		if (siblings) siblings.push(task);
		else childrenOf.set(task.parentId, [task]);
	}
	const out: Task[] = [];
	const seen = new Set<number>();
	const walk = (task: Task) => {
		if (seen.has(task.id)) return;
		seen.add(task.id);
		out.push(task);
		for (const child of childrenOf.get(task.id) ?? []) walk(child);
	};
	walk(root);
	return out;
}

/**
 * The open descendants of `rootId` that a move of the root to `part` has to carry
 * along: everything under it that is not already in that phase. Finished
 * subtasks stay where they were.
 */
export function descendantsToRepart(items: Task[], rootId: number, part: DayPart): Task[] {
	return collectSubtree(items, rootId).filter(
		(x) => x.id !== rootId && x.status === 'open' && (x.dayPart ?? 'none') !== part
	);
}

/**
 * The open descendants of `rootId` that a move of the root to another day has to
 * carry along: the whole subtree, at any depth. Finished subtasks keep the days
 * they were completed on.
 */
export function descendantsToReschedule(items: Task[], rootId: number): Task[] {
	return collectSubtree(items, rootId).filter((x) => x.id !== rootId && x.status === 'open');
}
