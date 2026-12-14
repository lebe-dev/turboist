import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { labelsStore } from '$lib/stores/labels.svelte';
import { projectsStore } from '$lib/stores/projects.svelte';
import { todayProjectsStore } from '$lib/stores/todayProjects.svelte';
import { todayLockStore } from '$lib/stores/todayLock.svelte';
import { weekLockStore } from '$lib/stores/weekLock.svelte';
import { nowStore } from '$lib/stores/now.svelte';
import { settingsStore } from '$lib/stores/settings.svelte';
import { appSettingsStore } from '$lib/stores/appSettings.svelte';
import { setApiClient, type ApiClient } from '$lib/api/client';
import { linkPreview } from '$lib/api/endpoints/linkPreview';
import { today as todayApi } from '$lib/api/endpoints/today';
import type { LinkPreviewResponse } from '$lib/api/types';
import { PREVIEW_DEBOUNCE_MS } from '$lib/utils/linkPreview';
import { week as weekApi } from '$lib/api/endpoints/week';
import QuickAddDialog from './QuickAddDialog.svelte';

afterEach(async () => {
	labelsStore.clear();
	vi.restoreAllMocks();
	// bits-ui releases its body scroll lock on a short timer after the dialog unmounts;
	// let it fire while the DOM still exists.
	await new Promise((resolve) => setTimeout(resolve, 40));
});

describe('QuickAddDialog subtask labels', () => {
	it.each(['desktop', 'mobile'])('lets the parent supply labels on %s', async (viewport) => {
		vi.spyOn(window, 'matchMedia').mockImplementation(
			(query) =>
				({
					matches: viewport === 'mobile',
					media: query,
					onchange: null,
					addListener: () => {},
					removeListener: () => {},
					addEventListener: () => {},
					removeEventListener: () => {},
					dispatchEvent: () => false
				}) as MediaQueryList
		);
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Child', defaultParentId: 7, onSubmit }
		});

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].labels).toBeUndefined();
	});

	it('keeps an explicit request to remove every inherited label', async () => {
		labelsStore.setItems([
			{
				id: 3,
				name: 'work',
				color: 'blue',
				description: '',
				isFavourite: false,
				isPrivate: false,
				createdAt: '2026-01-01T00:00:00Z',
				updatedAt: '2026-01-01T00:00:00Z'
			}
		]);
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Child',
				defaultParentId: 7,
				defaultLabelIds: [3],
				onSubmit
			}
		});

		await fireEvent.click(await screen.findByRole('button', { name: 'work' }));
		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].labels).toEqual([]);
	});
});

describe('QuickAddDialog parent task', () => {
	it('focuses the title field on open', async () => {
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultParentId: 7,
				defaultParentTitle: 'Parent task'
			}
		});

		await screen.findByTestId('quick-add-parent');
		await waitFor(() =>
			expect(screen.getByRole('textbox', { name: 'Task names' })).toHaveFocus()
		);
	});

	it('shows the parent and submits as a subtask', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Child',
				defaultParentId: 7,
				defaultParentTitle: 'Parent task',
				onSubmit
			}
		});

		const parent = await screen.findByTestId('quick-add-parent');
		expect(parent.textContent).toContain('Parent task: Parent task');
		expect(screen.getByRole('button', { name: 'Add subtask' })).toBeTruthy();

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].parentId).toBe(7);
	});

	it('lets the user add a separate task instead', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Standalone',
				defaultParentId: 7,
				defaultParentTitle: 'Parent task',
				onSubmit
			}
		});

		await fireEvent.click(await screen.findByTestId('quick-add-parent-clear'));
		expect(screen.queryByTestId('quick-add-parent')).toBeNull();
		expect(screen.getByRole('button', { name: 'Add task' })).toBeTruthy();

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].parentId).toBeNull();
	});
});

