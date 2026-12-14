import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '$lib/api/errors';
import type { Label, Task } from '$lib/api/types';
vi.mock('$lib/api/client', async (importOriginal) => ({
	...(await importOriginal<typeof import('$lib/api/client')>()),
	getApiClient: () => ({})
}));
vi.mock('svelte-sonner', () => ({
	toast: { error: vi.fn(), success: vi.fn(), info: vi.fn(), warning: vi.fn(), custom: vi.fn() }
}));
vi.mock('$lib/api/endpoints/tasks', async (importOriginal) => {
	const actual = await importOriginal<typeof import('$lib/api/endpoints/tasks')>();
	return {
		...actual,
		tasks: {
			...actual.tasks,
			complete: vi.fn(),
			uncomplete: vi.fn(),
			move: vi.fn(),
			update: vi.fn()
		}
	};
});

import { toast } from 'svelte-sonner';
import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
import { appSettingsStore } from '$lib/stores/appSettings.svelte';
import {
	describeCompleteError,
	describeError,
	duplicateTask,
	hasTitleCounter,
	isBlocked,
	type ListMutator,
	moveTaskToProject,
	removeTaskLabel,
	taskToJson,
	toggleComplete,
	tomorrowDuplicateDue,
	updateTaskFields
} from './taskActions';

describe('describeError', () => {
	it('returns the ApiError message when present', () => {
		const err = new ApiError('validation_failed', 'Title is required', 422);
		expect(describeError(err, 'Fallback')).toBe('Title is required');
	});

	it('falls back when the ApiError has an empty message', () => {
		const err = new ApiError('internal_error', '', 500);
		expect(describeError(err, 'Fallback')).toBe('Fallback');
	});

	it('explains a write the Today lock refused instead of the backend wording', () => {
		const err = new ApiError(
			'today_locked',
			'today is locked to the projects already planned for it',
			409,
			{
				lockedUntil: '2026-11-11T21:00:00.000Z',
				projectId: 4
			}
		);
		expect(describeError(err, 'Fallback')).toBe(
			'Until midnight, today takes only today’s projects and this week’s tasks. Pick another day.'
		);
	});

	it('explains a write the Week lock refused instead of the backend wording', () => {
		const err = new ApiError('week_locked', 'week is locked', 409, {
			until: '2026-11-16T00:00:00.000Z',
			projectId: 4
		});
		expect(describeError(err, 'Fallback')).toBe(
			'This week is locked to planned projects. Pick next week or an exempt project.'
		);
	});

	it('explains a write the project work lock refused instead of the backend wording', () => {
		const err = new ApiError('project_locked', 'project is locked', 409, {
			until: '2026-12-25T00:00:00.000Z',
			projectId: 4
		});
		expect(describeError(err, 'Fallback')).toBe(
			'This project is locked: scheduling and weekly planning are disabled.'
		);
	});

	it('returns the message of a generic Error', () => {
		expect(describeError(new Error('boom'), 'Fallback')).toBe('boom');
	});

	it('returns the fallback for non-Error values', () => {
		expect(describeError('string thrown', 'Fallback')).toBe('Fallback');
		expect(describeError(undefined, 'Fallback')).toBe('Fallback');
		expect(describeError(null, 'Fallback')).toBe('Fallback');
		expect(describeError({ code: 'x' }, 'Fallback')).toBe('Fallback');
	});

	it('maps the offline_unsupported code to the localized message, ignoring the raw text', () => {
		const err = new ApiError('offline_unsupported', 'action unavailable offline', 0);
		expect(describeError(err, 'Fallback')).toBe('Unavailable offline');
	});

	it('maps a status-0 network error / timeout to the localized needs-connection message', () => {
		// WebKit surfaces a raw "Load failed"; the offline layer already tried (and
		// missed) the cache, so the user should see a clear message, not that text.
		expect(describeError(new ApiError('network_error', 'Load failed', 0), 'Fallback')).toBe(
			"No connection — this page hasn't been opened online yet, so there's nothing cached to show."
		);
		expect(describeError(new ApiError('timeout', 'request timed out', 0), 'Fallback')).toBe(
			"No connection — this page hasn't been opened online yet, so there's nothing cached to show."
		);
	});

	it('does not treat a real HTTP error carrying status 0-like codes as offline', () => {
		// A 5xx with a message must still surface its own message, not the offline one.
		const err = new ApiError('internal_error', 'server exploded', 500);
		expect(describeError(err, 'Fallback')).toBe('server exploded');
	});
});

