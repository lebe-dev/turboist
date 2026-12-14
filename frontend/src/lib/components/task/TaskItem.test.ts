import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { Label, Task } from '$lib/api/types';

vi.mock('$lib/api/client', async (importOriginal) => ({
	...(await importOriginal<typeof import('$lib/api/client')>()),
	getApiClient: () => ({})
}));
vi.mock('$lib/api/endpoints/tasks', async (importOriginal) => {
	const actual = await importOriginal<typeof import('$lib/api/endpoints/tasks')>();
	return { ...actual, tasks: { ...actual.tasks, update: vi.fn() } };
});

import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
import TaskItem from './TaskItem.svelte';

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

describe('TaskItem auto-sorted marker', () => {
	it('shows the marker for a task filed by the Inbox processor', () => {
		render(TaskItem, { props: { task: task({ autoSortedAt: '2026-09-13T10:00:00.000Z' }) } });
		const marker = screen.getByTestId('task-auto-sorted');
		expect(marker.getAttribute('title')).toMatch(/AI|ИИ/);
	});

	it('shows no marker for a task placed by a person', () => {
		render(TaskItem, { props: { task: task() } });
		expect(screen.queryByTestId('task-auto-sorted')).toBeNull();
	});

	it('shows the undecided marker for a task the model could not place', () => {
		render(TaskItem, {
			props: {
				task: task({ inboxId: 1, contextId: null, autoSortUndecidedAt: '2026-09-13T10:00:00.000Z' })
			}
		});
		expect(screen.getByTestId('task-auto-sort-undecided')).toBeTruthy();
		expect(screen.queryByTestId('task-auto-sorted')).toBeNull();
	});
});

describe('TaskItem description link', () => {
	it('shows a bare link as a button that opens a new tab', () => {
		render(TaskItem, { props: { task: task({ description: 'https://example.com/docs' }) } });

		const link = screen.getByRole('link', { name: 'example.com' });
		expect(link).toHaveAttribute('href', 'https://example.com/docs');
		expect(link).toHaveAttribute('target', '_blank');
	});

	it('shows a button for a link inside a description and keeps the text preview', () => {
		render(TaskItem, {
			props: { task: task({ description: 'Read https://example.com/docs first' }) }
		});

		expect(screen.getByRole('link', { name: 'example.com' })).toHaveAttribute(
			'href',
			'https://example.com/docs'
		);
		expect(screen.getByText('Read first')).toBeTruthy();
	});

	it('shows one button per link in the description', () => {
		render(TaskItem, {
			props: {
				task: task({ description: 'https://a.example and https://b.example' })
			}
		});

		expect(screen.getByRole('link', { name: 'a.example' })).toHaveAttribute(
			'href',
			'https://a.example'
		);
		expect(screen.getByRole('link', { name: 'b.example' })).toHaveAttribute(
			'href',
			'https://b.example'
		);
	});
});

describe('TaskItem drag source', () => {
	it('keeps the title link from taking over the row drag', () => {
		render(TaskItem, { props: { task: task(), draggable: true } });
		const link = screen.getByRole('link', { name: 'Plant tulips' });
		expect(link).toHaveAttribute('draggable', 'false');
	});
});

describe('TaskItem missing-labels marker', () => {
	it('marks an open task that has no labels', () => {
		render(TaskItem, { props: { task: task() } });
		const marker = screen.getByTestId('task-no-labels');
		expect(marker.textContent).toMatch(/no labels|нет тэгов/);
		expect(marker.getAttribute('title')).toMatch(/agents|агент/);
	});

	it('shows no marker once the task has a label', () => {
		render(TaskItem, {
			props: {
				task: task({
					labels: [
						{
							id: 1,
							name: 'home',
							color: 'blue',
							description: '',
							isFavourite: false,
							isPrivate: false,
							createdAt: '2026-09-13T09:00:00.000Z',
							updatedAt: '2026-09-13T09:00:00.000Z'
						}
					]
				})
			}
		});
		expect(screen.queryByTestId('task-no-labels')).toBeNull();
	});

	it('shows no marker on a completed task', () => {
		render(TaskItem, {
			props: { task: task({ status: 'completed', completedAt: '2026-09-13T10:00:00.000Z' }) }
		});
		expect(screen.queryByTestId('task-no-labels')).toBeNull();
	});
});

describe('TaskItem label removal', () => {
	it('removes a label through the row mutator', async () => {
		const home = label();
		const updated = task({ labels: [] });
		vi.mocked(tasksApi.update).mockResolvedValue(updated);
		const mutator = { replace: vi.fn(), remove: vi.fn() };
		render(TaskItem, { props: { task: task({ labels: [home] }), mutator } });

		await fireEvent.click(screen.getByRole('button', { name: 'Remove tag home' }));

		await waitFor(() =>
			expect(tasksApi.update).toHaveBeenCalledWith(expect.anything(), 7, { labels: [] })
		);
		expect(mutator.replace).toHaveBeenCalledWith(updated);
	});

	it('keeps chips static when the row has no mutator', () => {
		render(TaskItem, { props: { task: task({ labels: [label()] }) } });

		expect(screen.getByText('home')).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Remove tag home' })).toBeNull();
	});
});
