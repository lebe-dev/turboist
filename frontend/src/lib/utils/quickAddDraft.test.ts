import { describe, expect, it } from 'vitest';
import type { AutoLabelRule, Label, Project, ProjectSuggestionRule } from '../api/types';
import {
	applyQuickAddMetadata,
	buildQuickAddSubmissions,
	createQuickAddDraft,
	normalizeQuickAddSource,
	quickAddSuggestionText,
	splitQuickAddTitles,
	suggestAutoLabelNames,
	withSourceLinkInDescription,
	type QuickAddDraft
} from './quickAddDraft';

function project(id: number, title: string, status: Project['status'] = 'open'): Project {
	return {
		id,
		contextId: 1,
		title,
		description: '',
		color: '#fff',
		status,
		projectType: 'generic',
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		labels: [],
		troikiCategory: null,
		createdAt: '',
		updatedAt: ''
	};
}

function label(id: number, name: string): Label {
	return {
		id,
		name,
		color: 'blue',
		description: '',
		isFavourite: false,
		isPrivate: false,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};
}

function autoRule(mask: string, labelIds: number[], ignoreCase = true): AutoLabelRule {
	return { mask, labelIds, ignoreCase };
}

function projectRule(mask: string, projectIds: number[], ignoreCase = true): ProjectSuggestionRule {
	return { mask, projectIds, ignoreCase };
}

const projects = [project(1, 'Zebra'), project(2, 'Alpha'), project(3, 'Done', 'completed')];
const labels = [label(3, 'bug'), label(4, 'urgent')];

describe('normalizeQuickAddSource', () => {
	it('uses an explicit url as the title and keeps the page title in the description', () => {
		expect(normalizeQuickAddSource({ title: 'Some page', url: 'https://example.com/a' })).toEqual({
			title: 'https://example.com/a',
			description: 'Some page',
			url: 'https://example.com/a'
		});
	});

	it('extracts a link from text shared by another app', () => {
		expect(
			normalizeQuickAddSource({ text: 'Look at this: https://habr.com/ru/articles/1/.' })
		).toEqual({
			title: 'https://habr.com/ru/articles/1/',
			description: 'Look at this:',
			url: 'https://habr.com/ru/articles/1/'
		});
	});

	it('finds a link in the title and drops the words around it', () => {
		expect(normalizeQuickAddSource({ title: 'Video https://youtu.be/x' })).toEqual({
			title: 'https://youtu.be/x',
			description: 'Video',
			url: 'https://youtu.be/x'
		});
	});

	it('strips tracking parameters from the link', () => {
		const content = normalizeQuickAddSource({
			url: 'https://example.com/a?utm_source=mail&id=7#top'
		});
		expect(content.url).toBe('https://example.com/a?id=7#top');
		expect(content.title).toBe('https://example.com/a?id=7#top');
	});

	it('does not repeat a title already present in the share text', () => {
		expect(
			normalizeQuickAddSource({ title: 'Video', text: 'Video https://youtu.be/x', url: '' })
		).toEqual({
			title: 'https://youtu.be/x',
			description: 'Video',
			url: 'https://youtu.be/x'
		});
	});

	it('keeps plain text without a link as a title and description', () => {
		expect(normalizeQuickAddSource({ title: 'Buy milk', text: 'two litres' })).toEqual({
			title: 'Buy milk',
			description: 'two litres',
			url: null
		});
	});

	it('falls back to the text field when the title is empty', () => {
		expect(normalizeQuickAddSource({ title: '', text: 'Buy milk' })).toEqual({
			title: 'Buy milk',
			description: '',
			url: null
		});
	});

	it('returns empty content for an empty source', () => {
		expect(normalizeQuickAddSource({ title: ' ', text: null })).toEqual({
			title: '',
			description: '',
			url: null
		});
	});
});

