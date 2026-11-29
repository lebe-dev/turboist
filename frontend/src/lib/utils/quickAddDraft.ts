import type {
	AutoLabelRule,
	DayPart,
	Label,
	Priority,
	Project,
	ProjectSuggestionRule,
	TaskInput
} from '../api/types';
import { dayStartUtcInTz, toIsoUtc } from './format';
import { resolveProjectSuggestion } from './projectSuggestions';
import { findSharedLink, prefillFromShare } from './sharedContent';

/** Raw fields a web share, iOS share, clipboard or capture panel hands to Quick Add. */
export interface QuickAddSource {
	title?: string | null;
	text?: string | null;
	url?: string | null;
}

/** Content after a source has been normalized for the title, description and link fields. */
export interface QuickAddContent {
	title: string;
	description: string;
	/** Link carried by the source with tracking parameters removed; null for plain text. */
	url: string | null;
}

/** Page metadata that a preview can fill in without waiting for submission. */
export interface QuickAddMetadata {
	title?: string | null;
	description?: string | null;
}

/** Fields the user has already edited, so a late preview must not overwrite them. */
export interface QuickAddTouchedFields {
	title?: boolean;
	description?: boolean;
}

export interface QuickAddDraftDefaults {
	priority?: Priority;
	dayPart?: DayPart;
	/** Local day key (YYYY-MM-DD), empty when no date is set. */
	dueDate?: string;
	/** Explicit destination: null is Inbox; omit to let the rules decide. */
	projectId?: number | null;
	labelIds?: number[];
	parentId?: number | null;
	sectionId?: number | null;
}

/**
 * Everything Quick Add holds before submission.
 *
 * The title may contain several lines; each non-empty line becomes one task.
 * `projectId` keeps an explicit choice apart from "not chosen": null is Inbox,
 * a number is a project and undefined lets the suggestion rules pick.
 */
export interface QuickAddDraft {
	title: string;
	description: string;
	url: string | null;
	priority: Priority;
	dayPart: DayPart;
	dueDate: string;
	recurrenceRule: string | null;
	projectId?: number | null;
	labelIds: number[];
	/** True once labels were edited, so an empty set clears inherited ones. */
	labelsChanged: boolean;
	/** Auto-label names the user rejected; they are never offered again. */
	rejectedLabelNames: string[];
	parentId: number | null;
	sectionId: number | null;
}

export interface AutoLabelSuggestionInput {
	/** Text the rules run against: the title, or title, description and link for a capture. */
	text: string;
	rules: AutoLabelRule[];
	labels: Label[];
	/** Names already chosen by the user or the entrypoint. */
	explicitNames?: string[];
	/** Names the user rejected. */
	rejectedNames?: string[];
}

export interface QuickAddSubmissionTarget {
	projectId: number | null;
	labels: string[];
	parentId: number | null;
	sectionId: number | null;
}

export interface QuickAddSubmission {
	payload: TaskInput;
	target: QuickAddSubmissionTarget;
}

export interface QuickAddSubmitOptions {
	/** Labels by id, used to turn the draft ids into the names the API takes. */
	labels: Label[];
	projects: Project[];
	projectRules: ProjectSuggestionRule[];
	timezone?: string | null;
}

/** Turns shared or pasted text into the title, description and link fields. */
export function normalizeQuickAddSource(source: QuickAddSource): QuickAddContent {
	const prefill = prefillFromShare(source);
	return {
		title: prefill?.title ?? '',
		description: prefill?.description ?? '',
		url: findSharedLink(source)
	};
}

/** Builds a fresh draft from a source and the entrypoint defaults. */
export function createQuickAddDraft(
	source: QuickAddSource = {},
	defaults: QuickAddDraftDefaults = {}
): QuickAddDraft {
	const content = normalizeQuickAddSource(source);
	return {
		...content,
		priority: defaults.priority ?? 'no-priority',
		dayPart: defaults.dayPart ?? 'none',
		dueDate: defaults.dueDate ?? '',
		recurrenceRule: null,
		projectId: defaults.projectId,
		labelIds: [...(defaults.labelIds ?? [])],
		labelsChanged: false,
		rejectedLabelNames: [],
		parentId: defaults.parentId ?? null,
		sectionId: defaults.sectionId ?? null
	};
}

/**
 * Fills a draft from preview metadata.
 *
 * Edited fields keep what the user typed. The original link stays in the
 * description, appended when the metadata text did not carry it.
 */
