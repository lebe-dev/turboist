import { render, screen, fireEvent } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('$lib/stores/troiki.svelte', () => ({
	troikiStore: {
		value: {
			important: { capacity: 1, projects: [] },
			medium: { capacity: 2, projects: [] },
			rest: { capacity: 3, projects: [] },
			started: false
		},
		load: vi.fn().mockResolvedValue(undefined)
	}
}));

import type { Project } from '$lib/api/types';
import ProjectHeader from './ProjectHeader.svelte';

function makeProject(over: Partial<Project> = {}): Project {
	return {
		id: 1,
		contextId: 1,
		title: 'Focus Project',
		description: '',
		color: '#3b82f6',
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

describe('ProjectHeader work lock indicator', () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it('renders no lock badge when project is unlocked or lock expired', () => {
		render(ProjectHeader, {
			props: { project: makeProject({ workLockedUntil: null }) }
		});
		expect(screen.queryByTestId('project-work-lock-badge')).toBeNull();
	});

	it('renders padlock badge with unlock date when project is actively locked', () => {
		const future = new Date(Date.now() + 5 * 24 * 3_600_000).toISOString();
		render(ProjectHeader, {
			props: { project: makeProject({ workLockedUntil: future }) }
		});
		const badge = screen.getByTestId('project-work-lock-badge');
		expect(badge.textContent).toContain('Locked until');
	});

	it('shows "Lock project" in dropdown menu for unlocked open project and calls onLock', async () => {
		const onLock = vi.fn();
		render(ProjectHeader, {
			props: { project: makeProject({ workLockedUntil: null }), onLock }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Project actions' }));
		const item = await screen.findByTestId('project-lock-menu-item');
		expect(item.textContent).toContain('Lock project');
		await fireEvent.click(item);
		expect(onLock).toHaveBeenCalledOnce();
	});

	it('shows "Extend lock" in dropdown menu when project is already locked', async () => {
		const future = new Date(Date.now() + 5 * 24 * 3_600_000).toISOString();
		render(ProjectHeader, {
			props: { project: makeProject({ workLockedUntil: future }), onLock: vi.fn() }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Project actions' }));
		const item = await screen.findByTestId('project-lock-menu-item');
		expect(item.textContent).toContain('Extend lock');
	});

	it('hides lock action for non-open projects', async () => {
		render(ProjectHeader, {
			props: { project: makeProject({ status: 'archived' }), onLock: vi.fn() }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Project actions' }));
		expect(screen.queryByTestId('project-lock-menu-item')).toBeNull();
	});
});
