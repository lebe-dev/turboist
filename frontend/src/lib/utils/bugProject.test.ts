import { describe, expect, it } from 'vitest';
import { findBugProjectId } from './bugProject';

describe('findBugProjectId', () => {
	it('finds the Turboist project regardless of case and surrounding spaces', () => {
		expect(
			findBugProjectId([
				{ id: 1, title: 'Toolbox' },
				{ id: 7, title: ' turboist ' }
			])
		).toBe(7);
	});

	it('has no destination while the workspace has no Turboist project', () => {
		expect(findBugProjectId([{ id: 1, title: 'Toolbox' }])).toBeNull();
	});
});