export function applyQuickAddMetadata(
	draft: QuickAddDraft,
	metadata: QuickAddMetadata,
	touched: QuickAddTouchedFields = {}
): QuickAddDraft {
	const metaTitle = (metadata.title ?? '').trim();
	const metaDescription = (metadata.description ?? '').trim();
	let title = draft.title;
	let description = draft.description;
	if (metaTitle && !touched.title) title = metaTitle;
	if (metaDescription && !touched.description) description = metaDescription;
	if (!touched.description && draft.url && !description.includes(draft.url)) {
		description = description ? `${description}\n\n${draft.url}` : draft.url;
	}
	return { ...draft, title, description };
}

/**
 * Guarantees the source link survives when the user edited the description.
 *
 * A preview reply fills an untouched description with the page summary and the
 * link, and a bare link stays in the title so the server can enrich it. Once
 * the user edits the description first, that text is kept exactly as typed and
 * the link can be missing from the payload; appending it at save time keeps
 * the source without changing the user's words or repeating a link already
 * there.
 */
export function withSourceLinkInDescription(draft: QuickAddDraft): QuickAddDraft {
	if (!draft.url || draft.description.includes(draft.url)) return draft;
	const description = draft.description ? `${draft.description}\n\n${draft.url}` : draft.url;
	return { ...draft, description };
}

/**
 * Names of the auto labels the rules attach to a text.
 *
 * Rules run in order, unknown labels and duplicates are dropped, and labels
 * already chosen or rejected by the user are never offered.
 */
export function suggestAutoLabelNames(input: AutoLabelSuggestionInput): string[] {
	const explicit = input.explicitNames ?? [];
	const rejected = input.rejectedNames ?? [];
	const matched: string[] = [];
	const lowerText = input.text.toLowerCase();
	for (const rule of input.rules) {
		if (!rule.mask) continue;
		const haystack = rule.ignoreCase === false ? input.text : lowerText;
		const needle = rule.ignoreCase === false ? rule.mask : rule.mask.toLowerCase();
		if (!haystack.includes(needle)) continue;
		for (const id of rule.labelIds) {
			const name = input.labels.find((label) => label.id === id)?.name;
			if (!name) continue;
			if (matched.includes(name)) continue;
			if (explicit.includes(name)) continue;
			if (rejected.includes(name)) continue;
			matched.push(name);
		}
	}
	return matched;
}

/** Text the project and auto-label rules inspect for a draft. */
export function quickAddSuggestionText(
	draft: Pick<QuickAddDraft, 'title' | 'description' | 'url'>
): string {
	return [draft.title, draft.description, draft.url]
		.filter((value): value is string => !!value && value.trim() !== '')
		.join('\n');
}

/** Non-empty lines of a draft title; each becomes one task. */
export function splitQuickAddTitles(title: string): string[] {
	return title
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

/**
 * Maps a draft to the API payloads and targets Quick Add submits.
 *
 * The destination comes from the explicit draft choice or the first matching
 * project rule; otherwise it is Inbox (null). Labels become names, and rejected
 * auto labels travel as `removedAutoLabels`.
 */
export function buildQuickAddSubmissions(
	draft: QuickAddDraft,
	options: QuickAddSubmitOptions
): QuickAddSubmission[] {
	const destination = resolveProjectSuggestion(
		options.projectRules,
		quickAddSuggestionText(draft),
		options.projects,
		{ choice: draft.projectId }
	);
	const labelNames = draft.labelIds
		.map((id) => options.labels.find((label) => label.id === id)?.name)
		.filter((name): name is string => !!name);
	const commonPayload = {
		description: draft.description.trim() || undefined,
		priority: draft.priority,
		dayPart: draft.dayPart,
		dueAt:
			destination.projectId !== null && draft.dueDate
				? toIsoUtc(dayStartUtcInTz(draft.dueDate, options.timezone ?? null))
				: null,
		dueHasTime: false as const,
		recurrenceRule: draft.recurrenceRule,
		labels:
			draft.parentId !== null && labelNames.length === 0 && !draft.labelsChanged
				? undefined
				: labelNames,
		removedAutoLabels:
			draft.rejectedLabelNames.length > 0 ? [...draft.rejectedLabelNames] : undefined
	};
	const target: QuickAddSubmissionTarget = {
		projectId: destination.projectId,
		labels: labelNames,
		parentId: draft.parentId,
		sectionId: draft.sectionId
	};
	return splitQuickAddTitles(draft.title).map((title) => ({
		payload: { ...commonPayload, title },
		target
	}));
}