describe('QuickAddDialog today projects', () => {
	const project = (id: number, title: string) =>
		({
			id,
			title,
			status: 'active',
			isPinned: false,
			pinnedAt: null,
			labels: []
		}) as unknown as Parameters<typeof projectsStore.setItems>[0][number];

	afterEach(() => {
		todayProjectsStore.clear();
		projectsStore.clear();
	});

	it('offers the projects published by the Today page and files into the tapped one', async () => {
		projectsStore.setItems([project(1, 'Alpha'), project(2, 'Beta'), project(3, 'Gamma')]);
		todayProjectsStore.set([2, 3]);
		const onSubmit = vi.fn();
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'Task', onSubmit } });

		const group = await screen.findByRole('group', { name: 'Today projects' });
		expect(group.textContent).toContain('Beta');
		expect(group.textContent).toContain('Gamma');
		expect(group.textContent).not.toContain('Alpha');

		await fireEvent.click(screen.getByRole('button', { name: 'Gamma' }));
		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].projectId).toBe(3);
	});

	it('shows no row when nothing was published', async () => {
		projectsStore.setItems([project(1, 'Alpha')]);
		render(QuickAddDialog, { props: { open: true } });
		await screen.findByRole('dialog');
		expect(screen.queryByRole('group', { name: 'Today projects' })).toBeNull();
	});
});

describe('QuickAddDialog under the Today lock', () => {
	const project = (id: number, title: string) =>
		({
			id,
			title,
			status: 'active',
			isPinned: false,
			pinnedAt: null,
			labels: []
		}) as unknown as Parameters<typeof projectsStore.setItems>[0][number];
	const inHours = (h: number) => new Date(Date.now() + h * 3_600_000).toISOString();

	beforeEach(() => {
		// The lock state is read through the shared client; the endpoint itself is stubbed per test.
		setApiClient({} as ApiClient);
	});

	afterEach(() => {
		todayLockStore.clear();
		todayProjectsStore.clear();
		projectsStore.clear();
	});

	function renderFor(projectId: number | null, dueDate = nowStore.todayKey) {
		projectsStore.setItems([project(1, 'Focus'), project(2, 'Other')]);
		todayProjectsStore.set([1]);
		return render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: projectId,
				defaultDueDate: dueDate
			}
		});
	}

	it('warns before taking work from another project into a locked today', async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(2);
		const hint = await screen.findByTestId('today-lock-hint');
		expect(hint.textContent).toContain('Until midnight, today takes only today’s projects');
	});

	it('disables the submit button while the lock would refuse the task', async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(2);
		await screen.findByTestId('today-lock-hint');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
	});

	it("keeps the submit button enabled for one of today's projects", async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(1);
		await screen.findByRole('dialog');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(false);
	});

	it("blocks a project outside today's set read from the server on any screen", async () => {
		// A task or project page: the Today screen has published nothing.
		vi.spyOn(todayApi, 'lockState').mockResolvedValue({
			active: true,
			lockedUntil: inHours(48),
			projectIds: [1]
		});
		todayLockStore.setUntil(inHours(48));
		projectsStore.setItems([project(1, 'Focus'), project(2, 'Other')]);
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 2,
				defaultDueDate: nowStore.todayKey
			}
		});
		await screen.findByTestId('today-lock-hint');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
	});

	it('lets a project through when the server lists it, even if Today shows none of its tasks', async () => {
		vi.spyOn(todayApi, 'lockState').mockResolvedValue({
			active: true,
			lockedUntil: inHours(48),
			projectIds: [2]
		});
		todayLockStore.setUntil(inHours(48));
		projectsStore.setItems([project(1, 'Focus'), project(2, 'Other')]);
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 2,
				defaultDueDate: nowStore.todayKey
			}
		});
		await waitFor(() => expect(todayLockStore.allowedProjectIds).toEqual([2]));
		expect(screen.queryByTestId('today-lock-hint')).toBeNull();
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(false);
	});

	it('treats an always-allowed project as open while the server set is not known yet', async () => {
		vi.spyOn(todayApi, 'lockState').mockRejectedValue(new Error('offline'));
		todayLockStore.setUntil(inHours(48));
		projectsStore.setItems([
			project(1, 'Focus'),
			{ ...project(2, 'Other'), todayLockExempt: true } as ReturnType<typeof project>
		]);
		todayProjectsStore.set([1]);
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 2,
				defaultDueDate: nowStore.todayKey
			}
		});
		await screen.findByRole('dialog');
		expect(screen.queryByTestId('today-lock-hint')).toBeNull();
	});

	it('warns for the inbox, which a locked today never takes', async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(null);
		expect(await screen.findByTestId('today-lock-hint')).toBeTruthy();
	});

	it("says nothing for one of today's projects", async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(1);
		await screen.findByRole('dialog');
		expect(screen.queryByTestId('today-lock-hint')).toBeNull();
	});

	it('says nothing for another day', async () => {
		todayLockStore.setUntil(inHours(48));
		renderFor(2, '2999-01-01');
		await screen.findByRole('dialog');
		expect(screen.queryByTestId('today-lock-hint')).toBeNull();
	});

	it('says nothing while no lock runs', async () => {
		renderFor(2);
		await screen.findByRole('dialog');
		expect(screen.queryByTestId('today-lock-hint')).toBeNull();
	});
});