describe('describeError task_blocked', () => {
	// The client normally refuses before sending, so a 409 here means a stale view —
	// it must still read as a localized message, not the backend's English text.
	it('maps the task_blocked code to the localized message', () => {
		const err = new ApiError('task_blocked', 'task is blocked by an incomplete task', 409);
		expect(describeError(err, 'Fallback')).toBe(
			'Cannot complete: this task is blocked by an unfinished task'
		);
	});
});

describe('describeCompleteError', () => {
	const locked = () =>
		new ApiError('today_locked', 'today is locked to the projects already planned for it', 409, {
			lockedUntil: '2026-11-11T21:00:00.000Z',
			projectId: 4
		});

	it('explains a completion the Today lock refused in terms of finishing work', () => {
		expect(describeCompleteError(locked(), 'Fallback')).toBe(
			'Until midnight, only the work of today’s projects can be finished.'
		);
	});

	it('explains a completion the Week lock refused in terms of finishing work', () => {
		const err = new ApiError('week_locked', 'week is locked', 409);
		expect(describeCompleteError(err, 'Fallback')).toBe(
			'This week is locked: only tasks from planned or exempt projects can be completed.'
		);
	});

	it('explains a completion the project work lock refused in terms of finishing work', () => {
		const err = new ApiError('project_locked', 'project is locked', 409);
		expect(describeCompleteError(err, 'Fallback')).toBe(
			'This project is locked: tasks cannot be completed until the lock ends.'
		);
	});

	it('leaves every other failure to the shared mapping', () => {
		expect(describeCompleteError(new ApiError('task_blocked', 'blocked', 409), 'Fallback')).toBe(
			'Cannot complete: this task is blocked by an unfinished task'
		);
		expect(describeCompleteError(new Error('boom'), 'Fallback')).toBe('boom');
	});
});

describe('toggleComplete', () => {
	const mutator = (): ListMutator => ({ replace: vi.fn(), remove: vi.fn() });

	beforeEach(() => {
		vi.clearAllMocks();
	});

	function task(extra: Partial<Task> = {}): Task {
		return { id: 1, status: 'open', blockedByCount: 0, relationCount: 0, ...extra } as Task;
	}

	const locked = () =>
		new ApiError('today_locked', 'today is locked to the projects already planned for it', 409, {
			lockedUntil: '2026-11-11T21:00:00.000Z',
			projectId: 4
		});

	it('explains a completion the Today lock refused in the finishing sentence', async () => {
		vi.mocked(tasksApi.complete).mockRejectedValue(locked());
		const list = mutator();

		await toggleComplete(task(), list);

		expect(toast.error).toHaveBeenCalledWith(
			'Until midnight, only the work of today’s projects can be finished.'
		);
		expect(list.remove).not.toHaveBeenCalled();
	});

	it('keeps the scheduling sentence for a reopening the Today lock refused', async () => {
		vi.mocked(tasksApi.uncomplete).mockRejectedValue(locked());

		await toggleComplete(task({ status: 'completed' }), mutator());

		expect(toast.error).toHaveBeenCalledWith(
			'Until midnight, today takes only today’s projects and this week’s tasks. Pick another day.'
		);
	});

	it('still reports a task whose blockers appeared after the view was loaded', async () => {
		vi.mocked(tasksApi.complete).mockRejectedValue(
			new ApiError('task_blocked', 'task is blocked by an incomplete task', 409)
		);

		await toggleComplete(task(), mutator());

		expect(toast.error).toHaveBeenCalledWith(
			'Cannot complete: this task is blocked by an unfinished task'
		);
	});

	it('completes a task the lock allows and takes it off the list', async () => {
		vi.mocked(tasksApi.complete).mockResolvedValue(task({ status: 'completed' }));
		const list = mutator();

		await toggleComplete(task(), list);

		expect(tasksApi.complete).toHaveBeenCalledWith(expect.anything(), 1, undefined);
		expect(list.remove).toHaveBeenCalledWith(1);
		expect(toast.error).not.toHaveBeenCalled();
	});
});

