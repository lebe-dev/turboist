import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Label, Project, Task } from '$lib/api/types';

const api = vi.hoisted(() => ({
	get: vi.fn(),
	complete: vi.fn(),
	uncomplete: vi.fn(),
	update: vi.fn(),
	remove: vi.fn()
}));
vi.mock('$app/state', () => ({ page: { params: { id: '7' } } }));
vi.mock('$lib/api/client', async (importOriginal) => ({
	...(await importOriginal<typeof import('$lib/api/client')>()),
	getApiClient: () => ({})
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$lib/api/endpoints/tasks', () => ({ tasks: api }));
vi.mock('$lib/stores/sound.svelte', () => ({ soundStore: { playTaskStatus: vi.fn() } }));
vi.mock('$lib/stores/followUp.svelte', () => ({ followUpStore: { push: vi.fn() } }));

import { goto } from '$app/navigation';
import { labelsStore } from '$lib/stores/labels.svelte';
import { projectsStore } from '$lib/stores/projects.svelte';
import { recentItemsStore } from '$lib/stores/recentItems.svelte';
import TaskPage from './+page.svelte';

function label(overrides: Partial<Label> = {}): Label {
	return {
		id: 1,
		name: 'home',
		color: 'blue',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-10-01T09:00:00.000Z',
		updatedAt: '2026-10-01T09:00:00.000Z',
		...overrides
	};
}

function task(overrides: Partial<Task> = {}): Task {
	return {
		id: 7,
		title: 'Plant tulips',
		description: '',
		inboxId: null,
		contextId: 1,
		projectId: null,
		sectionId: null,
		parentId: null,
		priority: 'no-priority',
		status: 'open',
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
		createdAt: '2026-09-13T09:00:00.000Z',
		updatedAt: '2026-09-13T09:00:00.000Z',
		...overrides
	};
}

function project(id: number, title: string): Project {
	return {
		id,
		contextId: 1,
		title,
		description: '',
		color: 'blue',
		status: 'open',
		projectType: 'generic',
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		labels: [],
		troikiCategory: null,
		createdAt: '2026-01-01T00:00:00.000Z',
		updatedAt: '2026-01-01T00:00:00.000Z'
	};
}

function blockedTask(blocker: Task, count = 1): Task {
	return task({
		title: 'Task A',
		blockedByCount: count,
		relationCount: 1,
		relations: [
			{ id: 1, type: 'blocks', direction: 'incoming', task: blocker, createdAt: blocker.createdAt }
		],
		subtasks: { items: [blocker], total: 1, limit: 0, offset: 0 }
	});
}

describe('task detail description link', () => {
	beforeEach(() => vi.resetAllMocks());

	it('shows a bare link in the description as a button that opens a new tab', async () => {
		api.get.mockResolvedValue(task({ description: 'https://example.com/docs' }));
		render(TaskPage);

		await waitFor(() => {
			const link = screen.getByRole('link', { name: 'example.com' });
			expect(link).toHaveAttribute('href', 'https://example.com/docs');
			expect(link).toHaveAttribute('target', '_blank');
		});
	});

	it('keeps the text of a markdown link as the button label', async () => {
		api.get.mockResolvedValue(task({ description: '[Docs](https://example.com/docs)' }));
		render(TaskPage);

		await waitFor(() => expect(screen.getByRole('link', { name: 'Docs' })).toBeTruthy());
	});

	it('shows a button for a link that sits inside a longer description', async () => {
		api.get.mockResolvedValue(
			task({ description: 'A talk worth hearing: https://example.com/talks/1' })
		);
		render(TaskPage);

		await waitFor(() => {
			const link = screen.getByRole('link', { name: 'example.com' });
			expect(link).toHaveAttribute('href', 'https://example.com/talks/1');
		});
		expect(screen.getByText(/A talk worth hearing/)).toBeTruthy();
	});
});

describe('task detail dependencies', () => {
	beforeEach(() => vi.resetAllMocks());

	it('refreshes blockers and relation peers on remote changes without changing the task revision', async () => {
		const blocker = task({ id: 8, title: 'Task B', parentId: 7 });
		api.get.mockResolvedValue(blockedTask(blocker));
		render(TaskPage);
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());

		const completed = { ...blocker, status: 'completed' as const };
		api.get.mockResolvedValue(blockedTask(completed, 0));
		window.dispatchEvent(new CustomEvent('turboist:invalidate', { detail: { scope: 'tasks' } }));
		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Mark complete' })).toBeEnabled()
		);
		expect(screen.getAllByRole('link', { name: 'Task B' })[0]).toHaveClass('line-through');

		api.get.mockResolvedValue(blockedTask(blocker));
		window.dispatchEvent(new CustomEvent('turboist:invalidate', { detail: { scope: 'tasks' } }));
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());
		expect(screen.getAllByRole('link', { name: 'Task B' })[0]).not.toHaveClass('line-through');
	});

	it('refreshes dependencies after completing and uncompleting a blocker on this screen', async () => {
		const blocker = task({ id: 8, title: 'Task B', parentId: 7 });
		const completed = { ...blocker, status: 'completed' as const };
		api.get.mockResolvedValue(blockedTask(blocker));
		api.complete.mockResolvedValue(completed);
		api.uncomplete.mockResolvedValue(blocker);
		render(TaskPage);
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());

		api.get.mockResolvedValue(blockedTask(completed, 0));
		await fireEvent.click(screen.getByRole('button', { name: 'Mark complete' }));
		await waitFor(() => expect(api.complete).toHaveBeenCalledWith(expect.anything(), 8, undefined));
		await waitFor(() =>
			expect(screen.getByRole('button', { name: 'Mark complete' })).toBeEnabled()
		);
		expect(api.get).toHaveBeenCalledTimes(2);

		await fireEvent.click(screen.getByRole('button', { name: /completed/i }));
		api.get.mockResolvedValue(blockedTask(blocker));
		await fireEvent.click(screen.getByRole('button', { name: 'Mark incomplete' }));
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());
		expect(api.get).toHaveBeenCalledTimes(3);
	});

	it('releases a sibling subtask when its blocker completes', async () => {
		const blocker = task({ id: 8, title: 'Task B', parentId: 7 });
		const dependent = task({ id: 9, title: 'Task A', parentId: 7, blockedByCount: 1 });
		const root = task({ subtasks: { items: [dependent, blocker], total: 2, limit: 0, offset: 0 } });
		api.get.mockResolvedValue(root);
		const completed = { ...blocker, status: 'completed' as const };
		api.complete.mockResolvedValue(completed);
		render(TaskPage);
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());
		api.get.mockResolvedValue({
			...root,
			subtasks: { ...root.subtasks, items: [{ ...dependent, blockedByCount: 0 }, completed] }
		});
		await fireEvent.click(screen.getAllByRole('button', { name: 'Mark complete' })[1]);
		await waitFor(() => expect(screen.queryByRole('button', { name: /blocked/i })).toBeNull());
		expect(screen.getAllByRole('button', { name: 'Mark complete' })).toHaveLength(2);
	});

	it('does not autosave when only dependency data changes', async () => {
		const blocker = task({ id: 8, title: 'Task B', parentId: 7 });
		api.get.mockResolvedValue(blockedTask(blocker));
		render(TaskPage);
		await waitFor(() => expect(screen.getByRole('button', { name: /blocked/i })).toBeDisabled());
		await new Promise((resolve) => setTimeout(resolve, 0));
		vi.useFakeTimers();
		try {
			api.get.mockResolvedValue(blockedTask({ ...blocker, status: 'completed' }, 0));
			window.dispatchEvent(new CustomEvent('turboist:invalidate', { detail: { scope: 'tasks' } }));
			await tick();
			await vi.advanceTimersByTimeAsync(1600);
			expect(screen.getByRole('button', { name: 'Mark complete' })).toBeEnabled();
			expect(api.update).not.toHaveBeenCalled();
		} finally {
			vi.useRealTimers();
		}
	});
});