describe('QuickAddDialog weekly lock hint', () => {
	function inHours(h: number): string {
		return new Date(Date.now() + h * 3_600_000).toISOString();
	}

	function project(id: number, title: string) {
		return {
			id,
			contextId: 1,
			title,
			description: '',
			color: '#3b82f6' as const,
			status: 'open' as const,
			projectType: 'generic' as const,
			isPinned: false,
			pinnedAt: null,
			isPrivate: false,
			labels: [],
			troikiCategory: null,
			createdAt: '',
			updatedAt: ''
		};
	}

	beforeEach(() => {
		setApiClient({} as ApiClient);
	});

	afterEach(() => {
		weekLockStore.clear();
		projectsStore.clear();
	});

	it('warns and disables submit for an unplanned project during active weekly lock', async () => {
		vi.spyOn(weekApi, 'lockState').mockResolvedValue({
			active: true,
			lockedUntil: inHours(72),
			projectIds: [1]
		});
		weekLockStore.setUntil(inHours(72));
		projectsStore.setItems([project(1, 'Planned'), project(2, 'Other')]);

		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 2,
				defaultDueDate: nowStore.todayKey
			}
		});

		const hint = await screen.findByTestId('week-lock-hint');
		expect(hint.textContent).toContain('This week is locked to planned projects');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
	});

	it('allows a week-allowed project or next-week date during active weekly lock', async () => {
		vi.spyOn(weekApi, 'lockState').mockResolvedValue({
			active: true,
			lockedUntil: inHours(72),
			projectIds: [1]
		});
		weekLockStore.setUntil(inHours(72));
		projectsStore.setItems([project(1, 'Planned'), project(2, 'Other')]);

		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 1,
				defaultDueDate: nowStore.todayKey
			}
		});

		await screen.findByRole('dialog');
		await waitFor(() => expect(weekLockStore.allowedProjectIds).toEqual([1]));
		expect(screen.queryByTestId('week-lock-hint')).toBeNull();
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(false);
	});
});

describe('QuickAddDialog project work lock hint', () => {
	function inDays(d: number): string {
		return new Date(Date.now() + d * 24 * 3_600_000).toISOString();
	}

	function project(id: number, title: string, workLockedUntil: string | null = null) {
		return {
			id,
			contextId: 1,
			title,
			description: '',
			color: '#3b82f6' as const,
			status: 'open' as const,
			projectType: 'generic' as const,
			isPinned: false,
			pinnedAt: null,
			isPrivate: false,
			labels: [],
			troikiCategory: null,
			workLockedUntil,
			createdAt: '',
			updatedAt: ''
		};
	}

	afterEach(() => {
		projectsStore.clear();
	});

	it('warns and disables submit when drafting a dated task for a locked project', async () => {
		projectsStore.setItems([project(1, 'Paused', inDays(10)), project(2, 'Active', null)]);

		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 1,
				defaultDueDate: nowStore.todayKey
			}
		});

		const hint = await screen.findByTestId('project-lock-hint');
		expect(hint.textContent).toContain('This project is locked until');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
	});

	it('allows creating an undated task in a locked project', async () => {
		projectsStore.setItems([project(1, 'Paused', inDays(10))]);

		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Idea',
				defaultProjectId: 1,
				defaultDueDate: ''
			}
		});

		await screen.findByRole('dialog');
		expect(screen.queryByTestId('project-lock-hint')).toBeNull();
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(false);
	});

	it('blocks a dated task in a locked project even when todayLockExempt is true', async () => {
		projectsStore.setItems([
			{ ...project(1, 'Paused', inDays(10)), todayLockExempt: true } as ReturnType<typeof project>
		]);

		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Task',
				defaultProjectId: 1,
				defaultDueDate: '2999-01-01'
			}
		});

		const hint = await screen.findByTestId('project-lock-hint');
		expect(hint.textContent).toContain('This project is locked until');
		const button = screen.getByRole('button', { name: 'Add task' }) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
	});
});

