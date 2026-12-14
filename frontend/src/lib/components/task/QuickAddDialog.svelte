<script lang="ts">
	import LockSimpleIcon from 'phosphor-svelte/lib/LockSimple';
	import { Dialog as DialogPrimitive, Popover as PopoverPrimitive } from 'bits-ui';
	import { onDestroy, tick, untrack } from 'svelte';
	import { cleanLinksOnPaste } from '$lib/actions/cleanLinksOnPaste';
	import { parseDate, type DateValue } from '@internationalized/date';
	import { Button } from '$lib/components/ui/button';
	import { Calendar } from '$lib/components/ui/calendar';
	import { getApiClient } from '$lib/api/client';
	import { linkPreview } from '$lib/api/endpoints/linkPreview';
	import type { DayPart, Priority, TaskInput } from '$lib/api/types';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { recentProjectsStore } from '$lib/stores/recentProjects.svelte';
	import { todayProjectsStore } from '$lib/stores/todayProjects.svelte';
	import { todayLockStore } from '$lib/stores/todayLock.svelte';
	import { wouldTodayLockRefuse } from '$lib/utils/todayLock';
	import { weekLockStore } from '$lib/stores/weekLock.svelte';
	import { wouldWeekLockRefuse } from '$lib/utils/weekLock';
	import { formatProjectLockUntil, wouldProjectLockRefuse } from '$lib/utils/projectLock';
	import { labelsStore } from '$lib/stores/labels.svelte';
	import { configStore } from '$lib/stores/config.svelte';
	import { appSettingsStore } from '$lib/stores/appSettings.svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import PriorityPicker from './PriorityPicker.svelte';
	import DayPartPicker from './DayPartPicker.svelte';
	import LabelPicker from '$lib/components/label/LabelPicker.svelte';
	import { shiftDayKey, weekRangeKeys } from '$lib/utils/format';
	import { findBugProjectId } from '$lib/utils/bugProject';
	import { matchProjectSuggestions } from '$lib/utils/projectSuggestions';
	import { createLinkPreviewScheduler, requestedPreviewUrl } from '$lib/utils/linkPreview';
	import {
		applyQuickAddMetadata,
		buildQuickAddSubmissions,
		quickAddSuggestionText,
		suggestAutoLabelNames,
		withSourceLinkInDescription,
		type QuickAddDraft
	} from '$lib/utils/quickAddDraft';
	import { nowStore } from '$lib/stores/now.svelte';
	import XIcon from 'phosphor-svelte/lib/X';
	import ArrowsDownUpIcon from 'phosphor-svelte/lib/ArrowsDownUp';
	import ArrowElbowUpLeftIcon from 'phosphor-svelte/lib/ArrowElbowUpLeft';
	import DotsThreeIcon from 'phosphor-svelte/lib/DotsThree';
	import SparkleIcon from 'phosphor-svelte/lib/Sparkle';
	import MagnifyingGlassIcon from 'phosphor-svelte/lib/MagnifyingGlass';
	import CheckIcon from 'phosphor-svelte/lib/Check';
	import StackIcon from 'phosphor-svelte/lib/Stack';
	import WarningIcon from 'phosphor-svelte/lib/Warning';
	import PushPinIcon from 'phosphor-svelte/lib/PushPin';
	import BugIcon from 'phosphor-svelte/lib/Bug';
	import SpinnerIcon from 'phosphor-svelte/lib/Spinner';
	import { t, locale } from '$lib/i18n';

	let {
		open = $bindable(false),
		defaultTitle = '',
		defaultDescription = '',
		defaultProjectId = null,
		defaultLabelIds = [],
		defaultDueDate = '',
		defaultPriority = 'no-priority',
		defaultDayPart = 'none',
		defaultParentId = null,
		defaultParentTitle = '',
		defaultSectionId = null,
		defaultBug = false,
		emptyProjectLabel: emptyProjectLabelProp = null,
		wrap = null,
		onSubmit
	}: {
		open?: boolean;
		defaultTitle?: string;
		defaultDescription?: string;
		defaultProjectId?: number | null;
		defaultLabelIds?: Array<string | number>;
		defaultDueDate?: string;
		defaultPriority?: Priority;
		defaultDayPart?: DayPart;
		defaultParentId?: number | null;
		defaultParentTitle?: string;
		defaultSectionId?: number | null;
		/** Opens with the bug labels and highest priority already applied. */
		defaultBug?: boolean;
		emptyProjectLabel?: string | null;
		wrap?: { tasks: Array<{ id: number; title: string }>; warning?: string | null } | null;
		onSubmit?: (
			payload: TaskInput,
			target: {
				projectId: number | null;
				labels: string[];
				parentId: number | null;
				sectionId: number | null;
			}
		) => void | Promise<void>;
	} = $props();

	const isWrap = $derived(wrap !== null);

	function initialProjectId(): number | null {
		if (defaultProjectId) return defaultProjectId;
		if (!defaultBug) return null;
		return findBugProjectId(projectsStore.items);
	}

	function initialLabelIds(): number[] {
		const base = defaultLabelIds.map(Number);
		if (defaultBug) {
			for (const id of settingsStore.bugLabelIds) {
				if (!base.includes(id)) base.push(id);
			}
		}
		const projectForLabels = initialProjectId();
		if (!projectForLabels || defaultParentId !== null) return base;
		const project = projectsStore.items.find((p) => p.id === projectForLabels);
		if (!project || project.labels.length === 0) return base;
		const result = [...base];
		for (const l of project.labels) {
			if (!result.includes(l.id)) result.push(l.id);
		}
		return result;
	}

	// svelte-ignore state_referenced_locally
	let titles = $state(defaultTitle);
	// svelte-ignore state_referenced_locally
	let description = $state(defaultDescription);
	// svelte-ignore state_referenced_locally
	let priority = $state<Priority>(defaultBug ? 'high' : defaultPriority);
	// svelte-ignore state_referenced_locally
	let dayPart = $state<DayPart>(defaultDayPart);
	// svelte-ignore state_referenced_locally
	let dueDate = $state<string>(defaultDueDate ?? '');
	let projectId = $state<string>(initialProjectId()?.toString() ?? '');
	let labelIds = $state<number[]>(initialLabelIds());
	let labelsChanged = $state(false);
	// svelte-ignore state_referenced_locally
	let parentId = $state<number | null>(defaultParentId);
	// svelte-ignore state_referenced_locally
	let sectionId = $state<number | null>(defaultSectionId);
	let recurrenceRule = $state<string | null>(null);
	let submitting = $state(false);
	let projectMenuOpen = $state(false);
	let projectQuery = $state('');
	let projectSearchInput = $state<HTMLInputElement | null>(null);
	let dismissedAutoLabels = $state<string[]>([]);
	let sourceUrl = $state<string | null>(null);
	let touchedDescription = $state(false);
	let previewLoading = $state(false);

	function buildDraft(url: string | null = sourceUrl): QuickAddDraft {
		return {
			title: titles,
			description,
			url,
			priority,
			dayPart,
			dueDate,
			recurrenceRule,
			projectId: projectId ? Number(projectId) : null,
			labelIds,
			labelsChanged,
			rejectedLabelNames: dismissedAutoLabels,
			parentId,
			sectionId
		};
	}

	const previewer = createLinkPreviewScheduler({
		getRequestUrl: () => requestedPreviewUrl({ title: titles, url: sourceUrl }),
		apply: (metadata) => {
			const link = requestedPreviewUrl({ title: titles, url: sourceUrl });
			if (!link) return;
			const next = applyQuickAddMetadata(buildDraft(link), metadata, {
				title: false,
				description: touchedDescription
			});
			sourceUrl = next.url;
			titles = next.title;
			description = next.description;
		},
		request: (url) => linkPreview.preview(getApiClient(), url),
		enabled: () => open && !isWrap && appSettingsStore.linkTitles.enabled,
		onLoadingChange: (loading) => {
			previewLoading = loading;
		}
	});

	onDestroy(() => {
		previewer.cancel();
	});

	// The bug shortcut: tags the task with the labels chosen in settings and sets the
	// highest priority; tapping it again takes both back.
	const bugLabelIds = $derived(settingsStore.bugLabelIds);
	const bugActive = $derived(
		bugLabelIds.length > 0 && bugLabelIds.every((id) => labelIds.includes(id))
	);
	let priorityBeforeBug: Priority | null = null;

	const emptyProjectLabel = $derived(emptyProjectLabelProp ?? $t('nav.inbox'));

	const visibleProjects = $derived(
		projectsStore.items
			.filter((p) => p.status !== 'completed')
			// A bug is filed against something written in software, so while the bug
			// shortcut is on only software projects are offered. A project already
			// chosen stays as it is: it is the user's decision, not a suggestion.
			.filter((p) => !bugActive || p.projectType === 'software')
			.slice()
			.sort((a, b) => {
				if (a.isPinned !== b.isPinned) return a.isPinned ? -1 : 1;
				if (a.isPinned && b.isPinned) {
					const ap = a.pinnedAt ?? '';
					const bp = b.pinnedAt ?? '';
					if (ap !== bp) return ap.localeCompare(bp);
				}
				return a.title.localeCompare(b.title);
			})
	);
	const filteredProjects = $derived.by(() => {
		const q = projectQuery.trim().toLowerCase();
		if (!q) return visibleProjects;
		return visibleProjects.filter((p) => p.title.toLowerCase().includes(q));
	});
	// Recently opened projects lead the list; they are lifted out of the main
	// list below (and out of the pin divider's reckoning) so nothing is offered
	// twice.
	const recentProjects = $derived(recentProjectsStore.pick(filteredProjects));
	const restProjects = $derived.by(() => {
		if (recentProjects.length === 0) return filteredProjects;
		const lifted = new Set(recentProjects.map((p) => p.id));
		return filteredProjects.filter((p) => !lifted.has(p.id));
	});
	const firstUnpinnedId = $derived(restProjects.find((p) => !p.isPinned)?.id ?? null);
	const hasPinDivider = $derived(restProjects.some((p) => p.isPinned) && firstUnpinnedId !== null);
	const inboxMatchesQuery = $derived.by(() => {
		const q = projectQuery.trim().toLowerCase();
		if (!q) return true;
		return emptyProjectLabel.toLowerCase().includes(q);
	});

	function onProjectMenuOpenChange(open: boolean): void {
		projectMenuOpen = open;
		if (open) {
			projectQuery = '';
			tick().then(() => projectSearchInput?.focus());
		}
	}

	function selectProject(id: string): void {
		if (isWrap && id === '') return;
		const oldProjectLabels = new Set(
			projectsStore.items.find((p) => String(p.id) === projectId)?.labels.map((l) => l.id) ?? []
		);
		const newProjectLabels =
			projectsStore.items.find((p) => String(p.id) === id)?.labels.map((l) => l.id) ?? [];
		const custom = labelIds.filter((l) => !oldProjectLabels.has(l));
		labelIds = [...new Set([...custom, ...newProjectLabels])];
		projectId = id;
		projectMenuOpen = false;
	}

	const allLabels = $derived.by(() => {
		const byName = (a: { name: string }, b: { name: string }) =>
			a.name.localeCompare(b.name, undefined, { sensitivity: 'base' });
		return [...labelsStore.favourites, ...labelsStore.rest].toSorted(byName);
	});
	const selectedLabels = $derived(
		labelIds
			.map((id) => allLabels.find((l) => l.id === id))
			.filter((l): l is (typeof allLabels)[number] => !!l)
	);
	const titleLines = $derived(
		titles
			.split('\n')
			.map((l) => l.trim())
			.filter(Boolean)
	);
	const isMultiTask = $derived(titleLines.length > 1);

	const suggestionText = $derived(
		quickAddSuggestionText({ title: titles, description, url: sourceUrl })
	);

	const autoLabelRules = $derived(appSettingsStore.autoLabels);
	const detectedAutoLabels = $derived.by(() =>
		suggestAutoLabelNames({
			text: suggestionText,
			rules: autoLabelRules,
			labels: allLabels,
			explicitNames: selectedLabels.map((l) => l.name),
			rejectedNames: dismissedAutoLabels
		})
	);

	function dismissAutoLabel(name: string): void {
		if (!dismissedAutoLabels.includes(name)) {
			dismissedAutoLabels = [...dismissedAutoLabels, name];
		}
	}

	// Projects offered for the draft (settings -> Projects -> suggestion
	// rules). Purely advisory: nothing is applied until a chip is clicked.
	const suggestedProjects = $derived(
		matchProjectSuggestions(
			appSettingsStore.projectSuggestions,
			suggestionText,
			visibleProjects,
			{
				excludeIds: projectId ? [Number(projectId)] : []
			}
		)
	);
	// Projects of the tasks on the Today screen, offered above the project row
	// while the dialog is opened from there (the page publishes them only while
	// mounted). Not for subtasks or grouping, where the project is already fixed.
	const todayProjects = $derived(
		isWrap || parentId !== null
			? []
			: todayProjectsStore.ids
					.map((id) => visibleProjects.find((p) => p.id === id))
					.filter((p): p is (typeof visibleProjects)[number] => !!p)
	);
	const projectName = $derived(
		projectsStore.items.find((p) => String(p.id) === projectId)?.title ?? emptyProjectLabel
	);
	const isInbox = $derived(projectId === '');

	const todayKey = $derived(nowStore.todayKey);
	const tomorrowKey = $derived(shiftDayKey(todayKey, 1));
	const isToday = $derived(dueDate === todayKey);
	const isTomorrow = $derived(dueDate === tomorrowKey);
	const isCustomDate = $derived(!!dueDate && !isToday && !isTomorrow);
	// Projects the lock lets today's work into. The server's live set wins, read
	// each time the dialog opens under a lock, so it is right on every screen. Until
	// it arrives (or if the read fails) fall back to what the Today screen
	// published plus the always-allowed projects; with neither, the set is unknown
	// and only the inbox is refused here.
	const lockAllowedProjectIds = $derived.by((): number[] | null => {
		if (todayLockStore.allowedProjectIds) return todayLockStore.allowedProjectIds;
		if (!todayProjectsStore.known) return null;
		const exempt = projectsStore.items.filter((p) => p.todayLockExempt).map((p) => p.id);
		return [...new Set([...todayProjectsStore.ids, ...exempt])];
	});
	$effect(() => {
		if (!open) {
			todayLockStore.forgetAllowed();
			return;
		}
		if (isWrap || !untrack(() => todayLockStore.isActive(nowStore.now))) return;
		void todayLockStore.refreshAllowed();
	});
	// Warn before the server refuses: while the Today focus lock runs, a task
	// for today may only go into one of today's projects. The submit is disabled
	// while it holds; the server still has the last word.
	const todayLockConflict = $derived(
		!isWrap &&
			wouldTodayLockRefuse({
				lockActive: todayLockStore.isActive(nowStore.now),
				dueKey: dueDate,
				todayKey,
				projectId: projectId ? Number(projectId) : null,
				todayProjectIds: lockAllowedProjectIds
			})
	);
	const weekRange = $derived(weekRangeKeys(nowStore.now, configStore.value?.timezone ?? null));
	const weekLockAllowedProjectIds = $derived(weekLockStore.allowedProjectIds);
	$effect(() => {
		if (!open) {
			weekLockStore.forgetAllowed();
			return;
		}
		if (isWrap || !untrack(() => weekLockStore.isActive(nowStore.now))) return;
		void weekLockStore.refreshAllowed();
	});
	const weekLockConflict = $derived(
		!isWrap &&
			wouldWeekLockRefuse({
				lockActive: weekLockStore.isActive(nowStore.now),
				dueKey: dueDate,
				weekEndKey: weekRange.endKey,
				projectId: projectId ? Number(projectId) : null,
				weekProjectIds: weekLockAllowedProjectIds
			})
	);
	const selectedProject = $derived(
		projectId ? (projectsStore.items.find((p) => String(p.id) === projectId) ?? null) : null
	);
	const projectLockConflict = $derived(
		!isWrap &&
			wouldProjectLockRefuse({
				project: selectedProject,
				dueKey: dueDate,
				now: nowStore.now
			})
	);
	const projectLockUntilLabel = $derived(
		projectLockConflict
			? formatProjectLockUntil(
					selectedProject?.workLockedUntil,
					$locale,
					configStore.value?.timezone ?? null
				)
			: ''
	);
	const lockConflict = $derived(projectLockConflict || todayLockConflict || weekLockConflict);
	const calendarLocale = $derived($locale === 'ru' ? 'ru-RU' : 'en-US');

	let datePopoverOpen = $state(false);
	let titlesEl: HTMLTextAreaElement | undefined = $state();
	let descriptionEl: HTMLTextAreaElement | undefined = $state();

	const calendarValue = $derived<DateValue | undefined>(dueDate ? parseDate(dueDate) : undefined);

	function pad(n: number): string {
		return n < 10 ? `0${n}` : String(n);
	}

	function setDate(value: string) {
		dueDate = dueDate === value ? '' : value;
	}

	function setCalendarValue(v: DateValue | undefined): void {
		if (v && `${v.year}-${pad(v.month)}-${pad(v.day)}` < nowStore.todayKey) return;
		if (!v) {
			dueDate = '';
		} else {
			dueDate = `${v.year}-${pad(v.month)}-${pad(v.day)}`;
		}
		datePopoverOpen = false;
	}

	function autoGrow(el: HTMLTextAreaElement | undefined) {
		if (!el) return;
		el.style.height = 'auto';
		el.style.height = `${el.scrollHeight}px`;
	}

	/**
	 * Exchanges the two text fields.
	 *
	 * A thought is often typed into the name box before it turns out to be the
	 * longer of the two, and retyping it to move it down would be the work this
	 * dialog exists to save. The text moves exactly as it stands — nothing is
	 * trimmed, and a description holding several lines becomes several titles the
	 * way typing them there would — so pressing the button again puts everything
	 * back where it was.
	 */
	function swapFields(): void {
		previewer.cancel();
		sourceUrl = null;
		touchedDescription = false;
		previewLoading = false;
		const previousTitle = titles;
		titles = description;
		description = previousTitle;
	}

	$effect(() => {
		void description;
		autoGrow(descriptionEl);
	});

	$effect(() => {
		void titles;
		autoGrow(titlesEl);
	});

	$effect(() => {
		if (open) {
			queueMicrotask(() => {
				autoGrow(titlesEl);
				autoGrow(descriptionEl);
			});
		}
	});

	function reset() {
		previewer.cancel();
		titles = defaultTitle;
		description = '';
		sourceUrl = null;
		touchedDescription = false;
		previewLoading = false;
		priority = defaultBug ? 'high' : defaultPriority;
		dayPart = defaultDayPart;
		dueDate = defaultDueDate ?? '';
		recurrenceRule = null;
		projectId = initialProjectId()?.toString() ?? '';
		labelIds = initialLabelIds();
		labelsChanged = false;
		parentId = defaultParentId;
		sectionId = defaultSectionId;
		dismissedAutoLabels = [];
		priorityBeforeBug = defaultBug ? defaultPriority : null;
	}

	let prevOpen = false;
	$effect(() => {
		if (open && !prevOpen) {
			previewer.cancel();
			titles = defaultTitle;
			description = defaultDescription;
			sourceUrl = null;
			touchedDescription = false;
			previewLoading = false;
			dueDate = defaultDueDate ?? '';
			projectId = initialProjectId()?.toString() ?? '';
			labelIds = initialLabelIds();
			labelsChanged = false;
			priority = defaultBug ? 'high' : defaultPriority;
			dayPart = defaultDayPart;
			parentId = defaultParentId;
			sectionId = defaultSectionId;
			priorityBeforeBug = defaultBug ? defaultPriority : null;
			untrack(() => previewer.sync());
		} else if (!open && prevOpen) {
			previewer.cancel();
		}
		prevOpen = open;
	});

	function toggleBug() {
		labelsChanged = true;
		if (bugActive) {
			labelIds = labelIds.filter((id) => !bugLabelIds.includes(id));
			if (priority === 'high' && priorityBeforeBug !== null) priority = priorityBeforeBug;
			priorityBeforeBug = null;
			return;
		}
		labelIds = [...new Set([...labelIds, ...bugLabelIds])];
		if (priority !== 'high') {
			priorityBeforeBug = priority;
			priority = 'high';
		}
	}

	function toggleLabel(id: number) {
		labelsChanged = true;
		labelIds = labelIds.includes(id) ? labelIds.filter((x) => x !== id) : [...labelIds, id];
	}

	async function submit(e: Event) {
		e.preventDefault();
		if (titleLines.length === 0 || submitting || lockConflict) return;
		previewer.cancel();
		submitting = true;
		try {
			// The dialog applies no project rules on its own: the destination comes
			// from the caller (a project page, or the bug shortcut) or from a clicked
			// project chip, and nothing moves on the strength of a rule alone.
			const rawDraft = buildDraft();
			const draft =
				touchedDescription && rawDraft.url ? withSourceLinkInDescription(rawDraft) : rawDraft;
			const submissions = buildQuickAddSubmissions(draft, {
				labels: allLabels,
				projects: projectsStore.items,
				projectRules: appSettingsStore.projectSuggestions,
				timezone: configStore.value?.timezone ?? null
			});
			const lines = isWrap ? submissions.slice(0, 1) : submissions;
			for (const submission of lines) {
				await onSubmit?.(submission.payload, submission.target);
			}
			reset();
			open = false;
		} finally {
			submitting = false;
		}
	}

	function onOpenChange(value: boolean) {
		open = value;
		if (!value) reset();
	}