describe('moveTaskToProject into a completed project', () => {
	const mutator = (): ListMutator => ({ replace: vi.fn(), remove: vi.fn() });

	beforeEach(() => {
		vi.clearAllMocks();
	});

	function task(): Task {
		return {
			id: 1,
			status: 'open',
			projectId: 2,
			sectionId: null,
			blockedByCount: 0,
			relationCount: 0
		} as Task;
	}

	it('keeps the move when the Today lock refuses the follow-up completion', async () => {
		vi.mocked(tasksApi.move).mockResolvedValue({ ...task(), projectId: 9 });
		vi.mocked(tasksApi.complete).mockRejectedValue(
			new ApiError('today_locked', 'today is locked to the projects already planned for it', 409)
		);
		const list = mutator();

		await moveTaskToProject(task(), 1, 9, list, { projectCompleted: true, projectName: 'Done' });

		expect(tasksApi.move).toHaveBeenCalledOnce();
		expect(list.replace).toHaveBeenCalledOnce();
		expect(toast.warning).toHaveBeenCalledWith(
			'Moved, but not completed: until midnight only today’s projects can be finished'
		);
		expect(toast.error).not.toHaveBeenCalled();
	});

	it('still reports any other failure of the follow-up completion as the move failing', async () => {
		vi.mocked(tasksApi.move).mockResolvedValue({ ...task(), projectId: 9 });
		vi.mocked(tasksApi.complete).mockRejectedValue(
			new ApiError('internal_error', 'server exploded', 500)
		);
		const list = mutator();

		await moveTaskToProject(task(), 1, 9, list, { projectCompleted: true });

		expect(toast.error).toHaveBeenCalledWith('server exploded');
		expect(list.replace).not.toHaveBeenCalled();
	});
});

describe('isBlocked', () => {
	function task(extra: Partial<Task>): Task {
		return { id: 1, blockedByCount: 0, relationCount: 0, ...extra } as Task;
	}

	it('is true when at least one open task blocks it', () => {
		expect(isBlocked(task({ blockedByCount: 1 }))).toBe(true);
		expect(isBlocked(task({ blockedByCount: 3 }))).toBe(true);
	});

	it('is false with no open blockers, even when relations exist', () => {
		expect(isBlocked(task({ blockedByCount: 0, relationCount: 4 }))).toBe(false);
	});

	// A Task synthesized from a pre-upgrade offline-cache entry has no count at all;
	// treating that as blocked would wedge the checkbox for every such task.
	it('is false when the field is absent (older cached shape)', () => {
		expect(isBlocked({ id: 1 } as Task)).toBe(false);
	});
});

describe('taskToJson', () => {
	const label = (id: number, name: string, description: string) =>
		({ id, name, description, color: 'blue', isFavourite: false, isPrivate: false }) as Label;
	const task = (
		id: number,
		parentId: number | null,
		title: string,
		description: string,
		labels: Label[] = []
	) => ({ id, parentId, title, description, labels, priority: 'high', status: 'open' }) as Task;

	it('copies title, description and an empty label list for a bare task', () => {
		expect(taskToJson(task(1, null, 'Root', ''), [])).toEqual({
			title: 'Root',
			description: '',
			labels: [],
			labelGlossary: []
		});
	});

	it('preserves the full nested subtree and sibling order without task metadata', () => {
		const root = task(1, null, 'Root', 'Root description');
		const first = task(2, 1, 'First', 'First description');
		const second = task(3, 1, 'Second', '');
		const grandchild = task(4, 2, 'Grandchild', 'Nested description');

		expect(taskToJson(root, [first, second, grandchild])).toEqual({
			title: 'Root',
			description: 'Root description',
			labels: [],
			subtasks: [
				{
					title: 'First',
					description: 'First description',
					labels: [],
					subtasks: [{ title: 'Grandchild', description: 'Nested description', labels: [] }]
				},
				{ title: 'Second', description: '', labels: [] }
			],
			labelGlossary: []
		});
	});

	it('names labels on every task and describes each one once in the root glossary', () => {
		const urgent = label(1, 'urgent', 'Must ship today');
		const backend = label(2, 'backend', '');
		const root = task(1, null, 'Root', '', [urgent]);
		const child = task(2, 1, 'Child', '', [backend, urgent]);

		const json = taskToJson(root, [child]);

		expect(json.labels).toEqual(['urgent']);
		expect(json.subtasks?.[0].labels).toEqual(['backend', 'urgent']);
		expect(json.labelGlossary).toEqual([
			{ name: 'backend', description: '' },
			{ name: 'urgent', description: 'Must ship today' }
		]);
		expect(Object.keys(json)).toEqual([
			'title',
			'description',
			'labels',
			'subtasks',
			'labelGlossary'
		]);
	});

	it('prefers the freshest known description over the one embedded in the task', () => {
		const stale = label(1, 'urgent', 'old text');
		const fresh = label(1, 'urgent', 'new text');

		expect(taskToJson(task(1, null, 'Root', '', [stale]), [], [fresh]).labelGlossary).toEqual([
			{ name: 'urgent', description: 'new text' }
		]);
	});
});