describe('QuickAddDialog swap button', () => {
	it('exchanges the two fields', async () => {
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Fix the fence',
				defaultDescription: 'Two boards are loose.'
			}
		});
		await screen.findByRole('dialog');

		await fireEvent.click(screen.getByTestId('quick-add-swap'));

		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe(
			'Two boards are loose.'
		);
		expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe(
			'Fix the fence'
		);
	});

	it('saves the swapped text under the field it now sits in, without submitting on the click', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Fix the fence',
				defaultDescription: 'Two boards are loose.',
				onSubmit
			}
		});
		const dialog = await screen.findByRole('dialog');

		await fireEvent.click(screen.getByTestId('quick-add-swap'));
		expect(onSubmit).not.toHaveBeenCalled();

		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].title).toBe('Two boards are loose.');
		expect(onSubmit.mock.calls[0][0].description).toBe('Fix the fence');
	});

	it('puts everything back when pressed again', async () => {
		render(QuickAddDialog, {
			props: {
				open: true,
				defaultTitle: 'Fix the fence',
				defaultDescription: 'Two boards are loose.'
			}
		});
		await screen.findByRole('dialog');

		await fireEvent.click(screen.getByTestId('quick-add-swap'));
		await fireEvent.click(screen.getByTestId('quick-add-swap'));

		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe(
			'Fix the fence'
		);
		expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe(
			'Two boards are loose.'
		);
	});
});

describe('QuickAddDialog bug shortcut', () => {
	const label = (id: number, name: string) => ({
		id,
		name,
		color: 'blue',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	});

	it('is hidden while no bug labels are configured', async () => {
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [] };
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'x' } });
		await screen.findByRole('dialog');
		expect(screen.queryByTestId('quick-add-bug')).toBeNull();
	});

	it('adds the bug labels with the highest priority and takes them back', async () => {
		labelsStore.setItems([label(3, 'bug'), label(4, 'urgent')]);
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [3, 4] };
		const onSubmit = vi.fn();
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'Crash', onSubmit } });
		const dialog = await screen.findByRole('dialog');
		const button = screen.getByTestId('quick-add-bug');

		await fireEvent.click(button);
		expect(button.getAttribute('aria-pressed')).toBe('true');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].priority).toBe('high');
		expect(onSubmit.mock.calls[0][0].labels).toEqual(['bug', 'urgent']);
	});

	it('opens already tagged as a bug when asked for it', async () => {
		labelsStore.setItems([label(3, 'bug'), label(4, 'urgent')]);
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [3, 4] };
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Crash', defaultBug: true, onSubmit }
		});
		const dialog = await screen.findByRole('dialog');

		expect(screen.getByTestId('quick-add-bug').getAttribute('aria-pressed')).toBe('true');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].priority).toBe('high');
		expect(onSubmit.mock.calls[0][0].labels).toEqual(['bug', 'urgent']);
	});

	it('restores the previous priority when switched off', async () => {
		labelsStore.setItems([label(3, 'bug')]);
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [3] };
		const onSubmit = vi.fn();
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'Crash', onSubmit } });
		const dialog = await screen.findByRole('dialog');
		const button = screen.getByTestId('quick-add-bug');

		await fireEvent.click(button);
		await fireEvent.click(button);
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].priority).toBe('no-priority');
		expect(onSubmit.mock.calls[0][0].labels).toEqual([]);
	});
});

describe('QuickAddDialog auto labels', () => {
	const bugLabel = {
		id: 3,
		name: 'bug',
		color: 'red',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};

	beforeEach(() => {
		labelsStore.setItems([bugLabel]);
		appSettingsStore.setValue({
			...appSettingsStore.value,
			autoLabels: [{ mask: 'crash', labelIds: [3], ignoreCase: true }]
		});
	});

	afterEach(() => {
		labelsStore.clear();
		appSettingsStore.clear();
	});

	it('offers a matching auto label and records its rejection', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Crash on save', onSubmit }
		});
		const reject = await screen.findByRole('button', { name: 'Reject auto-label bug' });
		await fireEvent.click(reject);
		expect(screen.queryByRole('button', { name: 'Reject auto-label bug' })).toBeNull();

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][0].labels).toEqual([]);
		expect(onSubmit.mock.calls[0][0].removedAutoLabels).toEqual(['bug']);
	});
});