describe('createQuickAddDraft', () => {
	it('starts with Inbox undecided so the rules may pick a project', () => {
		const draft = createQuickAddDraft({ text: 'Buy milk' });
		expect(draft.projectId).toBeUndefined();
		expect(draft.priority).toBe('no-priority');
		expect(draft.dayPart).toBe('none');
		expect(draft.dueDate).toBe('');
		expect(draft.rejectedLabelNames).toEqual([]);
	});

	it('applies entrypoint defaults', () => {
		const draft = createQuickAddDraft(
			{ url: 'https://example.com/a' },
			{
				priority: 'high',
				dayPart: 'morning',
				dueDate: '2026-05-01',
				projectId: null,
				labelIds: [3],
				parentId: 7,
				sectionId: 2
			}
		);
		expect(draft).toMatchObject({
			title: 'https://example.com/a',
			url: 'https://example.com/a',
			priority: 'high',
			dayPart: 'morning',
			dueDate: '2026-05-01',
			projectId: null,
			labelIds: [3],
			parentId: 7,
			sectionId: 2
		});
	});
});

describe('applyQuickAddMetadata', () => {
	const linked = createQuickAddDraft({ url: 'https://example.com/post' });

	it('fills untouched fields and keeps the link in the description', () => {
		const draft = applyQuickAddMetadata(linked, {
			title: 'Post title',
			description: 'Post summary'
		});
		expect(draft.title).toBe('Post title');
		expect(draft.description).toBe('Post summary\n\nhttps://example.com/post');
	});

	it('keeps an edited title', () => {
		const draft = applyQuickAddMetadata(
			{ ...linked, title: 'My name for it' },
			{ title: 'Post title' },
			{ title: true }
		);
		expect(draft.title).toBe('My name for it');
	});

	it('does not touch a description the user edited', () => {
		const draft = applyQuickAddMetadata(
			{ ...linked, description: 'my note' },
			{ description: 'Post summary' },
			{ description: true }
		);
		expect(draft.description).toBe('my note');
	});

	it('does not repeat a link already present in the metadata description', () => {
		const draft = applyQuickAddMetadata(linked, {
			description: 'Post summary https://example.com/post'
		});
		expect(draft.description).toBe('Post summary https://example.com/post');
	});
});

describe('suggestAutoLabelNames', () => {
	it('returns nothing when no rule matches', () => {
		expect(
			suggestAutoLabelNames({ text: 'buy milk', rules: [autoRule('crash', [3])], labels })
		).toEqual([]);
	});

	it('returns the labels of every matching rule in rule order', () => {
		const rules = [autoRule('crash', [4]), autoRule('save', [3, 4])];
		expect(suggestAutoLabelNames({ text: 'Crash on save', rules, labels })).toEqual([
			'urgent',
			'bug'
		]);
	});

	it('respects ignoreCase=false', () => {
		const rules = [autoRule('Crash', [3], false)];
		expect(suggestAutoLabelNames({ text: 'crash', rules, labels })).toEqual([]);
		expect(suggestAutoLabelNames({ text: 'Crash', rules, labels })).toEqual(['bug']);
	});

	it('skips labels the user already chose', () => {
		expect(
			suggestAutoLabelNames({
				text: 'Crash',
				rules: [autoRule('crash', [3, 4])],
				labels,
				explicitNames: ['bug']
			})
		).toEqual(['urgent']);
	});

	it('never offers rejected labels again', () => {
		expect(
			suggestAutoLabelNames({
				text: 'Crash',
				rules: [autoRule('crash', [3, 4])],
				labels,
				rejectedNames: ['bug']
			})
		).toEqual(['urgent']);
	});

	it('drops unknown label ids', () => {
		expect(
			suggestAutoLabelNames({ text: 'Crash', rules: [autoRule('crash', [999, 3])], labels })
		).toEqual(['bug']);
	});
});

describe('quickAddSuggestionText', () => {
	it('joins the title, description and link that rules inspect', () => {
		expect(
			quickAddSuggestionText({
				title: 'Deploy api',
				description: 'https://example.com/deploy',
				url: 'https://example.com/deploy'
			})
		).toBe('Deploy api\nhttps://example.com/deploy\nhttps://example.com/deploy');
	});
});

describe('splitQuickAddTitles', () => {
	it('turns each non-empty line into one title', () => {
		expect(splitQuickAddTitles(' One\n\n Two \n')).toEqual(['One', 'Two']);
	});
});

