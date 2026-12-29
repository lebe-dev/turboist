import { describe, expect, it } from 'vitest';
import type { Project } from '$lib/api/types';
import type { RecentEntry } from '$lib/utils/quickSwitcher';
import {
	filterDestinationGroups,
	groupPanelProjects,
	type DestinationGroup
} from './panelDestinations';

const groups: DestinationGroup[] = [
	{ id: 'inbox', label: '', items: [{ value: '', title: 'Inbox' }] },
	{
		id: 'recent-projects',
		label: 'Recent projects',
		items: [
			{ value: '4', title: 'Deep Reader · Today' },
			{ value: '3', title: 'Рассказ «Провал» · Today' }
		]
	},
	{
		id: 'recent-tasks',
		label: 'Recent tasks',
		items: [{ value: 'task:13', title: 'Fix the header' }]
	}
];

describe('filterDestinationGroups', () => {
	it('keeps every group for a blank query', () => {
		expect(filterDestinationGroups(groups, '   ')).toEqual(groups);
	});

	it('filters rows case-insensitively and drops the groups left empty', () => {
		expect(filterDestinationGroups(groups, 'FIX')).toEqual([
			{
				id: 'recent-tasks',
				label: 'Recent tasks',
				items: [{ value: 'task:13', title: 'Fix the header' }]
			}
		]);
	});

	it('folds Cyrillic and Latin alike', () => {
		expect(filterDestinationGroups(groups, 'провал').map((group) => group.id)).toEqual([
			'recent-projects'
		]);
	});

	it('matches the Today marker in the row text', () => {
		const shown = filterDestinationGroups(groups, 'today');
		expect(shown.flatMap((group) => group.items.map((item) => item.title))).toEqual([
			'Deep Reader · Today',
			'Рассказ «Провал» · Today'
		]);
	});

	it('finds nothing when the query matches no row', () => {
		expect(filterDestinationGroups(groups, 'zzz')).toEqual([]);
	});
});

describe('groupPanelProjects', () => {
	const proj = (id: number) => ({ id, title: `Project ${id}` }) as Project;
	const projectEntry = (id: number): RecentEntry => ({
		kind: 'project',
		id,
		title: `Project ${id}`,
		labels: []
	});
	const taskEntry = (id: number, projectId?: number | null): RecentEntry => ({
		kind: 'task',
		id,
		title: `Task ${id}`,
		labels: [],
		projectId
	});

	it('includes projects from recent task entries in recency order', () => {
		const projects = [1, 2, 3, 4].map(proj);
		const history: RecentEntry[] = [
			taskEntry(10, 4),
			taskEntry(11, null),
			projectEntry(2),
			taskEntry(12, 4),
			taskEntry(13, 1)
		];
		const result = groupPanelProjects(projects, history, [3]);
		expect(result.recent.map((p) => p.id)).toEqual([4, 2, 1]);
		expect(result.today.map((p) => p.id)).toEqual([3]);
		expect(result.other).toEqual([]);
	});

	it('ignores missing projects referenced by recent tasks', () => {
		const projects = [1, 2].map(proj);
		const history: RecentEntry[] = [taskEntry(10, 999), taskEntry(11, 2)];
		const result = groupPanelProjects(projects, history, []);
		expect(result.recent.map((p) => p.id)).toEqual([2]);
		expect(result.other.map((p) => p.id)).toEqual([1]);
	});
});