describe('QuickAddDialog project suggestions', () => {
	const project = (id: number, title: string) =>
		({
			id,
			title,
			status: 'active',
			isPinned: false,
			pinnedAt: null,
			labels: []
		}) as unknown as Parameters<typeof projectsStore.setItems>[0][number];

	beforeEach(() => {
		projectsStore.setItems([project(1, 'Deploy')]);
		appSettingsStore.setValue({
			...appSettingsStore.value,
			projectSuggestions: [{ mask: 'deploy', projectIds: [1], ignoreCase: true }]
		});
	});

	afterEach(() => {
		projectsStore.clear();
		appSettingsStore.clear();
	});

	it('offers a rule project without applying it until clicked', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Deploy api', onSubmit }
		});
		const hint = await screen.findByText('Suggested projects:');
		expect(hint.parentElement!.textContent).toContain('Deploy');

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].projectId).toBeNull();
	});

	it('files into the clicked suggestion', async () => {
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Deploy api', onSubmit }
		});
		await screen.findByText('Suggested projects:');
		await fireEvent.click(screen.getByRole('button', { name: 'Deploy' }));

		const dialog = await screen.findByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].projectId).toBe(1);
	});
});

describe('QuickAddDialog bug projects', () => {
	const project = (id: number, title: string, projectType: 'software' | 'generic') =>
		({
			id,
			title,
			status: 'active',
			projectType,
			isPinned: false,
			pinnedAt: null,
			labels: []
		}) as unknown as Parameters<typeof projectsStore.setItems>[0][number];
	const bugLabel = {
		id: 3,
		name: 'bug',
		color: 'red',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};

	beforeEach(() => {
		labelsStore.setItems([bugLabel]);
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [3] };
		projectsStore.setItems([project(1, 'Toolbox', 'software'), project(2, 'Garden', 'generic')]);
	});

	afterEach(() => {
		labelsStore.clear();
		projectsStore.clear();
		todayProjectsStore.clear();
		appSettingsStore.clear();
		settingsStore.value = { ...settingsStore.value, bugLabelIds: [] };
	});

	async function toggleBug(): Promise<void> {
		await fireEvent.click(screen.getByTestId('quick-add-bug'));
	}

	it('files a bug into the Turboist project when no place is named', async () => {
		projectsStore.setItems([
			project(1, 'Toolbox', 'software'),
			project(7, 'Turboist', 'software'),
			project(2, 'Garden', 'generic')
		]);
		const onSubmit = vi.fn();
		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'Crash', defaultBug: true, onSubmit }
		});
		const dialog = await screen.findByRole('dialog');

		await fireEvent.submit(dialog.querySelector('form')!);
		await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
		expect(onSubmit.mock.calls[0][1].projectId).toBe(7);
	});

	it('narrows the projects offered on the Today row to software ones', async () => {
		todayProjectsStore.set([1, 2]);
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'Crash on save' } });
		await screen.findByRole('dialog');

		const row = await screen.findByRole('group', { name: 'Today projects' });
		expect(row.textContent).toContain('Toolbox');
		expect(row.textContent).toContain('Garden');

		await toggleBug();

		const narrowed = await screen.findByRole('group', { name: 'Today projects' });
		expect(narrowed.textContent).toContain('Toolbox');
		expect(narrowed.textContent).not.toContain('Garden');
	});

	it('suggests only software projects while the bug shortcut is on', async () => {
		appSettingsStore.setValue({
			...appSettingsStore.value,
			projectSuggestions: [{ mask: 'crash', projectIds: [1, 2], ignoreCase: true }]
		});
		render(QuickAddDialog, { props: { open: true, defaultTitle: 'Crash on save' } });
		await screen.findByRole('dialog');

		await toggleBug();
		const hint = await screen.findByText('Suggested projects:');
		const chips = hint.parentElement!;

		expect(chips.textContent).toContain('Toolbox');
		expect(chips.textContent).not.toContain('Garden');
	});
});

