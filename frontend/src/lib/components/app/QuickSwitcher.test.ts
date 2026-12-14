import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { createInboxMock, createInProjectMock, searchMock, toastMock } = vi.hoisted(() => ({
	createInboxMock: vi.fn(),
	createInProjectMock: vi.fn(),
	searchMock: vi.fn().mockResolvedValue({ tasks: { items: [] } }),
	toastMock: { success: vi.fn(), error: vi.fn(), info: vi.fn() }
}));

vi.mock('svelte-sonner', () => ({ toast: toastMock }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('$lib/api/client', () => ({ getApiClient: () => ({}) }));
vi.mock('$lib/api/endpoints/views', () => ({
	views: { search: searchMock }
}));
vi.mock('$lib/api/endpoints/tasks', () => ({
	tasks: {
		createInbox: createInboxMock,
		inbox: vi.fn().mockResolvedValue({ count: 0, warnThresholdExceeded: false })
	}
}));
vi.mock('$lib/api/endpoints/projects', () => ({
	projects: { createTask: createInProjectMock }
}));

import type { Project } from '$lib/api/types';
import { projectsStore } from '$lib/stores/projects.svelte';
import { recentProjectsStore } from '$lib/stores/recentProjects.svelte';
import {
	recentItemsStore,
	taskToRecentEntry,
	visitRecentItemInStorage
} from '$lib/stores/recentItems.svelte';
import QuickSwitcher from './QuickSwitcher.svelte';

/** The shape `tasks.createInbox` or `projects.createTask` answers with, as far as the panel reads it. */
function createdTask(
	id: number,
	title: string,
	labels: { id: number; name: string }[] = [],
	extra: { projectId?: number | null; inboxId?: number | null } = {}
) {
	return { id, title, labels, projectId: null, inboxId: null, ...extra };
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

async function typeTitle(title: string): Promise<void> {
	await fireEvent.input(screen.getByRole('combobox'), { target: { value: title } });
}

beforeEach(() => {
	recentItemsStore.clear();
	recentProjectsStore.clear();
	projectsStore.clear();
	searchMock.mockReset();
	searchMock.mockResolvedValue({ tasks: { items: [] } });
});

afterEach(() => {
	createInboxMock.mockReset();
	createInProjectMock.mockReset();
	toastMock.success.mockReset();
	toastMock.error.mockReset();
});

describe('QuickSwitcher', () => {
	it('remembers a task added to the inbox, so it leads the recents next time', async () => {
		createInboxMock.mockResolvedValue(createdTask(42, 'Call mom', [{ id: 3, name: 'family' }]));
		const { rerender } = render(QuickSwitcher, { open: true });

		await typeTitle('Call mom');
		await fireEvent.click(screen.getByText('Add to Inbox: Call mom'));

		await waitFor(() =>
			expect(recentItemsStore.entries[0]).toEqual({
				kind: 'task',
				id: 42,
				title: 'Call mom',
				labels: ['family'],
				projectId: null
			})
		);

		// Reopening the panel shows what was just written down first, and an inbox
		// task names the Inbox instead of a project.
		await rerender({ open: false });
		await rerender({ open: true });

		const rows = screen.getAllByRole('option');
		expect(rows[0].textContent).toContain('Call mom');
		expect(rows[0].textContent).toContain('Inbox');
	});

	it('remembers a task added for today', async () => {
		const garden = project(7, 'Garden');
		projectsStore.setItems([garden]);
		recentProjectsStore.visit(7);
		createInProjectMock.mockResolvedValue(createdTask(8, 'Buy seeds'));
		render(QuickSwitcher, { open: true });

		await typeTitle('Buy seeds');
		await fireEvent.click(screen.getByText('Add for today to Garden: Buy seeds'));

		await waitFor(() =>
			expect(recentItemsStore.entries[0]).toEqual({
				kind: 'task',
				id: 8,
				title: 'Buy seeds',
				labels: [],
				projectId: null
			})
		);
	});

	it('remembers the project of a task added for today, so its row names it at once', async () => {
		const garden = project(7, 'Garden');
		projectsStore.setItems([garden]);
		recentProjectsStore.visit(7);
		createInProjectMock.mockResolvedValue(createdTask(8, 'Buy seeds', [], { projectId: 7 }));
		const { rerender } = render(QuickSwitcher, { open: true });

		await typeTitle('Buy seeds');
		await fireEvent.click(screen.getByText('Add for today to Garden: Buy seeds'));

		await waitFor(() =>
			expect(recentItemsStore.entries[0]).toEqual({
				kind: 'task',
				id: 8,
				title: 'Buy seeds',
				labels: [],
				projectId: 7,
				projectTitle: 'Garden'
			})
		);

		// Reopened with an empty query, before any search answer, the row already
		// names the project.
		await rerender({ open: false });
		await rerender({ open: true });
		expect(screen.getAllByRole('option')[0].textContent).toContain('Garden');
	});

	it('does not remember a task the request refused', async () => {
		createInboxMock.mockRejectedValue(new Error('nope'));
		render(QuickSwitcher, { open: true });

		await typeTitle('Call mom');
		await fireEvent.click(screen.getByText('Add to Inbox: Call mom'));

		await waitFor(() => expect(toastMock.error).toHaveBeenCalledOnce());
		expect(recentItemsStore.entries).toEqual([]);
	});

	it('shows a new answer from its first row, not from where the last one was left', async () => {
		const many = (from: number, label: string) =>
			Array.from({ length: 20 }, (_, i) => createdTask(from + i, `${label} ${from + i}`));
		searchMock.mockImplementation(async (_client, params) => ({
			tasks: { items: (params as { q: string }).q === 'ma' ? many(1, 'Match') : many(101, 'Fresh') }
		}));
		render(QuickSwitcher, { open: true });

		await typeTitle('ma');
		await waitFor(() => expect(screen.getByText('Match 1')).toBeTruthy());

		const list = document.getElementById('quick-switcher-list') as HTMLDivElement;
		list.scrollTop = 300;

		await typeTitle('match');
		await waitFor(() => expect(screen.getByText('Fresh 101')).toBeTruthy());

		await waitFor(() => expect(list.scrollTop).toBe(0));
	});

	it('names the project of a remembered task before any search answer', async () => {
		projectsStore.setItems([project(7, 'Garden')]);
		recentItemsStore.visitTask({
			id: 1,
			title: 'Buy seeds',
			labels: [],
			projectId: 7,
			projectTitle: 'Garden'
		});
		render(QuickSwitcher, { open: true });

		const row = screen.getAllByRole('option')[0];
		expect(row.textContent).toContain('Buy seeds');
		expect(row.textContent).toContain('Garden');
		expect(searchMock).not.toHaveBeenCalled();
	});

	it('shows the current project name when the project was renamed', async () => {
		projectsStore.setItems([project(7, 'Garden renamed')]);
		recentItemsStore.visitTask({
			id: 1,
			title: 'Buy seeds',
			labels: [],
			projectId: 7,
			projectTitle: 'Garden'
		});
		render(QuickSwitcher, { open: true });

		expect(screen.getAllByRole('option')[0].textContent).toContain('Garden renamed');
	});

	it('falls back to the remembered project name when the project is gone', async () => {
		recentItemsStore.visitTask({
			id: 1,
			title: 'Buy seeds',
			labels: [],
			projectId: 7,
			projectTitle: 'Garden'
		});
		render(QuickSwitcher, { open: true });

		expect(screen.getAllByRole('option')[0].textContent).toContain('Garden');
	});

	it('lists a recent remembered without project information without a project name', async () => {
		recentItemsStore.visit({ kind: 'task', id: 1, title: 'Old task', labels: [] });
		render(QuickSwitcher, { open: true });

		const row = screen.getAllByRole('option')[0];
		expect(row.textContent).toContain('Old task');
		expect(row.textContent).not.toContain('Inbox');
	});

	it('names the project of a search result', async () => {
		projectsStore.setItems([project(7, 'Garden')]);
		searchMock.mockResolvedValue({
			tasks: { items: [createdTask(3, 'Buy seeds', [], { projectId: 7 })] }
		});
		render(QuickSwitcher, { open: true });

		await typeTitle('buy');
		await waitFor(() => expect(screen.getByText('Buy seeds')).toBeTruthy());

		const row = screen.getByText('Buy seeds').closest('[role="option"]') as HTMLElement;
		expect(row.textContent).toContain('Garden');
	});

	it('names the Inbox for a search result held there', async () => {
		searchMock.mockResolvedValue({
			tasks: { items: [createdTask(3, 'Call mom', [], { inboxId: 1 })] }
		});
		render(QuickSwitcher, { open: true });

		await typeTitle('call');
		await waitFor(() => expect(screen.getByText('Call mom')).toBeTruthy());

		const row = screen.getByText('Call mom').closest('[role="option"]') as HTMLElement;
		expect(row.textContent).toContain('Inbox');
	});

	it('reloads recents on open so tasks added from another window lead the list', async () => {
		const store = new Map<string, string>();
		vi.stubGlobal('localStorage', {
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => void store.set(k, String(v)),
			removeItem: (k: string) => void store.delete(k),
			clear: () => store.clear(),
			key: (i: number) => [...store.keys()][i] ?? null,
			get length() {
				return store.size;
			}
		} as Storage);
		try {
			recentItemsStore.clear();
			recentItemsStore.visitTask({ id: 1, title: 'Older task', labels: [] });
			const { rerender } = render(QuickSwitcher, { open: false });

			visitRecentItemInStorage(
				'turboist:recentItems',
				taskToRecentEntry({ id: 99, title: 'Added in Quick Add', labels: [] })
			);

			await rerender({ open: true });
			const rows = screen.getAllByRole('option');
			expect(rows[0].textContent).toContain('Added in Quick Add');
		} finally {
			vi.unstubAllGlobals();
		}
	});
});