describe('hasTitleCounter', () => {
	it('detects a trailing number in parentheses', () => {
		expect(hasTitleCounter('Read a chapter (3)')).toBe(true);
		expect(hasTitleCounter('Run (12)')).toBe(true);
	});

	it('ignores titles without a trailing counter', () => {
		expect(hasTitleCounter('Read a chapter')).toBe(false);
		expect(hasTitleCounter('Read (3) chapters')).toBe(false);
		expect(hasTitleCounter('(3)')).toBe(false);
		expect(hasTitleCounter('Read (three)')).toBe(false);
	});
});

describe('tomorrowDuplicateDue', () => {
	const now = new Date('2026-11-08T10:00:00Z');

	it('puts an undated task on the start of tomorrow', () => {
		expect(tomorrowDuplicateDue(null, false, now, 'UTC')).toEqual({
			dueAt: '2026-11-09T00:00:00.000Z',
			dueHasTime: false
		});
	});

	it('keeps the time of day of a timed task', () => {
		expect(tomorrowDuplicateDue('2026-11-08T07:30:00.000Z', true, now, 'UTC')).toEqual({
			dueAt: '2026-11-09T07:30:00.000Z',
			dueHasTime: true
		});
	});

	it('reads the time of day in the configured timezone', () => {
		// 07:30 in Moscow (UTC+3) is 04:30 UTC; tomorrow Moscow day starts 2026-11-08T21:00Z.
		expect(tomorrowDuplicateDue('2026-11-08T04:30:00.000Z', true, now, 'Europe/Moscow')).toEqual({
			dueAt: '2026-11-09T04:30:00.000Z',
			dueHasTime: true
		});
	});
});

describe('duplicateTask', () => {
	const label = (id: number, name: string) =>
		({ id, name, description: '', color: 'blue', isFavourite: false, isPrivate: false }) as Label;
	const row = (id: number, title: string, parentId: number | null, labels: Label[]) =>
		({ id, title, parentId, labels }) as Task;

	// The server answers a duplicate with the copy and its subtasks inline. The row
	// handed to the list must carry the tags it came with: the list renders from
	// it directly, so dropping them reads as "the copy lost its tags".
	it('inserts the copy and its subtasks after the source, tags intact, in order', async () => {
		const tags = [label(1, 'engineer'), label(2, 'quality')];
		const created = {
			...row(10, 'Goal (2)', null, tags),
			subtasks: {
				items: [row(11, 'Review', 10, tags), row(12, 'Tests', 10, []), row(13, 'Docs', 10, tags)]
			}
		} as Task;
		const spy = vi.spyOn(tasksApi, 'duplicate').mockResolvedValue(created);
		const inserted: Array<{ after: number; task: Task }> = [];
		const mutator = {
			insertAfter: (after: number, task: Task) => inserted.push({ after, task })
		} as unknown as ListMutator;

		await duplicateTask(row(1, 'Goal', null, tags), mutator);

		expect(inserted.map((i) => [i.after, i.task.id])).toEqual([
			[1, 10],
			[10, 11],
			[11, 12],
			[12, 13]
		]);
		expect(inserted.map((i) => i.task.labels.map((l) => l.name))).toEqual([
			['engineer', 'quality'],
			['engineer', 'quality'],
			[],
			['engineer', 'quality']
		]);
		spy.mockRestore();
	});

	it('inserts nothing when the copy does not belong in the list on screen', async () => {
		const created = row(10, 'Goal (2)', null, []);
		const spy = vi.spyOn(tasksApi, 'duplicate').mockResolvedValue(created);
		const insertAfter = vi.fn();

		await duplicateTask(row(1, 'Goal', null, []), { insertAfter } as unknown as ListMutator, {
			belongs: () => false
		});

		expect(insertAfter).not.toHaveBeenCalled();
		spy.mockRestore();
	});
});

