import type { ApiClient } from '$lib/api/client';
import { projects as projectsApi } from '$lib/api/endpoints/projects';
import { sections as sectionsApi } from '$lib/api/endpoints/sections';
import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
import type { Label, Project, ProjectSuggestionRule, Task } from '$lib/api/types';
import {
	buildQuickAddSubmissions,
	normalizeQuickAddSource,
	type QuickAddDraft
} from '$lib/utils/quickAddDraft';

export type ClipboardPayload =
	| { kind: 'text'; text: string }
	| { kind: 'empty' }
	| { kind: 'unsupported' };

/**
 * What an explicit paste should do to the current draft.
 *
 * `apply` replaces an empty draft with the normalized clipboard content,
 * `choose` keeps a non-empty draft and hands the text back so the user can pick
 * "Replace draft" explicitly, and `empty`/`unsupported` leave everything as it
 * was.
 */
export type PastePlan =
	| { kind: 'empty' }
	| { kind: 'unsupported' }
	| { kind: 'apply'; draft: QuickAddDraft }
	| { kind: 'choose'; text: string };

export function hasDraftContent(
	draft: Pick<QuickAddDraft, 'title' | 'description' | 'url'>
): boolean {
	return Boolean(draft.title.trim() || draft.description.trim() || draft.url);
}

/** Fill the title, description and link from pasted or dropped text. */
export function applyClipboardText(draft: QuickAddDraft, text: string): QuickAddDraft {
	const content = normalizeQuickAddSource({ text });
	return {
		...draft,
		title: content.title,
		description: content.description,
		url: content.url
	};
}

export function planPaste(
	draft: QuickAddDraft,
	payload: ClipboardPayload,
	options: { replace?: boolean } = {}
): PastePlan {
	if (payload.kind === 'empty') return { kind: 'empty' };
	if (payload.kind === 'unsupported') return { kind: 'unsupported' };
	const text = payload.text.trim();
	if (!text) return { kind: 'empty' };
	if (options.replace === true || !hasDraftContent(draft)) {
		return { kind: 'apply', draft: applyClipboardText(draft, text) };
	}
	return { kind: 'choose', text };
}

export interface PanelSubmitOptions {
	labels: Label[];
	projects: Project[];
	projectRules: ProjectSuggestionRule[];
	onCreated?: (task: Task) => void;
}

export interface PanelSubmitOutcome {
	/** Number of tasks the draft produced. */
	count: number;
	/** At least one task was queued in the shared outbox instead of sent. */
	queued: boolean;
}

export interface PanelSaverOptions {
	getClient: () => ApiClient;
	getSubmitOptions: () => PanelSubmitOptions;
	/** Called once when the draft landed in the shared outbox. */
	onQueued?: () => void;
}

/**
 * Bind the panel's save action to the shared client and workspace data. A
 * queued draft asks the shared replay engine for one drain through `onQueued`;
 * the engine's lease decides which window actually sends.
 */
export function createPanelSaver(options: PanelSaverOptions) {
	return async (draft: QuickAddDraft): Promise<PanelSubmitOutcome> => {
		const outcome = await submitPanelDraft(options.getClient(), draft, options.getSubmitOptions());
		if (outcome.queued) options.onQueued?.();
		return outcome;
	};
}

/**
 * Submit a panel draft through the shared Quick Add mapping and the offline
 * aware client. One title line is one request; a queued task answers with a
 * negative id, which is how the caller knows to ask the shared replay engine
 * for one drain.
 */
export async function submitPanelDraft(
	client: ApiClient,
	draft: QuickAddDraft,
	options: PanelSubmitOptions
): Promise<PanelSubmitOutcome> {
	const submissions = buildQuickAddSubmissions(draft, {
		labels: options.labels,
		projects: options.projects,
		projectRules: options.projectRules,
		timezone: null
	});
	let queued = false;
	for (const submission of submissions) {
		const { parentId, projectId, sectionId } = submission.target;
		let payload = submission.payload;
		// Unlike the full dialog, the panel has no label picker to seed project defaults.
		if (parentId === null && projectId !== null && !draft.labelsChanged) {
			const project = options.projects.find((item) => item.id === projectId);
			const defaults = project?.labels?.map(({ name }) => name) ?? [];
			if (defaults.length > 0) {
				payload = { ...payload, labels: [...new Set([...(payload.labels ?? []), ...defaults])] };
			}
		}
		let created: Task;
		if (parentId !== null) {
			created = await tasksApi.createSubtask(client, parentId, payload);
		} else if (projectId === null) {
			created = await tasksApi.createInbox(client, payload);
		} else if (sectionId !== null) {
			created = await sectionsApi.createTask(client, sectionId, payload);
		} else {
			created = await projectsApi.createTask(client, projectId, payload);
		}
		if (created.id < 0) queued = true;
		options.onCreated?.(created);
	}
	return { count: submissions.length, queued };
}
