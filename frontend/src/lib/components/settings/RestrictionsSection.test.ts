import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { patchSettingsMock, updateProjectMock, toastMock } = vi.hoisted(() => ({
	patchSettingsMock: vi.fn(),
	updateProjectMock: vi.fn(),
	toastMock: { success: vi.fn(), error: vi.fn() }
}));

vi.mock('svelte-sonner', () => ({ toast: toastMock }));
vi.mock('$lib/api/client', () => ({ getApiClient: () => ({}) }));
vi.mock('$lib/api/endpoints/settings', () => ({ settings: { patch: patchSettingsMock } }));
vi.mock('$lib/api/endpoints/projects', () => ({ projects: { update: updateProjectMock } }));

import type { Project } from '$lib/api/types';
import { projectsStore } from '$lib/stores/projects.svelte';
import { settingsStore } from '$lib/stores/settings.svelte';
import { todayLockStore } from '$lib/stores/todayLock.svelte';
import { weekLockStore } from '$lib/stores/weekLock.svelte';
import RestrictionsSection from './RestrictionsSection.svelte';

function makeProject(over: Partial<Project> = {}): Project {
	return {
		id: 1,
		contextId: 1,
		title: 'Work',
		description: '',
		color: '#3b82f6',
		status: 'open',
		projectType: 'generic',
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		labels: [],
		troikiCategory: null,
		todayLockExempt: false,
		weekLockExempt: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
		...over
	};
}

beforeEach(() => {
	settingsStore.clear();
	projectsStore.clear();
	todayLockStore.clear();
	weekLockStore.clear();
	patchSettingsMock.mockReset();
	updateProjectMock.mockReset();
	toastMock.success.mockReset();
	toastMock.error.mockReset();
});

afterEach(() => {
	vi.clearAllMocks();
});

describe('RestrictionsSection', () => {
	it('toggles weekLockEnabled via settings API', async () => {
		patchSettingsMock.mockResolvedValue({ ...settingsStore.value, weekLockEnabled: true });
		render(RestrictionsSection);

		const toggle = screen.getByRole('switch', { name: 'Enable weekly lock control' });
		expect(toggle.getAttribute('aria-checked')).toBe('false');

		await fireEvent.click(toggle);
		await waitFor(() =>
			expect(patchSettingsMock).toHaveBeenCalledWith(expect.anything(), { weekLockEnabled: true })
		);
		expect(settingsStore.weekLockEnabled).toBe(true);
		expect(toastMock.success).toHaveBeenCalledOnce();
	});

	it('displays active lock status for Today and Week locks', () => {
		const future = new Date(Date.now() + 2 * 3_600_000).toISOString();
		todayLockStore.setUntil(future);
		render(RestrictionsSection);

		expect(screen.getByText(/Active until/)).toBeTruthy();
		expect(screen.getByText('Not active')).toBeTruthy();
	});

	it('toggles todayLockExempt and weekLockExempt per open project', async () => {
		const p1 = makeProject({ id: 1, title: 'Work' });
		const p2 = makeProject({ id: 2, title: 'Archived', status: 'archived' });
		projectsStore.setItems([p1, p2]);
		updateProjectMock.mockImplementation(async (_client, _id, input) => ({
			...p1,
			...input
		}));

		render(RestrictionsSection);

		expect(screen.getByText('Work')).toBeTruthy();
		expect(screen.queryByText('Archived')).toBeNull();

		const todaySwitch = screen.getByRole('switch', { name: 'Exempt Work from Today lock' });
		const weekSwitch = screen.getByRole('switch', { name: 'Exempt Work from Week lock' });

		await fireEvent.click(todaySwitch);
		await waitFor(() =>
			expect(updateProjectMock).toHaveBeenCalledWith(expect.anything(), 1, {
				todayLockExempt: true
			})
		);
		expect(projectsStore.items[0].todayLockExempt).toBe(true);

		await fireEvent.click(weekSwitch);
		await waitFor(() =>
			expect(updateProjectMock).toHaveBeenCalledWith(expect.anything(), 1, {
				weekLockExempt: true
			})
		);
		expect(projectsStore.items[0].weekLockExempt).toBe(true);
	});

	it('displays read-only list of actively work-locked projects', () => {
		const future = new Date(Date.now() + 5 * 24 * 3_600_000).toISOString();
		const past = new Date(Date.now() - 3_600_000).toISOString();
		projectsStore.setItems([
			makeProject({ id: 1, title: 'Paused Project', workLockedUntil: future }),
			makeProject({ id: 2, title: 'Expired Lock', workLockedUntil: past }),
			makeProject({ id: 3, title: 'Open Project', workLockedUntil: null })
		]);

		render(RestrictionsSection);

		const list = screen.getByTestId('locked-projects-list');
		expect(list.textContent).toContain('Locked projects');
		expect(list.textContent).toContain('Paused Project');
		expect(list.textContent).toContain('Active until');
		expect(list.textContent).not.toContain('Expired Lock');
		expect(list.textContent).not.toContain('Open Project');
	});

	it('omits locked projects list when no project has an active work lock', () => {
		projectsStore.setItems([makeProject({ id: 1, title: 'Work', workLockedUntil: null })]);
		render(RestrictionsSection);

		expect(screen.queryByTestId('locked-projects-list')).toBeNull();
	});
});