describe('QuickAddDialog link preview', () => {
	const project = (id: number, title: string) =>
		({
			id,
			title,
			status: 'active',
			isPinned: false,
			pinnedAt: null,
			labels: []
		}) as unknown as Parameters<typeof projectsStore.setItems>[0][number];

	const label = (id: number, name: string) => ({
		id,
		name,
		color: 'blue',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	});

	function deferred<T>() {
		let resolve!: (value: T) => void;
		let reject!: (reason?: unknown) => void;
		const promise = new Promise<T>((res, rej) => {
			resolve = res;
			reject = rej;
		});
		return { promise, resolve, reject };
	}

	function previewResponse(
		url: string,
		title: string,
		description: string
	): LinkPreviewResponse {
		return { url, title, description, fallback: false };
	}

	function enableLinkTitles(extra: Partial<typeof appSettingsStore.value> = {}) {
		appSettingsStore.setValue({
			...appSettingsStore.value,
			...extra,
			linkTitles: { enabled: true, template: '', rules: [] }
		});
	}

	async function flushAsync() {
		await Promise.resolve();
		await Promise.resolve();
		await vi.advanceTimersByTimeAsync(0);
	}

	beforeEach(() => {
		vi.useFakeTimers();
		setApiClient({} as ApiClient);
		enableLinkTitles();
	});

	afterEach(() => {
		vi.useRealTimers();
		appSettingsStore.clear();
		projectsStore.clear();
		labelsStore.clear();
	});

	it('fetches preview after debounce for a bare public https URL and fills title and description', async () => {
		const url = 'https://github.com/org/repo';
		const previewSpy = vi
			.spyOn(linkPreview, 'preview')
			.mockResolvedValue(previewResponse(url, 'Org Repo', 'A useful repository'));

		render(QuickAddDialog, { props: { open: true } });
		await flushAsync();

		const titleInput = screen.getByLabelText('Task names') as HTMLTextAreaElement;
		await fireEvent.input(titleInput, { target: { value: url } });

		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
		expect(previewSpy).not.toHaveBeenCalled();

		await vi.advanceTimersByTimeAsync(1);
		await flushAsync();

		expect(previewSpy).toHaveBeenCalledOnce();
		expect(previewSpy).toHaveBeenCalledWith(expect.anything(), url);
		expect(titleInput.value).toBe('Org Repo');
		expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe(
			`A useful repository\n\n${url}`
		);
	});

	it.each([
		['prose with link', 'Read https://github.com/org/repo'],
		['multi-line input', 'https://github.com/org/repo\nSecond task'],
		['non-https URL', 'http://github.com/org/repo'],
		['non-public host', 'https://localhost/tasks']
	])('ignores %s and does not request preview', async (_kind, value) => {
		const previewSpy = vi.spyOn(linkPreview, 'preview');

		render(QuickAddDialog, { props: { open: true } });
		await flushAsync();

		const titleInput = screen.getByLabelText('Task names') as HTMLTextAreaElement;
		await fireEvent.input(titleInput, { target: { value } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS + 100);
		await flushAsync();

		expect(previewSpy).not.toHaveBeenCalled();
	});

	it('schedules preview automatically when opened with a prefilled bare public https URL', async () => {
		const url = 'https://docs.example.org/guide';
		const previewSpy = vi
			.spyOn(linkPreview, 'preview')
			.mockResolvedValue(previewResponse(url, 'Guide', 'Documentation overview'));

		render(QuickAddDialog, { props: { open: true, defaultTitle: url } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();

		expect(previewSpy).toHaveBeenCalledOnce();
		expect(previewSpy).toHaveBeenCalledWith(expect.anything(), url);
		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe('Guide');
		expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe(
			`Documentation overview\n\n${url}`
		);
	});

	it('shows the loading indicator only while the request is in flight and hides it on response', async () => {
		const url = 'https://slow.example.org/post';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);

		render(QuickAddDialog, { props: { open: true } });
		await flushAsync();

		const titleInput = screen.getByLabelText('Task names') as HTMLTextAreaElement;
		await fireEvent.input(titleInput, { target: { value: url } });

		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();

		await vi.advanceTimersByTimeAsync(1);
		await flushAsync();
		const indicator = screen.getByTestId('quick-add-link-preview-loading');
		expect(indicator.textContent).toContain('Fetching link info...');

		pending.resolve(previewResponse(url, 'Slow Post', 'Loaded'));
		await flushAsync();
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();
	});

	it('hides the loading indicator silently when the preview request fails', async () => {
		const url = 'https://offline.example.org/post';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);

		render(QuickAddDialog, { props: { open: true, defaultTitle: url } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();
		expect(screen.getByTestId('quick-add-link-preview-loading')).toBeTruthy();

		pending.reject(new Error('network error'));
		await flushAsync();
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();
		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe(url);
	});

	it('does not request preview when link titles are disabled in settings', async () => {
		appSettingsStore.setValue({
			...appSettingsStore.value,
			linkTitles: { enabled: false, template: '', rules: [] }
		});
		const previewSpy = vi.spyOn(linkPreview, 'preview');

		render(QuickAddDialog, {
			props: { open: true, defaultTitle: 'https://github.com/org/repo' }
		});
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS + 100);
		await flushAsync();

		expect(previewSpy).not.toHaveBeenCalled();
	});

	it('preserves user-edited description on preview arrival and appends source URL on submit', async () => {
		const url = 'https://github.com/org/repo';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);
		const onSubmit = vi.fn();

		render(QuickAddDialog, { props: { open: true, defaultTitle: url, onSubmit } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();

		const descInput = screen.getByLabelText('Description') as HTMLTextAreaElement;
		await fireEvent.input(descInput, { target: { value: 'My custom note' } });

		pending.resolve(previewResponse(url, 'Org Repo', 'Fetched summary'));
		await flushAsync();

		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe('Org Repo');
		expect(descInput.value).toBe('My custom note');

		const dialog = screen.getByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await flushAsync();

		expect(onSubmit).toHaveBeenCalledOnce();
		expect(onSubmit.mock.calls[0][0].title).toBe('Org Repo');
		expect(onSubmit.mock.calls[0][0].description).toBe(`My custom note\n\n${url}`);
	});

	it('cancels in-flight preview on submit without blocking and ignores late response', async () => {
		const url = 'https://github.com/org/repo';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);
		const onSubmit = vi.fn();

		render(QuickAddDialog, { props: { open: true, defaultTitle: url, onSubmit } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();
		expect(screen.getByTestId('quick-add-link-preview-loading')).toBeTruthy();

		const dialog = screen.getByRole('dialog');
		await fireEvent.submit(dialog.querySelector('form')!);
		await flushAsync();

		expect(onSubmit).toHaveBeenCalledOnce();
		expect(onSubmit.mock.calls[0][0].title).toBe(url);
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();

		pending.resolve(previewResponse(url, 'Late Title', 'Late description'));
		await flushAsync();
		expect(onSubmit).toHaveBeenCalledOnce();
	});

	it('cancels in-flight preview when swapping fields', async () => {
		const url = 'https://github.com/org/repo';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);

		render(QuickAddDialog, {
			props: { open: true, defaultTitle: url, defaultDescription: 'Draft note' }
		});
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();
		expect(screen.getByTestId('quick-add-link-preview-loading')).toBeTruthy();

		await fireEvent.click(screen.getByTestId('quick-add-swap'));
		await flushAsync();
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();

		pending.resolve(previewResponse(url, 'Late Title', 'Late description'));
		await flushAsync();

		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe('Draft note');
		expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe(url);
	});

	it('cancels in-flight preview when the dialog closes', async () => {
		const url = 'https://github.com/org/repo';
		const pending = deferred<LinkPreviewResponse>();
		vi.spyOn(linkPreview, 'preview').mockReturnValue(pending.promise);

		const { rerender } = render(QuickAddDialog, {
			props: { open: true, defaultTitle: url }
		});
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();
		expect(screen.getByTestId('quick-add-link-preview-loading')).toBeTruthy();

		await rerender({ open: false, defaultTitle: '' });
		await flushAsync();

		pending.resolve(previewResponse(url, 'Late Title', 'Late description'));
		await flushAsync();

		await rerender({ open: true, defaultTitle: '' });
		await flushAsync();
		expect(screen.queryByTestId('quick-add-link-preview-loading')).toBeNull();
		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe('');
	});

	it('keeps domain-based auto-label and project suggestions matching after preview replaces the title', async () => {
		const url = 'https://github.com/org/repo';
		labelsStore.setItems([label(3, 'code')]);
		projectsStore.setItems([project(1, 'Engineering')]);
		enableLinkTitles({
			autoLabels: [{ mask: 'github.com', labelIds: [3], ignoreCase: true }],
			projectSuggestions: [{ mask: 'github.com', projectIds: [1], ignoreCase: true }]
		});
		vi.spyOn(linkPreview, 'preview').mockResolvedValue(
			previewResponse(url, 'Release notes', 'Version 2.0')
		);

		render(QuickAddDialog, { props: { open: true, defaultTitle: url } });
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flushAsync();

		expect((screen.getByLabelText('Task names') as HTMLTextAreaElement).value).toBe(
			'Release notes'
		);
		expect(screen.getByRole('button', { name: 'Reject auto-label code' })).toBeTruthy();
		const hint = screen.getByText('Suggested projects:');
		expect(hint.parentElement!.textContent).toContain('Engineering');
	});
});