describe('updateTaskFields', () => {
	const row = (id: number, parentId: number | null, status: Task['status'] = 'open') =>
		({ id, parentId, status, dueAt: null, dueHasTime: false, planState: 'none' }) as Task;

	const subtree = [row(1, null), row(2, 1), row(3, 2), row(4, 1, 'completed'), row(5, null)];

	it('carries the open subtree onto a new day', async () => {
		const dueAt = '2026-11-09T00:00:00.000Z';
		const updated = { ...subtree[0], dueAt };
		const spy = vi.spyOn(tasksApi, 'update').mockResolvedValue(updated);
		const replaced: Task[] = [];
		const mutator = {
			replace: (t: Task) => replaced.push(t),
			remove: vi.fn(),
			all: () => subtree
		} as unknown as ListMutator;

		await updateTaskFields(subtree[0], mutator, { dueAt });

		expect(replaced.find((t) => t.id === 2)).toMatchObject({ dueAt, dueHasTime: false });
		expect(replaced.find((t) => t.id === 3)).toMatchObject({ dueAt, dueHasTime: false });
		expect(replaced.some((t) => t.id === 4)).toBe(false);
		spy.mockRestore();
	});

	it('drops the subtasks that no longer belong in the list on screen', async () => {
		const dueAt = '2026-11-09T00:00:00.000Z';
		const updated = { ...subtree[0], dueAt };
		const spy = vi.spyOn(tasksApi, 'update').mockResolvedValue(updated);
		const removed: number[] = [];
		const mutator = {
			replace: vi.fn(),
			remove: (id: number) => removed.push(id),
			all: () => subtree
		} as unknown as ListMutator;

		await updateTaskFields(subtree[0], mutator, { dueAt }, { belongs: () => false });

		expect(removed).toEqual([2, 3, 1]);
		spy.mockRestore();
	});
});

describe('removeTaskLabel', () => {
	function label(id: number, name: string): Label {
		return {
			id,
			name,
			color: 'blue',
			description: '',
			isFavourite: false,
			isPrivate: false,
			createdAt: '2026-10-01T09:00:00.000Z',
			updatedAt: '2026-10-01T09:00:00.000Z'
		};
	}

	const home = label(1, 'home');
	const work = label(2, 'work');
	const urgent = label(3, 'urgent');

	function task(extra: Partial<Task> = {}): Task {
		return {
			id: 7,
			status: 'open',
			labels: [home, work, urgent],
			blockedByCount: 0,
			relationCount: 0,
			...extra
		} as Task;
	}

	const mutator = (): ListMutator => ({ replace: vi.fn(), remove: vi.fn() });

	beforeEach(() => {
		vi.clearAllMocks();
		appSettingsStore.setValue({
			autoLabels: [],
			projectSuggestions: [],
			inboxProcessing: { prompt: '', paused: false }
		});
	});

	it('sends the remaining names and keeps every other label', async () => {
		const current = task();
		const spy = vi.spyOn(tasksApi, 'update').mockResolvedValue(current);
		const list = mutator();

		await removeTaskLabel(current, work, list);

		expect(tasksApi.update).toHaveBeenCalledWith(expect.anything(), 7, {
			labels: ['home', 'urgent']
		});
		expect(list.replace).toHaveBeenCalledWith(current);
		expect(toast.error).not.toHaveBeenCalled();
		spy.mockRestore();
	});

	it('records a removed auto-label so the rule does not reapply it', async () => {
		appSettingsStore.setValue({
			autoLabels: [{ mask: 'urgent', labelIds: [urgent.id], ignoreCase: true }],
			projectSuggestions: [],
			inboxProcessing: { prompt: '', paused: false }
		});
		const current = task();
		const spy = vi.spyOn(tasksApi, 'update').mockResolvedValue(current);

		await removeTaskLabel(current, urgent, mutator());

		expect(tasksApi.update).toHaveBeenCalledWith(expect.anything(), 7, {
			labels: ['home', 'work'],
			removedAutoLabels: ['urgent']
		});
		spy.mockRestore();
	});

	it('removes a label from a completed task as well', async () => {
		const current = task({ status: 'completed', completedAt: '2026-10-02T10:00:00.000Z' });
		const spy = vi.spyOn(tasksApi, 'update').mockResolvedValue(current);
		const list = mutator();

		await removeTaskLabel(current, home, list);

		expect(tasksApi.update).toHaveBeenCalledWith(expect.anything(), 7, {
			labels: ['work', 'urgent']
		});
		expect(list.replace).toHaveBeenCalledWith(current);
		spy.mockRestore();
	});

	it('keeps the label and reports an error when the request fails', async () => {
		const spy = vi
			.spyOn(tasksApi, 'update')
			.mockRejectedValue(new ApiError('internal_error', 'server exploded', 500));
		const list = mutator();

		await removeTaskLabel(task(), work, list);

		expect(toast.error).toHaveBeenCalledWith('server exploded');
		expect(list.replace).not.toHaveBeenCalled();
		spy.mockRestore();
	});
});
