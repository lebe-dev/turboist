import { describe, expect, it } from 'vitest';
import {
	buildTree,
	collectSubtree,
	descendantsToRepart,
	descendantsToReschedule,
	flattenTree,
	matchesSelfOrAncestor,
	splitByRootCompletion
} from './taskTree';
import type { Task, TaskStatus } from '../api/types';

function task(
	id: number,
	parentId: number | null = null,
	status: TaskStatus = 'open',
	title = `t${id}`
): Task {
	return {
		id,
		title,
		description: '',
		inboxId: null,
		contextId: null,
		projectId: null,
		sectionId: null,
		parentId,
		priority: 'no-priority',
		status,
		dueAt: null,
		dueHasTime: false,
		deadlineAt: null,
		deadlineHasTime: false,
		dayPart: 'none',
		planState: 'none',
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		isComplex: false,
		completedAt: null,
		recurrenceRule: null,
		sourceTaskId: null,
		postponeCount: 0,
		autoSortedAt: null,
		autoSortUndecidedAt: null,
		blockedByCount: 0,
		relationCount: 0,
		labels: [],
		url: '',
		createdAt: '',
		updatedAt: ''
	};
}

describe('buildTree', () => {
	it('returns empty roots for empty input', () => {
		expect(buildTree([])).toEqual([]);
	});

	it('builds a flat tree when all tasks are roots', () => {
		const tree = buildTree([task(1), task(2), task(3)]);
		expect(tree.map((n) => n.task.id)).toEqual([1, 2, 3]);
		expect(tree.every((n) => n.children.length === 0)).toBe(true);
	});

	it('nests children under parents and preserves input order', () => {
		const tree = buildTree([task(1), task(2, 1), task(3, 1), task(4, 2), task(5)]);
		expect(tree.map((n) => n.task.id)).toEqual([1, 5]);
		expect(tree[0].children.map((n) => n.task.id)).toEqual([2, 3]);
		expect(tree[0].children[0].children.map((n) => n.task.id)).toEqual([4]);
	});

	it('treats orphaned children (unknown parent) as roots', () => {
		const tree = buildTree([task(2, 99), task(3)]);
		expect(tree.map((n) => n.task.id)).toEqual([2, 3]);
	});
});

describe('flattenTree', () => {
	it('returns tasks in depth-first order', () => {
		const tree = buildTree([task(1), task(2, 1), task(3, 2), task(4, 1), task(5)]);
		expect(flattenTree(tree).map((t) => t.id)).toEqual([1, 2, 3, 4, 5]);
	});
});

describe('splitByRootCompletion', () => {
	it('moves descendants of a completed root into done', () => {
		const items = [
			task(1, null, 'completed'),
			task(2, 1, 'open'), // child of completed root
			task(3, 2, 'open') // grand-child of completed root
		];
		const { open, done } = splitByRootCompletion(items);
		expect(open.map((t) => t.id)).toEqual([]);
		expect(done.map((t) => t.id)).toEqual([1, 2, 3]);
	});

	it('keeps completed children of an open root in open', () => {
		const items = [
			task(1, null, 'open'),
			task(2, 1, 'completed'), // completed child under open root → still open bucket
			task(3, null, 'open')
		];
		const { open, done } = splitByRootCompletion(items);
		expect(open.map((t) => t.id)).toEqual([1, 2, 3]);
		expect(done).toEqual([]);
	});

	it('treats tasks with unknown parentId as roots', () => {
		const items = [
			task(2, 99, 'completed'), // parent 99 not in input → 2 is its own root
			task(3, 99, 'open') // parent 99 not in input → 3 is its own root
		];
		const { open, done } = splitByRootCompletion(items);
		expect(open.map((t) => t.id)).toEqual([3]);
		expect(done.map((t) => t.id)).toEqual([2]);
	});

	it('returns empty buckets for empty input', () => {
		expect(splitByRootCompletion([])).toEqual({ open: [], done: [] });
	});
});