describe('buildQuickAddSubmissions', () => {
	const options = {
		labels,
		projects,
		projectRules: [projectRule('deploy', [1])],
		timezone: 'UTC'
	};

	function draft(patch: Partial<QuickAddDraft> = {}): QuickAddDraft {
		return { ...createQuickAddDraft({ text: 'Buy milk' }), ...patch };
	}

	it('defaults to Inbox when no rule matches', () => {
		const [submission] = buildQuickAddSubmissions(draft(), options);
		expect(submission.target.projectId).toBeNull();
		expect(submission.payload.title).toBe('Buy milk');
	});

	it('uses a matching project rule', () => {
		const [submission] = buildQuickAddSubmissions(draft({ title: 'Deploy api' }), options);
		expect(submission.target.projectId).toBe(1);
	});

	it('keeps an explicit project choice over a matching rule', () => {
		const [submission] = buildQuickAddSubmissions(
			draft({ title: 'Deploy api', projectId: 2 }),
			options
		);
		expect(submission.target.projectId).toBe(2);
	});

	it('keeps an explicit Inbox choice over a matching rule', () => {
		const [submission] = buildQuickAddSubmissions(
			draft({ title: 'Deploy api', projectId: null }),
			options
		);
		expect(submission.target.projectId).toBeNull();
	});

	it('sends no due date for Inbox and converts it for a project', () => {
		const [inbox] = buildQuickAddSubmissions(
			draft({ title: 'Buy milk', dueDate: '2026-05-01' }),
			options
		);
		expect(inbox.payload.dueAt).toBeNull();
		const [filed] = buildQuickAddSubmissions(
			draft({ title: 'Deploy api', dueDate: '2026-05-01' }),
			options
		);
		expect(filed.payload.dueAt).toBe('2026-05-01T00:00:00.000Z');
	});

	it('maps selected and rejected labels', () => {
		const [submission] = buildQuickAddSubmissions(
			draft({ labelIds: [3, 999], rejectedLabelNames: ['urgent'] }),
			options
		);
		expect(submission.payload.labels).toEqual(['bug']);
		expect(submission.payload.removedAutoLabels).toEqual(['urgent']);
		expect(submission.target.labels).toEqual(['bug']);
	});

	it('omits labels under a parent until the user edits them', () => {
		const [untouched] = buildQuickAddSubmissions(draft({ parentId: 7 }), options);
		expect(untouched.payload.labels).toBeUndefined();
		const [edited] = buildQuickAddSubmissions(draft({ parentId: 7, labelsChanged: true }), options);
		expect(edited.payload.labels).toEqual([]);
	});

	it('creates one submission per non-empty title line', () => {
		const submissions = buildQuickAddSubmissions(
			draft({ title: 'One\n\n Two ', description: 'shared note' }),
			options
		);
		expect(submissions.map((s) => s.payload.title)).toEqual(['One', 'Two']);
		expect(submissions.every((s) => s.payload.description === 'shared note')).toBe(true);
		expect(submissions.every((s) => s.target === submissions[0].target)).toBe(true);
	});

	it('returns no submissions for an empty title', () => {
		expect(buildQuickAddSubmissions(draft({ title: '  ' }), options)).toEqual([]);
	});
});

describe('withSourceLinkInDescription', () => {
	const link = 'https://example.com/a';

	it('appends the link once when an edited description lost it', () => {
		const draft = createQuickAddDraft({ url: link });
		draft.description = 'My own notes';
		const once = withSourceLinkInDescription(draft);
		expect(once.description).toBe(`My own notes\n\n${link}`);
		expect(withSourceLinkInDescription(once).description).toBe(once.description);
	});

	it('keeps a description that already contains the link', () => {
		const draft = createQuickAddDraft({ url: link });
		draft.description = `My notes ${link}`;
		expect(withSourceLinkInDescription(draft)).toEqual(draft);
	});

	it('does not change a draft without a link', () => {
		const draft = createQuickAddDraft({ title: 'Plain task' });
		expect(withSourceLinkInDescription(draft)).toEqual(draft);
	});
});
