import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { lockProjectMock, toastMock } = vi.hoisted(() => ({
	lockProjectMock: vi.fn(),
	toastMock: { success: vi.fn(), error: vi.fn() }
}));

vi.mock('svelte-sonner', () => ({ toast: toastMock }));
vi.mock('$lib/api/client', () => ({ getApiClient: () => ({}) }));
vi.mock('$lib/api/endpoints/projects', () => ({ projects: { lock: lockProjectMock } }));

import type { Project } from '$lib/api/types';
import { projectsStore } from '$lib/stores/projects.svelte';
import { nowStore } from '$lib/stores/now.svelte';
import { dayKeyInTz, shiftDayKey } from '$lib/utils/format';
import { maxProjectLockDate } from '$lib/utils/projectLock';
import ProjectLockDialog from './ProjectLockDialog.svelte';

function makeProject(over: Partial<Project> = {}): Project {
	return {
		id: 7,
		contextId: 1,
		title: 'Side Quest',
		description: '',
		color: '#10b981',
		status: 'open',
		projectType: 'generic',
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		labels: [],
		troikiCategory: null,
		workLockedUntil: null,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
		...over
	};
}

beforeEach(() => {
	projectsStore.clear();
	lockProjectMock.mockReset();
	toastMock.success.mockReset();
	toastMock.error.mockReset();
});

describe('ProjectLockDialog', () => {
	it('shows irreversible warning, caps date input at 1 month, and submits selected date', async () => {
		const project = makeProject();
		projectsStore.setItems([project]);
		const todayKey = dayKeyInTz(nowStore.now, null);
		const in7Days = shiftDayKey(todayKey, 7);
		const maxDate = maxProjectLockDate(nowStore.now, null);
		const updated = { ...project, workLockedUntil: `${in7Days}T00:00:00.000Z` };
		lockProjectMock.mockResolvedValue(updated);
		const onLocked = vi.fn();

		render(ProjectLockDialog, {
			props: { open: true, project, onLocked }
		});

		const warning = await screen.findByTestId('project-lock-warning');
		expect(warning.textContent).toContain('cannot be lifted or shortened early');

		const input = screen.getByTestId('project-lock-date-input') as HTMLInputElement;
		expect(input.min).toBe(shiftDayKey(todayKey, 1));
		expect(input.max).toBe(maxDate);

		await fireEvent.click(screen.getByTestId('project-lock-preset-7d'));
		expect(input.value).toBe(in7Days);

		await fireEvent.click(screen.getByTestId('project-lock-confirm'));

		await waitFor(() => expect(lockProjectMock).toHaveBeenCalledWith(expect.anything(), 7, in7Days));
		expect(onLocked).toHaveBeenCalledWith(updated);
		expect(projectsStore.items[0].workLockedUntil).toBe(updated.workLockedUntil);
		expect(toastMock.success).toHaveBeenCalledOnce();
	});

	it('renders extend mode with current lock notice and disables shorter presets', async () => {
		const todayKey = dayKeyInTz(nowStore.now, null);
		const lockedUntilDate = shiftDayKey(todayKey, 10);
		const project = makeProject({ workLockedUntil: `${lockedUntilDate}T00:00:00.000Z` });

		render(ProjectLockDialog, {
			props: { open: true, project }
		});

		await screen.findByTestId('project-lock-current');
		const preset7d = screen.getByTestId('project-lock-preset-7d') as HTMLButtonElement;
		const preset14d = screen.getByTestId('project-lock-preset-14d') as HTMLButtonElement;
		expect(preset7d.disabled).toBe(true);
		expect(preset14d.disabled).toBe(false);

		const input = screen.getByTestId('project-lock-date-input') as HTMLInputElement;
		expect(input.min).toBe(shiftDayKey(lockedUntilDate, 1));
		expect(screen.getByTestId('project-lock-confirm').textContent).toContain('Extend lock');
	});

	it('disables confirmation when already locked at the 1-month maximum', async () => {
		const maxDate = maxProjectLockDate(nowStore.now, null);
		const project = makeProject({ workLockedUntil: `${maxDate}T00:00:00.000Z` });

		render(ProjectLockDialog, {
			props: { open: true, project }
		});

		await screen.findByTestId('project-lock-max-reached');
		const confirmBtn = screen.getByTestId('project-lock-confirm') as HTMLButtonElement;
		expect(confirmBtn.disabled).toBe(true);
	});
});