describe('matchesSelfOrAncestor', () => {
	const planned = (t: Task) => t.planState === 'week';

	it('matches the task itself', () => {
		const t = { ...task(1), planState: 'week' as const };
		expect(matchesSelfOrAncestor(t, [t], planned)).toBe(true);
	});

	it('matches through a chain of ancestors', () => {
		const root = { ...task(1), planState: 'week' as const };
		const child = task(2, 1);
		const grandchild = task(3, 2);
		const items = [root, child, grandchild];
		expect(matchesSelfOrAncestor(child, items, planned)).toBe(true);
		expect(matchesSelfOrAncestor(grandchild, items, planned)).toBe(true);
	});

	it('returns false when neither the task nor any ancestor matches', () => {
		const items = [task(1), task(2, 1)];
		expect(matchesSelfOrAncestor(items[1], items, planned)).toBe(false);
	});

	it('stops at an ancestor missing from the list', () => {
		const orphan = task(2, 99);
		expect(matchesSelfOrAncestor(orphan, [orphan], planned)).toBe(false);
	});

	it('terminates on a parent cycle', () => {
		const a = task(1, 2);
		const b = task(2, 1);
		expect(matchesSelfOrAncestor(a, [a, b], planned)).toBe(false);
	});
});

describe('collectSubtree', () => {
	const t = (id: number, parentId: number | null): Task =>
		({ id, parentId, title: `t${id}` }) as Task;

	it('returns the root followed by its descendants at any depth', () => {
		const items = [t(1, null), t(2, 1), t(3, 2), t(4, null)];
		expect(collectSubtree(items, 1).map((x) => x.id)).toEqual([1, 2, 3]);
	});

	it('finds descendants listed before their parent', () => {
		const items = [t(3, 2), t(2, 1), t(1, null)];
		expect(collectSubtree(items, 1).map((x) => x.id)).toEqual([1, 2, 3]);
	});

	it('returns an empty list when the root is absent', () => {
		expect(collectSubtree([t(2, 1)], 1)).toEqual([]);
	});
});

describe('descendantsToRepart', () => {
	const t = (
		id: number,
		parentId: number | null,
		dayPart: Task['dayPart'] = 'none',
		status: TaskStatus = 'open'
	): Task => ({ id, parentId, dayPart, status, title: `t${id}` }) as Task;

	it('picks open descendants at any depth that are in another phase', () => {
		const items = [t(1, null, 'morning'), t(2, 1, 'morning'), t(3, 2, 'evening'), t(4, null)];
		expect(descendantsToRepart(items, 1, 'afternoon').map((x) => x.id)).toEqual([2, 3]);
	});

	it('skips descendants already in the target phase and finished ones', () => {
		const items = [t(1, null), t(2, 1, 'evening'), t(3, 1, 'none', 'completed'), t(4, 1)];
		expect(descendantsToRepart(items, 1, 'evening').map((x) => x.id)).toEqual([4]);
	});

	it('reads a missing phase as none', () => {
		const items = [t(1, null, 'morning'), { ...t(2, 1), dayPart: undefined } as unknown as Task];
		expect(descendantsToRepart(items, 1, 'none')).toEqual([]);
	});
});

describe('descendantsToReschedule', () => {
	const t = (id: number, parentId: number | null, status: TaskStatus = 'open'): Task =>
		({ id, parentId, status, title: `t${id}` }) as Task;

	it('picks every open descendant at any depth, wherever it is currently dated', () => {
		const items = [t(1, null), t(2, 1), t(3, 2), t(4, null)];
		expect(descendantsToReschedule(items, 1).map((x) => x.id)).toEqual([2, 3]);
	});

	it('leaves finished subtasks on the day they were completed', () => {
		const items = [t(1, null), t(2, 1, 'completed'), t(3, 1)];
		expect(descendantsToReschedule(items, 1).map((x) => x.id)).toEqual([3]);
	});
});