describe('task detail label removal', () => {
	beforeEach(() => vi.resetAllMocks());

	it('removes a label from its chip without opening the picker', async () => {
		const home = label();
		labelsStore.setItems([home]);
		api.get.mockResolvedValue(task({ labels: [home] }));
		api.update.mockResolvedValue(task({ labels: [] }));
		render(TaskPage);

		const chip = await screen.findByRole('button', { name: 'Remove tag home' });
		await new Promise((resolve) => setTimeout(resolve, 0));
		vi.useFakeTimers();
		try {
			await fireEvent.click(chip);
			await vi.advanceTimersByTimeAsync(1600);
			await tick();
			expect(api.update).toHaveBeenCalledWith(
				expect.anything(),
				7,
				expect.objectContaining({ labels: [] })
			);
		} finally {
			vi.useRealTimers();
		}
	});
});

describe('task detail recents', () => {
	beforeEach(() => {
		vi.resetAllMocks();
		recentItemsStore.clear();
		projectsStore.setItems([project(3, 'Garden')]);
	});

	it('remembers the project of the task being opened', async () => {
		api.get.mockResolvedValue(task({ projectId: 3, title: 'Plant tulips' }));
		render(TaskPage);

		await waitFor(() =>
			expect(recentItemsStore.entries[0]).toEqual({
				kind: 'task',
				id: 7,
				title: 'Plant tulips',
				labels: [],
				projectId: 3,
				projectTitle: 'Garden'
			})
		);
	});

	it('updates an older entry that was remembered without its project', async () => {
		recentItemsStore.visit({ kind: 'task', id: 7, title: 'Plant tulips', labels: [] });
		api.get.mockResolvedValue(task({ projectId: 3, title: 'Plant tulips again' }));
		render(TaskPage);

		await waitFor(() =>
			expect(recentItemsStore.entries[0]).toMatchObject({
				id: 7,
				title: 'Plant tulips again',
				projectId: 3,
				projectTitle: 'Garden'
			})
		);
	});

	it('remembers that a task in the Inbox has no project', async () => {
		api.get.mockResolvedValue(task({ inboxId: 1, projectId: null }));
		render(TaskPage);

		await waitFor(() => expect(recentItemsStore.entries[0]?.projectId).toBeNull());
	});
});