</script>

<DialogPrimitive.Root bind:open {onOpenChange}>
	<DialogPrimitive.Portal>
		<DialogPrimitive.Overlay
			class="fixed inset-0 z-50 bg-black/50 backdrop-blur-sm data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0"
		/>
		<DialogPrimitive.Content
			class="fixed top-[15%] left-1/2 z-50 flex max-h-[80vh] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-xl outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95"
			onOpenAutoFocus={(e) => {
				// The parent banner's clear button comes first in the DOM, so the
				// dialog's default first-tabbable focus would land there instead of
				// on the title.
				e.preventDefault();
				titlesEl?.focus();
			}}
		>
			<DialogPrimitive.Title class="sr-only">{$t('dialog.quickAdd.title')}</DialogPrimitive.Title>
			<DialogPrimitive.Description class="sr-only">
				{$t('dialog.quickAdd.description')}
			</DialogPrimitive.Description>

			<form onsubmit={submit} class="flex min-h-0 flex-1 flex-col">
				{#if wrap}
					<div class="shrink-0 border-b border-border bg-muted/40 px-5 py-3">
						<div class="flex items-center gap-2 text-sm font-medium text-foreground">
							<StackIcon class="size-4 text-primary" weight="bold" />
							<span
								>{$t('dialog.quickAdd.wrap.title', { values: { count: wrap.tasks.length } })}</span
							>
						</div>
						{#if wrap.tasks.length > 0}
							<ul class="mt-2 max-h-24 overflow-y-auto pl-6 text-xs text-muted-foreground">
								{#each wrap.tasks as item (item.id)}
									<li class="truncate">• {item.title}</li>
								{/each}
							</ul>
						{/if}
						{#if wrap.warning}
							<div
								class="mt-2 flex items-start gap-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-xs text-amber-900 dark:text-amber-200"
							>
								<WarningIcon class="size-3.5 shrink-0" weight="fill" />
								<span>{wrap.warning}</span>
							</div>
						{/if}
					</div>
				{/if}
				{#if parentId !== null}
					<div
						class="flex shrink-0 items-center gap-2 border-b border-border bg-muted/40 px-5 py-2.5 text-xs text-muted-foreground"
						data-testid="quick-add-parent"
					>
						<ArrowElbowUpLeftIcon class="size-3.5 shrink-0 text-primary" weight="bold" />
						<span class="min-w-0 flex-1 truncate">
							{$t('dialog.quickAdd.parentTask', {
								values: { title: defaultParentTitle }
							})}
						</span>
						<button
							type="button"
							onclick={() => (parentId = null)}
							title={$t('dialog.quickAdd.parentTaskClear')}
							aria-label={$t('dialog.quickAdd.parentTaskClear')}
							data-testid="quick-add-parent-clear"
							class="inline-flex size-6 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
						>
							<XIcon class="size-3.5" />
						</button>
					</div>
				{/if}
				<div class="min-h-0 flex-1 overflow-y-auto px-5 pt-5 pb-3">
					<div class="flex items-start gap-1">
						<div class="min-w-0 flex-1">
							<textarea
								bind:this={titlesEl}
								bind:value={titles}
								use:cleanLinksOnPaste
								placeholder={$t('dialog.quickAdd.titlePlaceholder')}
								aria-label={$t('dialog.quickAdd.titleAriaLabel')}
								rows="1"
								oninput={(e) => {
									const el = e.currentTarget as HTMLTextAreaElement;
									titles = el.value;
									autoGrow(el);
									previewer.sync();
								}}
								class="block w-full resize-none overflow-hidden bg-transparent text-lg leading-tight font-medium break-words outline-none placeholder:text-muted-foreground/70"
							></textarea>
							<textarea
								bind:this={descriptionEl}
								bind:value={description}
								use:cleanLinksOnPaste
								placeholder={$t('dialog.quickAdd.descriptionPlaceholder')}
								aria-label={$t('dialog.quickAdd.descriptionAriaLabel')}
								rows="1"
								oninput={(e) => {
									touchedDescription = true;
									autoGrow(e.currentTarget as HTMLTextAreaElement);
								}}
								class="mt-2 block w-full resize-none overflow-hidden bg-transparent text-sm leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/60"
							></textarea>
						</div>
						<button
							type="button"
							onclick={swapFields}
							title={$t('dialog.quickAdd.swapFields')}
							aria-label={$t('dialog.quickAdd.swapFields')}
							data-testid="quick-add-swap"
							class="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground/70 transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
						>
							<ArrowsDownUpIcon class="size-4" />
						</button>
					</div>

					{#snippet selectedLabelChips()}
						{#if selectedLabels.length > 0 || detectedAutoLabels.length > 0}
							<div class="mt-3 flex flex-wrap items-center gap-1.5">
								{#each selectedLabels as label (label.id)}
									<button
										type="button"
										onclick={() => toggleLabel(label.id)}
										class="group/chip inline-flex items-center gap-1 rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground transition-colors hover:bg-accent/70"
									>
										{#if label.color}
											<span class="size-1.5 rounded-full" style={`background-color: ${label.color}`}
											></span>
										{/if}
										<span>{label.name}</span>
										<XIcon
											class="size-3 opacity-60 transition-opacity group-hover/chip:opacity-100"
										/>
									</button>
								{/each}
								{#each detectedAutoLabels as name (name)}
									<span
										class="group/auto inline-flex items-center gap-1 rounded-full border border-dashed border-primary/40 bg-primary/5 px-2 py-0.5 text-xs font-medium text-primary"
										title={$t('dialog.quickAdd.autoLabelHint')}
									>
										<SparkleIcon class="size-3" weight="fill" />
										<span>{name}</span>
										<button
											type="button"
											onclick={() => dismissAutoLabel(name)}
											aria-label={$t('dialog.quickAdd.rejectAutoLabel', { values: { name } })}
											class="opacity-60 transition-opacity hover:opacity-100"
										>
											<XIcon class="size-3" />
										</button>
									</span>
								{/each}
							</div>
						{/if}
					{/snippet}

					{#if !isInbox}
						<div class="mt-4 flex flex-wrap items-center gap-2">
							<div
								class="inline-flex w-fit items-center gap-0.5 rounded-md border border-border bg-background p-0.5"
								role="group"
								aria-label={$t('dialog.quickAdd.dueDateAriaLabel')}
							>
								<button
									type="button"
									onclick={() => setDate(todayKey)}
									aria-pressed={isToday}
									class="inline-flex h-7 items-center rounded-[5px] px-2.5 text-xs font-medium transition-colors focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none"
									class:bg-accent={isToday}
									class:text-foreground={isToday}
									class:text-muted-foreground={!isToday}
									class:hover:bg-accent={!isToday}
									class:hover:text-foreground={!isToday}
								>
									{$t('common.today')}
								</button>
								<button
									type="button"
									onclick={() => setDate(tomorrowKey)}
									aria-pressed={isTomorrow}
									class="inline-flex h-7 items-center rounded-[5px] px-2.5 text-xs font-medium transition-colors focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none"
									class:bg-accent={isTomorrow}
									class:text-foreground={isTomorrow}
									class:text-muted-foreground={!isTomorrow}
									class:hover:bg-accent={!isTomorrow}
									class:hover:text-foreground={!isTomorrow}
								>
									{$t('common.tomorrow')}
								</button>
								<PopoverPrimitive.Root bind:open={datePopoverOpen}>
									<PopoverPrimitive.Trigger
										aria-pressed={isCustomDate}
										aria-label={$t('dialog.quickAdd.customDateAriaLabel')}
										title={isCustomDate ? dueDate : $t('dialog.quickAdd.pickDateTitle')}
										class="inline-flex h-7 items-center gap-1 rounded-[5px] px-2 text-xs font-medium transition-colors focus-visible:ring-[2px] focus-visible:ring-ring/50 focus-visible:outline-none {isCustomDate
											? 'bg-accent text-foreground'
											: 'text-muted-foreground hover:bg-accent hover:text-foreground'}"
									>
										{#if isCustomDate}
											<span class="font-mono text-[11px]">{dueDate}</span>
										{:else}
											<DotsThreeIcon class="size-4" weight="bold" />
										{/if}
									</PopoverPrimitive.Trigger>
									<PopoverPrimitive.Portal>
										<PopoverPrimitive.Content
											align="start"
											sideOffset={6}
											class="z-[60] rounded-md border border-border bg-popover text-popover-foreground shadow-md outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0"
										>
											<Calendar
												type="single"
												value={calendarValue}
												minValue={parseDate(todayKey)}
												onValueChange={setCalendarValue}
												captionLayout="dropdown"
												locale={calendarLocale}
												highlightWeek={weekRange}
											/>
										</PopoverPrimitive.Content>
									</PopoverPrimitive.Portal>
								</PopoverPrimitive.Root>
							</div>
							<PriorityPicker bind:value={priority} />

							<DayPartPicker bind:value={dayPart} />
						</div>
					{/if}

					{#if projectLockConflict}
						<p
							class="mt-2 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
							role="status"
							data-testid="project-lock-hint"
						>
							<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
							<span
								>{$t('dialog.quickAdd.projectLockedHint', {
									values: { until: projectLockUntilLabel }
								})}</span
							>
						</p>
					{:else if todayLockConflict}
						<p
							class="mt-2 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
							role="status"
							data-testid="today-lock-hint"
						>
							<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
							<span>{$t('dialog.quickAdd.todayLockedHint')}</span>
						</p>
					{:else if weekLockConflict}
						<p
							class="mt-2 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
							role="status"
							data-testid="week-lock-hint"
						>
							<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
							<span>{$t('dialog.quickAdd.weekLockedHint')}</span>
						</p>
					{/if}

					{#if todayProjects.length > 0}
						<div
							class="mt-2 flex flex-wrap items-center gap-1.5"
							role="group"
							aria-label={$t('dialog.quickAdd.todayProjectsAriaLabel')}
						>
							<span class="text-[11px] text-muted-foreground">
								{$t('dialog.quickAdd.todayProjectsHint')}
							</span>
							{#each todayProjects as project (project.id)}
								{@const active = projectId === String(project.id)}
								<button
									type="button"
									onclick={() => selectProject(String(project.id))}
									aria-pressed={active}
									class="inline-flex items-center rounded-md border border-border px-2 py-0.5 text-xs font-medium transition-colors hover:bg-accent hover:text-accent-foreground"
									class:bg-accent={active}
									class:text-accent-foreground={active}
								>
									<span class="max-w-[10rem] truncate">{project.title}</span>
								</button>
							{/each}
						</div>
					{/if}

					<div class="mt-2 flex flex-wrap items-center gap-2">
						{#if parentId !== null}
							<span
								class="inline-flex h-8 max-w-[14rem] items-center gap-1.5 rounded-md border border-border bg-muted/50 px-2.5 text-xs font-medium text-muted-foreground"
								title={$t('dialog.quickAdd.parentTaskFixedProject')}
							>
								<span class="truncate">{projectName}</span>
							</span>
						{:else}
							{@render projectPicker()}
						{/if}

						<LabelPicker bind:value={labelIds} onValueChange={() => (labelsChanged = true)} />

						{#if bugLabelIds.length > 0}
							<button
								type="button"
								onclick={toggleBug}
								aria-pressed={bugActive}
								aria-label={$t('dialog.quickAdd.bugAriaLabel')}
								title={$t('dialog.quickAdd.bugAriaLabel')}
								data-testid="quick-add-bug"
								class="inline-flex h-8 items-center rounded-md border border-border px-2 transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none {bugActive
									? 'bg-accent text-foreground'
									: 'bg-background text-muted-foreground'}"
							>
								<BugIcon class="size-4" weight={bugActive ? 'fill' : 'regular'} />
							</button>
						{/if}
					</div>

					{#if suggestedProjects.length > 0}
						<div class="mt-2 flex flex-wrap items-center gap-1.5">
							<span class="text-[11px] text-muted-foreground">
								{$t('dialog.quickAdd.projectSuggestionHint')}
							</span>
							{#each suggestedProjects as project (project.id)}
								<button
									type="button"
									onclick={() => selectProject(String(project.id))}
									class="inline-flex items-center gap-1 rounded-md border border-dashed border-primary/40 bg-primary/5 px-2 py-0.5 text-xs font-medium text-primary transition-colors hover:bg-primary/10"
								>
									<SparkleIcon class="size-3" weight="fill" />
									<span class="max-w-[10rem] truncate">{project.title}</span>
								</button>
							{/each}
						</div>
					{/if}

					{#snippet projectPicker()}
						<PopoverPrimitive.Root
							bind:open={projectMenuOpen}
							onOpenChange={onProjectMenuOpenChange}
						>
							<PopoverPrimitive.Trigger>
								{#snippet child({ props })}
									<button
										{...props}
										type="button"
										class="inline-flex h-8 max-w-[14rem] items-center gap-1.5 rounded-md border border-border bg-background px-2.5 text-xs font-medium transition-colors hover:bg-accent hover:text-accent-foreground data-[state=open]:bg-accent"
									>
										<span class="truncate">{projectName}</span>
									</button>
								{/snippet}
							</PopoverPrimitive.Trigger>
							<PopoverPrimitive.Portal>
								<PopoverPrimitive.Content
									align="start"
									sideOffset={4}
									class="z-[60] flex w-64 flex-col rounded-md border border-border bg-popover shadow-lg outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0"
								>
									<div class="flex items-center gap-2 border-b border-border px-2.5 py-1.5">
										<MagnifyingGlassIcon class="size-3.5 text-muted-foreground" />
										<input
											bind:this={projectSearchInput}
											bind:value={projectQuery}
											type="text"
											placeholder={$t('dialog.quickAdd.searchProjectsPlaceholder')}
											class="h-6 w-full bg-transparent text-xs outline-none placeholder:text-muted-foreground"
											onkeydown={(e) => {
												if (e.key === 'Escape') {
													e.stopPropagation();
													projectMenuOpen = false;
												}
											}}
										/>
									</div>
									<div class="flex max-h-56 flex-col gap-0.5 overflow-y-auto p-1">
										{#if inboxMatchesQuery}
											{@const active = projectId === ''}
											<button
												type="button"
												onclick={() => selectProject('')}
												disabled={isWrap}
												aria-disabled={isWrap}
												title={isWrap ? $t('dialog.quickAdd.wrap.inboxDisabled') : undefined}
												class="inline-flex items-center gap-2 rounded px-2 py-1.5 text-left text-xs transition-colors"
												class:bg-accent={active && !isWrap}
												class:text-accent-foreground={active && !isWrap}
												class:hover:bg-accent={!active && !isWrap}
												class:opacity-50={isWrap}
												class:cursor-not-allowed={isWrap}
											>
												<span class="flex-1 truncate">{emptyProjectLabel}</span>
												{#if active && !isWrap}
													<CheckIcon class="size-3.5 opacity-70" />
												{/if}
											</button>
											{#if isWrap}
												<div
													class="px-2 pt-0.5 pb-1.5 text-[11px] leading-snug text-muted-foreground"
												>
													{$t('dialog.quickAdd.wrap.inboxDisabled')}
												</div>
											{/if}
										{/if}
										{#snippet projectRow(project: (typeof filteredProjects)[number])}
											{@const id = String(project.id)}
											{@const active = projectId === id}
											<button
												type="button"
												onclick={() => selectProject(id)}
												class="inline-flex items-center gap-2 rounded px-2 py-1.5 text-left text-xs transition-colors"
												class:bg-accent={active}
												class:text-accent-foreground={active}
												class:hover:bg-accent={!active}
											>
												{#if project.isPinned}
													<PushPinIcon
														class="size-3 shrink-0 text-amber-500/80"
														weight="fill"
														aria-label={$t('project.pinned')}
													/>
												{/if}
												<span class="flex-1 truncate">{project.title}</span>
												{#if active}
													<CheckIcon class="size-3.5 opacity-70" />
												{/if}
											</button>
										{/snippet}
										{#if recentProjects.length > 0}
											<div
												class="px-2 pt-1 pb-0.5 text-[11px] font-medium tracking-wide text-muted-foreground uppercase"
											>
												{$t('project.recent')}
											</div>
											{#each recentProjects as project (project.id)}
												{@render projectRow(project)}
											{/each}
											<div
												class="my-1 border-t border-border/60"
												role="separator"
												aria-hidden="true"
											></div>
										{/if}
										{#each restProjects as project (project.id)}
											{#if hasPinDivider && project.id === firstUnpinnedId}
												<div
													class="my-1 border-t border-border/60"
													role="separator"
													aria-hidden="true"
												></div>
											{/if}
											{@render projectRow(project)}
										{/each}
										{#if !inboxMatchesQuery && filteredProjects.length === 0}
											<div class="px-2 py-3 text-center text-xs text-muted-foreground">
												{$t('dialog.quickAdd.noMatches')}
											</div>
										{/if}
									</div>
								</PopoverPrimitive.Content>
							</PopoverPrimitive.Portal>
						</PopoverPrimitive.Root>
					{/snippet}

					{@render selectedLabelChips()}
				</div>

				<div
					class="flex shrink-0 items-center justify-between gap-3 border-t border-border bg-muted/30 px-5 py-3"
				>
					{#if previewLoading}
						<span
							class="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
							role="status"
							aria-live="polite"
							data-testid="quick-add-link-preview-loading"
						>
							<SpinnerIcon class="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
							<span class="truncate">{$t('dialog.quickAdd.fetchingLinkPreview')}</span>
						</span>
					{/if}
					<div class="ml-auto flex items-center gap-2">
						<DialogPrimitive.Close>
							{#snippet child({ props })}
								<Button {...props} variant="ghost" size="sm" type="button"
									>{$t('common.cancel')}</Button
								>
							{/snippet}
						</DialogPrimitive.Close>
						<Button
							type="submit"
							size="sm"
							disabled={titleLines.length === 0 ||
								submitting ||
								lockConflict ||
								(isWrap && !projectId)}
						>
							{#if isWrap}
								{$t('dialog.quickAdd.wrap.submit')}
							{:else if parentId !== null}
								{$t('dialog.quickAdd.submitSubtask')}
							{:else if isMultiTask}
								{$t('dialog.quickAdd.submitMulti', { values: { count: titleLines.length } })}
							{:else}
								{$t('dialog.quickAdd.submitSingle')}
							{/if}
						</Button>
					</div>
				</div>
			</form>
		</DialogPrimitive.Content>
	</DialogPrimitive.Portal>
</DialogPrimitive.Root>
