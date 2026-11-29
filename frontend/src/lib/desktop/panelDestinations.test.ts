import { describe, expect, it } from 'vitest';
import { filterDestinationGroups, type DestinationGroup } from './panelDestinations';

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