describe('task detail delete redirect', () => {
	beforeEach(() => {
		vi.resetAllMocks();
		api.remove.mockResolvedValue(undefined);
	});

	async function deleteFromMenu(): Promise<void> {
		const trigger = await screen.findByRole('button', { name: 'Task actions' });
		await fireEvent.click(trigger);
		const deleteItem = await screen.findByRole('menuitem', { name: 'Delete' });
		await fireEvent.click(deleteItem);
		const confirmButton = await screen.findByRole('button', { name: 'Delete' });
		await fireEvent.click(confirmButton);
	}

	it('redirects to the parent task when deleting a subtask in a project', async () => {
		api.get.mockResolvedValue(task({ id: 7, parentId: 42, projectId: 3 }));
		render(TaskPage);

		await deleteFromMenu();

		await waitFor(() => expect(api.remove).toHaveBeenCalledWith(expect.anything(), 7));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/task/42'));
	}, 20_000);

	it('redirects to the project when deleting a top-level task in a project', async () => {
		api.get.mockResolvedValue(task({ id: 7, parentId: null, projectId: 3 }));
		render(TaskPage);

		await deleteFromMenu();

		await waitFor(() => expect(api.remove).toHaveBeenCalledWith(expect.anything(), 7));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/project/3'));
	}, 20_000);

	it('redirects to the inbox when deleting a task with no parent or project', async () => {
		api.get.mockResolvedValue(task({ id: 7, inboxId: 1, parentId: null, projectId: null }));
		render(TaskPage);

		await deleteFromMenu();

		await waitFor(() => expect(api.remove).toHaveBeenCalledWith(expect.anything(), 7));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/inbox'));
	}, 20_000);
});
