<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { cleanLinksOnPaste } from '$lib/actions/cleanLinksOnPaste';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import ArrowLeftIcon from 'phosphor-svelte/lib/ArrowLeft';
	import GaugeIcon from 'phosphor-svelte/lib/Gauge';
	import SparkleIcon from 'phosphor-svelte/lib/Sparkle';
	import SealQuestionIcon from 'phosphor-svelte/lib/SealQuestion';
	import CheckIcon from 'phosphor-svelte/lib/Check';
	import CopyIcon from 'phosphor-svelte/lib/Copy';
	import LockSimpleIcon from 'phosphor-svelte/lib/LockSimple';
	import XIcon from 'phosphor-svelte/lib/X';
	import DotsThreeIcon from 'phosphor-svelte/lib/DotsThree';
	import TextAlignStartIcon from 'phosphor-svelte/lib/TextAlignLeft';
	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import ArrowElbowUpLeftIcon from 'phosphor-svelte/lib/ArrowElbowUpLeft';
	import ArchiveIcon from 'phosphor-svelte/lib/Archive';
	import { Popover as PopoverPrimitive } from 'bits-ui';
	import { parseDate, type DateValue } from '@internationalized/date';
	import { Button } from '$lib/components/ui/button';
	import { Calendar } from '$lib/components/ui/calendar';
	import { getApiClient } from '$lib/api/client';
	import { ApiError } from '$lib/api/errors';
	import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
	import { configStore } from '$lib/stores/config.svelte';
	import { appSettingsStore } from '$lib/stores/appSettings.svelte';
	import { labelsStore } from '$lib/stores/labels.svelte';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { viewFilterStore } from '$lib/stores/viewFilter.svelte';
	import type { DayPart, Priority, Task, TaskInput, TaskMoveInput } from '$lib/api/types';
	import type { ListMutator } from '$lib/utils/taskActions';
	import PriorityPicker from '$lib/components/task/PriorityPicker.svelte';
	import DayPartPicker from '$lib/components/task/DayPartPicker.svelte';
	import RecurrencePicker from '$lib/components/task/RecurrencePicker.svelte';
	import LabelPicker from '$lib/components/label/LabelPicker.svelte';
	import TaskActionsMenu from '$lib/components/task/TaskActionsMenu.svelte';
	import HarpoonJumpButton from '$lib/components/app/HarpoonJumpButton.svelte';
	import MoveTaskDialog from '$lib/components/dialog/MoveTaskDialog.svelte';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import TaskRelationsSection from '$lib/components/task/TaskRelationsSection.svelte';
	import CompletedTasksGroup from '$lib/components/project/CompletedTasksGroup.svelte';
	import { comparePriority } from '$lib/utils/priority';
	import { splitByRootCompletion } from '$lib/utils/taskTree';
	import { dayKeyInTz, dayStartUtcInTz, parseIso, shiftDayKey, toIsoUtc, weekRangeKeys } from '$lib/utils/format';
	import { nowStore } from '$lib/stores/now.svelte';
	import { copyTaskId, describeError, isBlocked, toggleComplete } from '$lib/utils/taskActions';
	import { useListMutator } from '$lib/hooks/useListMutator.svelte';
	import { usePageLoad } from '$lib/hooks/usePageLoad.svelte';
	import { useInvalidation } from '$lib/hooks/useInvalidation.svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { todayLockStore } from '$lib/stores/todayLock.svelte';
	import { weekLockStore } from '$lib/stores/weekLock.svelte';
	import { wouldTodayLockRefuse } from '$lib/utils/todayLock';
	import { wouldWeekLockRefuse } from '$lib/utils/weekLock';
	import { formatProjectLockUntil, wouldProjectLockRefuse } from '$lib/utils/projectLock';
	import { currentTaskStore } from '$lib/stores/currentTask.svelte';
	import { recentItemsStore } from '$lib/stores/recentItems.svelte';
	import { t, locale } from '$lib/i18n';
	import MarkdownText from '$lib/components/MarkdownText.svelte';
	import MarkdownRich from '$lib/components/MarkdownRich.svelte';
	import ExternalLinkButton from '$lib/components/ExternalLinkButton.svelte';
	import TroikiTriggerIcon from '$lib/components/app/TroikiTriggerIcon.svelte';
	import {
		hasMarkdownContent,
		hasMarkdownLink,
		parseWebLinks,
		stripWebLinks
	} from '$lib/utils/markdown';
	import TaskDetachDropZone from '$lib/components/task/TaskDetachDropZone.svelte';
	import TaskDragScrollZone from '$lib/components/task/TaskDragScrollZone.svelte';
	import DependencyDragTooltip from '$lib/components/task/DependencyDragTooltip.svelte';
	import { useDependencyDrag, refusalsFromCheck } from '$lib/hooks/useDependencyDrag.svelte';
	import { DEPENDENCY_DRAG_KEY } from '$lib/context/dependencyDrag';
	import { setTouchTaskDragListener } from '$lib/utils/dnd';
	import { stripMarkdownSyntax } from '$lib/utils/markdown';
	import { onDestroy, setContext, tick, untrack } from 'svelte';

	const taskId = $derived(Number(page.params.id));

	let task = $state<Task | null>(null);

	// Mirrors TaskItem: an open task with unfinished blockers cannot be completed, so
	// the checkbox is disabled rather than left to fail on click.
	const blocked = $derived(!!task && isBlocked(task) && task.status !== 'completed');
	let notFound = $state(false);
	let saving = $state(false);

	const subtasks = useListMutator<Task>();
	let newSubtaskTitle = $state('');
	let creatingSubtask = $state(false);
	let subtaskInputEl = $state<HTMLInputElement | undefined>();

	const sortedSubtasks = $derived(
		[...subtasks.items].sort((a, b) => comparePriority(a.priority, b.priority))
	);
	// Split on each task's top-most ancestor within this (now multi-level)
	// subtree, so a completed grandchild still renders inline under an open
	// parent instead of being pulled out into the completed group on its own.
	const subtasksSplit = $derived(splitByRootCompletion(sortedSubtasks));
	const openSubtasks = $derived(subtasksSplit.open);
	const completedSubtasks = $derived(subtasksSplit.done);

	// Dropping one open subtask onto the edge of another makes the dropped one
	// wait for it (a `blocks` relation from the target); dropping it onto the
	// middle nests it as that row's own subtask instead (see dropModeForOffset).
	// TaskItem reads the gesture from context, so TaskTree needs no extra props;
	// touch reaches it through dnd.ts.
	const dependencyDrag = useDependencyDrag({
		tasks: () => subtasks.items,
		check: async (draggedId, candidateIds) =>
			refusalsFromCheck(
				(await tasksApi.blockerCheck(getApiClient(), draggedId, candidateIds)).refused
			),
		onDependency: (draggedId, targetId) => void addDependency(draggedId, targetId),
		onNest: (draggedId, targetId) => void nestSubtask(draggedId, targetId)
	});
	setContext(DEPENDENCY_DRAG_KEY, dependencyDrag);
	$effect(() =>
		setTouchTaskDragListener({
			begin: (id) => {
				if (subtasks.items.some((t) => t.id === id && t.status === 'open')) dependencyDrag.begin(id);
			},
			over: (id, mode, x, y) => dependencyDrag.over(id, mode, x, y),
			drop: (id, mode) => dependencyDrag.drop(id, mode),
			detach: (id) => void detachSubtask(id)
		})
	);

	async function addDependency(draggedId: number, targetId: number): Promise<void> {
		const client = getApiClient();
		const blockerTitle = stripMarkdownSyntax(
			subtasks.items.find((t) => t.id === targetId)?.title ?? ''
		);
		let updated: Task;
		try {
			updated = await tasksApi.addRelation(client, draggedId, {
				targetTaskId: targetId,
				type: 'blocks',
				direction: 'incoming'
			});
		} catch (err) {
			toast.error(describeError(err, $t('page.task.dependencyDrag.failed')));
			return;
		}
		subtasks.mutator.replace(updated);
		// The blocker's own relation counter changed too; the answer only carries the
		// dropped task, and this client's own SSE echo is suppressed.
		void loader.revalidate();
		const relationId = updated.relations?.find(
			(r) => r.type === 'blocks' && r.direction === 'incoming' && r.task.id === targetId
		)?.id;
		toast.success($t('page.task.dependencyDrag.added', { values: { title: blockerTitle } }), {
			action:
				relationId === undefined
					? undefined
					: { label: $t('view.undo'), onClick: () => void undoDependency(draggedId, relationId) }
		});
	}

	async function undoDependency(taskId: number, relationId: number): Promise<void> {
		try {
			subtasks.mutator.replace(await tasksApi.removeRelation(getApiClient(), taskId, relationId));
			void loader.revalidate();
		} catch (err) {
			toast.error(describeError(err, $t('page.task.relationRemoveFailed')));
		}
	}

	// Re-parent within the displayed subtree, or detach while keeping the task's
	// own placement. Return null after rolling back a failed optimistic move.
	async function moveSubtaskParent(draggedId: number, newParentId: number | null): Promise<Task | null> {
		if (!task) return null;
		const destination = newParentId === null
			? subtasks.items.find((t) => t.id === draggedId)
			: task;
		if (!destination || destination.contextId === null) return null;
		const oldItems = subtasks.items;
		subtasks.items = subtasks.items.map((t) => (t.id === draggedId ? { ...t, parentId: newParentId } : t));
		try {
			const placement: TaskMoveInput = {
				contextId: destination.contextId,
				...(destination.projectId !== null ? { projectId: destination.projectId } : {}),
				...(destination.sectionId !== null ? { sectionId: destination.sectionId } : {}),
				...(newParentId !== null ? { parentId: newParentId } : {})
			};
			const updated = await tasksApi.move(getApiClient(), draggedId, placement);
			if (newParentId === null) subtasks.mutator.removeSubtree(draggedId);
			else subtasks.mutator.replace(updated);
			void loader.revalidate();
			return updated;
		} catch (err) {
			subtasks.items = oldItems;
			toast.error(describeError(err, $t('page.task.nestDrag.failed')));
			return null;
		}
	}

	async function detachSubtask(id: number): Promise<void> {
		if (!subtasks.items.some((t) => t.id === id)) return;
		dependencyDrag.cancel();
		if (await moveSubtaskParent(id, null)) toast.success($t('page.task.detachDrag.added'));
	}

	async function nestSubtask(draggedId: number, targetId: number): Promise<void> {
		if (!task || draggedId === targetId) return;
		const dragged = subtasks.items.find((t) => t.id === draggedId);
		const target = subtasks.items.find((t) => t.id === targetId);
		if (!dragged || !target || dragged.parentId === targetId) return;
		const previousParentId = dragged.parentId ?? task.id;
		const targetTitle = stripMarkdownSyntax(target.title);
		if (!(await moveSubtaskParent(draggedId, targetId))) return;
		toast.success($t('page.task.nestDrag.added', { values: { title: targetTitle } }), {
			action: { label: $t('view.undo'), onClick: () => void moveSubtaskParent(draggedId, previousParentId) }
		});
	}

	let title = $state('');
	let description = $state('');
	let descriptionFocused = $state(false);
	let titleFocused = $state(false);
	let descriptionEl = $state<HTMLTextAreaElement | undefined>();
	let titleEl = $state<HTMLTextAreaElement | undefined>();

	const titleHasLink = $derived(hasMarkdownLink(title));
	const descriptionHasMarkdown = $derived(hasMarkdownContent(description));
	const descriptionLinks = $derived(parseWebLinks(description));
	const descriptionHasText = $derived(stripWebLinks(description).trim() !== '');
	const showTitleRendered = $derived(titleHasLink && !titleFocused);
	const showDescriptionRendered = $derived(
		(descriptionHasMarkdown || descriptionLinks.length > 0) && !descriptionFocused
	);

	async function focusTitle(): Promise<void> {
		titleFocused = true;
		await tick();
		titleEl?.focus();
		const len = title.length;
		titleEl?.setSelectionRange(len, len);
		autoGrow(titleEl);
	}

	async function focusDescription(): Promise<void> {
		descriptionFocused = true;
		await tick();
		descriptionEl?.focus();
		const len = description.length;
		descriptionEl?.setSelectionRange(len, len);
		autoGrow(descriptionEl);
	}

	function autoGrow(el: HTMLTextAreaElement | undefined): void {
		if (!el) return;
		el.style.height = 'auto';
		el.style.height = `${el.scrollHeight}px`;
	}

	$effect(() => {
		void description;
		autoGrow(descriptionEl);
	});

	const privateHiddenMsg = $derived($t('common.privateHidden'));
	$effect(() => {
		const cur = task;
		if (!cur || !settingsStore.publicView) return;
		const projectPrivate =
			cur.projectId !== null &&
			(projectsStore.items.find((p) => p.id === cur.projectId)?.isPrivate ?? false);
		if (cur.isPrivate || projectPrivate) {
			toast.info(privateHiddenMsg);
			void goto(resolve('/today'));
		}
	});

	$effect(() => {
		void title;
		autoGrow(titleEl);
	});
	let priority = $state<Priority>('no-priority');

	// The priority colour as a text colour, for the padlock a blocked task shows in
	// place of the checkbox glyph. Mirrors the border colours below.
	const priorityTextClass = $derived.by(() => {
		if (priority === 'high') return 'text-red-500';
		if (priority === 'medium') return 'text-amber-500';
		if (priority === 'low') return 'text-blue-500';
		return 'text-muted-foreground';
	});

	const checkboxClass = $derived.by(() => {
		const base = 'mt-1 inline-flex size-5 shrink-0 items-center justify-center rounded-full border-[1.5px] transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50';
		const completed = task?.status === 'completed';
		// A blocked task drops the ring and shows a bare filled padlock — the ring reads
		// as "clickable", which this one is not. Matches TaskItem in the lists.
		if (blocked) {
			return 'mt-1 inline-flex size-5 shrink-0 items-center justify-center rounded-sm transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50';
		}
		if (completed) {
			if (priority === 'high') return `${base} border-red-500 bg-red-500 text-white`;
			if (priority === 'medium') return `${base} border-amber-500 bg-amber-500 text-white`;
			if (priority === 'low') return `${base} border-blue-500 bg-blue-500 text-white`;
			return `${base} border-zinc-500 bg-zinc-500 text-white dark:border-zinc-600 dark:bg-zinc-600`;
		}
		if (priority === 'high') return `${base} border-red-500`;
		if (priority === 'medium') return `${base} border-amber-500`;
		if (priority === 'low') return `${base} border-blue-500`;
		return `${base} border-border hover:border-primary`;
	});
	let dayPart = $state<DayPart>('none');
	let dueDate = $state('');
	let recurrence = $state<string | null>(null);
	let labelIds = $state<number[]>([]);
	let removedAuto = $state<string[]>([]);
	const projectTroikiCategory = $derived.by(() => {
		const t = task;
		if (!t || t.projectId === null) return null;
		const projectId = t.projectId;
		return projectsStore.items.find((p) => p.id === projectId)?.troikiCategory ?? null;
	});
	const projectTroikiLocked = $derived(
		settingsStore.troikiEnabled && projectTroikiCategory !== null
	);
	const inInbox = $derived(task?.inboxId !== null && task?.inboxId !== undefined);

	let moveDialogOpen = $state(false);
	let datePopoverOpen = $state(false);

	const calendarValue = $derived<DateValue | undefined>(
		dueDate ? parseDate(dueDate) : undefined
	);

	function pad(n: number): string {
		return n < 10 ? `0${n}` : String(n);
	}

	function setCalendarValue(v: DateValue | undefined): void {
		if (v && `${v.year}-${pad(v.month)}-${pad(v.day)}` < nowStore.todayKey) return;
		if (!v) {
			dueDate = '';
		} else {
			dueDate = `${v.year}-${pad(v.month)}-${pad(v.day)}`;
		}
		datePopoverOpen = false;
		scheduleSave();
	}

	const todayKey = $derived(nowStore.todayKey);
	const tomorrowKey = $derived(shiftDayKey(todayKey, 1));
	const isToday = $derived(dueDate === todayKey);
	const isTomorrow = $derived(dueDate === tomorrowKey);
	const isCustomDate = $derived(!!dueDate && !isToday && !isTomorrow);
	const weekRange = $derived(weekRangeKeys(nowStore.now, configStore.value?.timezone ?? null));
	const originalDueKey = $derived.by(() => {
		const dt = task?.dueAt ? parseIso(task.dueAt) : null;
		return dt ? dayKeyInTz(dt, configStore.value?.timezone ?? null) : '';
	});
	$effect(() => {
		if (todayLockStore.isActive(nowStore.now)) void todayLockStore.refreshAllowed();
		if (weekLockStore.isActive(nowStore.now)) void weekLockStore.refreshAllowed();
	});
	const project = $derived(
		task?.projectId ? projectsStore.items.find((p) => p.id === task!.projectId) : null
	);
	const projectLockConflict = $derived(
		task?.status === 'open' &&
			dueDate !== originalDueKey &&
			wouldProjectLockRefuse({
				project,
				dueKey: dueDate,
				now: nowStore.now
			})
	);
	const projectLockUntilLabel = $derived(
		projectLockConflict
			? formatProjectLockUntil(
					project?.workLockedUntil,
					$locale,
					configStore.value?.timezone ?? null
				)
			: ''
	);
	const todayLockConflict = $derived(
		task?.status === 'open' &&
			(!originalDueKey || originalDueKey > todayKey) &&
			wouldTodayLockRefuse({
				lockActive: todayLockStore.isActive(nowStore.now),
				dueKey: dueDate,
				todayKey,
				projectId: task.projectId,
				todayProjectIds: todayLockStore.allowedProjectIds
			})
	);
	const weekLockConflict = $derived(
		task?.status === 'open' &&
			(!originalDueKey || originalDueKey >= weekRange.endKey) &&
			wouldWeekLockRefuse({
				lockActive: weekLockStore.isActive(nowStore.now),
				dueKey: dueDate,
				weekEndKey: weekRange.endKey,
				projectId: task.projectId,
				weekProjectIds: weekLockStore.allowedProjectIds
			})
	);
	const calendarLocale = $derived($locale === 'ru' ? 'ru-RU' : 'en-US');

	// Non-reactive flag — guards against auto-save during initial hydration
	let allowSave = false;
	let saveTimer: ReturnType<typeof setTimeout> | null = null;

	const allLabels = $derived([...labelsStore.favourites, ...labelsStore.rest]);
	const autoLabelNames = $derived.by(() => {
		const byId = new Map(allLabels.map((l) => [l.id, l.name]));
		const names: string[] = [];
		for (const rule of appSettingsStore.autoLabels) {
			for (const id of rule.labelIds) {
				const name = byId.get(id);
				if (name && !names.includes(name)) names.push(name);
			}
		}
		return new Set(names);
	});
	const selectedLabels = $derived(
		labelIds
			.map((id) => allLabels.find((l) => l.id === id))
			.filter((l): l is (typeof allLabels)[number] => !!l)
	);

	function arrayEquals(a: readonly number[], b: readonly number[]): boolean {
		if (a.length !== b.length) return false;
		for (let i = 0; i < a.length; i++) {
			if (a[i] !== b[i]) return false;
		}
		return true;
	}

	function hydrate(t: Task): void {
		// Blocker counts and relation peers can change without this task's revision
		// changing. Always refresh the task, but leave the editors alone on that revision.
		const sameRevision = task && task.id === t.id && task.updatedAt === t.updatedAt;
		task = t;
		if (sameRevision) return;

		allowSave = false;
		if (!titleFocused && title !== t.title) title = t.title;
		const nextDescription = t.description ?? '';
		if (!descriptionFocused && description !== nextDescription) description = nextDescription;
		if (priority !== t.priority) priority = t.priority;
		if (dayPart !== t.dayPart) dayPart = t.dayPart;
		const nextRecurrence = t.recurrenceRule ?? null;
		if (recurrence !== nextRecurrence) recurrence = nextRecurrence;
		const dt = parseIso(t.dueAt);
		const nextDueDate = dt ? dayKeyInTz(dt, configStore.value?.timezone ?? null) : '';
		if (dueDate !== nextDueDate) dueDate = nextDueDate;
		const nextLabelIds = t.labels.map((l) => l.id);
		if (!arrayEquals(labelIds, nextLabelIds)) labelIds = nextLabelIds;
		if (removedAuto.length > 0) removedAuto = [];
		// Permit auto-save only after all reactive effects from hydration have flushed
		setTimeout(() => {
			allowSave = true;
		}, 0);
	}

	function scheduleSave(): void {
		if (!allowSave || !task || !title.trim()) return;
		if (saveTimer !== null) clearTimeout(saveTimer);
		saveTimer = setTimeout(() => void save(), 1500);
	}

	// Sends a pending debounced save immediately instead of waiting out the
	// timer, so a subsequent navigation sees the mutation as already applied.
	async function flushPendingSave(): Promise<void> {
		if (saveTimer === null) return;
		clearTimeout(saveTimer);
		saveTimer = null;
		await save();
	}

	onDestroy(() => {
		if (saveTimer !== null) {
			clearTimeout(saveTimer);
			saveTimer = null;
			void save();
		}
	});

	// Watch picker bindings for auto-save
	$effect(() => {
		void priority;
		untrack(scheduleSave);
	});
	$effect(() => {
		void dayPart;
		untrack(scheduleSave);
	});
	$effect(() => {
		void recurrence;
		untrack(scheduleSave);
	});
	$effect(() => {
		if (task) viewFilterStore.setTitle(task.title);
		return () => viewFilterStore.clear();
	});

	$effect(() => {
		if (task) {
			currentTaskStore.set({
				id: task.id,
				projectId: task.projectId,
				labelIds: task.labels.map((l) => l.id),
				title: task.title,
				canHostSubtasks: !inInbox
			});
		}
		return () => currentTaskStore.clear();
	});

	const loader = usePageLoad(
		async (isValid) => {
			notFound = false;
			if (task?.id !== taskId) {
				task = null;
				subtasks.setFromServer([]);
			}
			if (!Number.isFinite(taskId)) {
				notFound = true;
				return;
			}
			const client = getApiClient();
			const t = await tasksApi.get(client, taskId, { includeSubtasks: true, includeRelations: true });
			if (!isValid()) return;
			hydrate(t);
			subtasks.setFromServer(t.subtasks?.items ?? []);
			const owningProject =
				t.projectId === null ? null : projectsStore.items.find((p) => p.id === t.projectId);
			// Opening a task is what the quick switcher's "recent" row remembers.
			// The project rides along so the row names it without a search answer.
			recentItemsStore.visit({
				kind: 'task',
				id: t.id,
				title: t.title,
				labels: t.labels.map((l) => l.name),
				projectId: t.projectId,
				...(owningProject ? { projectTitle: owningProject.title } : {})
			});
		},
		{
			autoLoad: false,
			initialLoading: true,
			epoch: () => subtasks.epoch,
			onError(err) {
				if (err instanceof ApiError && err.code === 'not_found') {
					notFound = true;
					recentItemsStore.forget('task', taskId);
					return;
				}
				toast.error(describeError(err, $t('page.task.errorLoading')));
			}
		}
	);

	// A template dropped onto this task from the shell adds a whole subtree the
	// page never saw; reload it so the new work appears without leaving the task.
	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ parentId: number }>).detail;
			if (detail?.parentId === taskId) void loader.revalidate();
		};
		window.addEventListener('turboist:subtasks-created', handler);
		return () => window.removeEventListener('turboist:subtasks-created', handler);
	});

	const pageMutator: ListMutator = {
		replace(updated: Task) {
			hydrate(updated);
		},
		remove(_id: number) {
			if (task?.parentId != null) {
				void goto(resolve('/(app)/task/[id]', { id: String(task.parentId) }));
			} else if (task?.projectId != null) {
				void goto(resolve('/(app)/project/[id]', { id: String(task.projectId) }));
			} else {
				void goto(resolve('/inbox'));
			}
		}
	};

	const subtaskMutator: ListMutator = {
		...subtasks.mutator,
		replace(updated) {
			const previous = subtasks.items.find((t) => t.id === updated.id);
			subtasks.mutator.replace(updated);
			// A status change can release or restore blockers on the root and other
			// subtasks. Our own SSE echo is suppressed, so fetch those derived fields.
			if (previous && previous.status !== updated.status) void loader.revalidate();
		},
		remove(id) {
			subtasks.mutator.remove(id);
			void loader.revalidate();
		},
		removeSubtree(id) {
			subtasks.mutator.removeSubtree(id);
			void loader.revalidate();
		}
	};

	async function addSubtask(): Promise<void> {
		const trimmed = newSubtaskTitle.trim();
		if (!trimmed || !task || creatingSubtask) return;
		creatingSubtask = true;
		try {
			const input: TaskInput = { title: trimmed };
			if (projectTroikiLocked) {
				input.priority = task.priority;
			}
			const created = await tasksApi.createSubtask(getApiClient(), task.id, input);
			subtasks.items = [...subtasks.items, created];
			window.dispatchEvent(
				new CustomEvent('turboist:task-created', {
					detail: {
						task: created,
						projectId: created.projectId,
						contextId: created.contextId
					}
				})
			);
			newSubtaskTitle = '';
			// Re-fetch the full (multi-level) subtree rather than direct children
			// only, so existing grandchildren already in state aren't dropped.
			const refreshed = await tasksApi
				.get(getApiClient(), task.id, { includeSubtasks: true })
				.catch(() => null);
			if (refreshed?.subtasks) subtasks.items = refreshed.subtasks.items;
		} catch (err) {
			toast.error(describeError(err, $t('page.task.failedAddSubtask')));
		} finally {
			creatingSubtask = false;
			await tick();
			subtaskInputEl?.focus();
		}
	}

	function onSubtaskKeydown(e: KeyboardEvent): void {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			void addSubtask();
		}
	}

	function toggleLabel(id: number, name: string, isAuto: boolean): void {
		if (labelIds.includes(id)) {
			labelIds = labelIds.filter((x) => x !== id);
			if (isAuto && !removedAuto.includes(name)) removedAuto = [...removedAuto, name];
		} else {
			labelIds = [...labelIds, id];
			if (isAuto) removedAuto = removedAuto.filter((n) => n !== name);
		}
		scheduleSave();
	}

	function onLabelsChange(next: number[]): void {
		const removed = labelIds.filter((id) => !next.includes(id));
		const added = next.filter((id) => !labelIds.includes(id));
		for (const id of removed) {
			const name = allLabels.find((l) => l.id === id)?.name;
			if (name && autoLabelNames.has(name) && !removedAuto.includes(name)) {
				removedAuto = [...removedAuto, name];
			}
		}
		for (const id of added) {
			const name = allLabels.find((l) => l.id === id)?.name;
			if (name && removedAuto.includes(name)) removedAuto = removedAuto.filter((n) => n !== name);
		}
		labelIds = next;
		scheduleSave();
	}

	function setDate(value: string): void {
		dueDate = dueDate === value ? '' : value;
		scheduleSave();
	}

async function save(): Promise<void> {
		if (!task || saving || !title.trim()) return;
		saving = true;
		try {
			const dueAt: string | null = dueDate
				? toIsoUtc(dayStartUtcInTz(dueDate, configStore.value?.timezone ?? null))
				: null;
			const payload: TaskInput = {
				title: title.trim(),
				description,
				priority,
				dayPart,
				dueAt,
				dueHasTime: false,
				recurrenceRule: recurrence,
				labels: labelIds
					.map((id) => allLabels.find((l) => l.id === id)?.name)
					.filter((n): n is string => !!n),
				removedAutoLabels: removedAuto
			};
			const updated = await tasksApi.update(getApiClient(), task.id, payload);
			// The server moves the open subtasks with their parent; mirror it in
			// the list on this page instead of waiting for a reload.
			if (updated.dueAt !== null && updated.dueAt !== task.dueAt && updated.planState !== 'backlog') {
				for (const sub of subtasks.items) {
					if (sub.status !== 'open') continue;
					subtasks.mutator.replace({ ...sub, dueAt: updated.dueAt, dueHasTime: updated.dueHasTime });
				}
			}
			hydrate(updated);
		} catch (err) {
			toast.error(describeError(err, $t('page.task.failedSave')));
		} finally {
			saving = false;
		}
	}

	async function back(): Promise<void> {
		await flushPendingSave();
		if (history.length > 1) history.back();
		else void goto(resolve('/inbox'));
	}

	$effect(() => {
		if (Number.isFinite(taskId)) untrack(() => void loader.refetch());
	});

	useInvalidation(['tasks'], () => void loader.revalidate());
</script>

<header class="flex items-center justify-between gap-3 border-b border-border px-2 py-1 sm:px-5">
	<div class="flex min-w-0 items-center gap-2">
		<Button variant="ghost" size="sm" onclick={() => void back()} class="h-7 shrink-0 gap-1 px-2 text-[10px] uppercase tracking-wider">
			<ArrowLeftIcon class="size-3" />
			{$t('common.back')}
		</Button>
		{#if project}
			<a
				href={resolve('/(app)/project/[id]', { id: String(project.id) })}
				class="inline-flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
			>
				<span
					class="size-2 shrink-0 rounded-full"
					style={`background-color: ${project.color}`}
				></span>
				<span class="truncate">{project.title}{#if settingsStore.troikiEnabled && project.troikiCategory}<TroikiTriggerIcon class="ml-1.5 inline-block size-3 align-middle text-muted-foreground/50" />{/if}</span>
			</a>
		{/if}
		{#if task?.parentId}
			<a
				href={resolve('/(app)/task/[id]', { id: String(task.parentId) })}
				class="inline-flex min-w-0 items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
			>
				<ArrowElbowUpLeftIcon class="size-3 shrink-0" />
				<span class="truncate">{task.parentTitle ?? task.parentId}</span>
			</a>
		{/if}
		<!-- Same violet archive mark the lists use (see TaskItem), so a parked task is
		     recognisable on its own page too — where no list badge is around to say so. -->
		{#if task?.planState === 'backlog'}
			<span
				class="inline-flex shrink-0 items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-violet-500"
				title={$t('task.backlogLabel')}
				aria-label={$t('task.backlogLabel')}
			>
				<ArchiveIcon class="size-3.5 shrink-0" />
			</span>
		{/if}
	</div>
	{#if task}
		<div class="flex shrink-0 items-center gap-1">
			<HarpoonJumpButton kind="task" id={task.id} />
			<TaskActionsMenu task={task} mutator={pageMutator} selectIncludesSelf={false} />
		</div>
	{/if}
</header>

{#if loader.loading}
	<div class="px-6 py-8 text-sm text-muted-foreground">{$t('app.loading')}</div>
{:else if loader.error && !notFound}
	<div class="px-6 py-8 text-sm text-muted-foreground">{loader.error}</div>
{:else if notFound || !task}
	<div class="px-6 py-8 text-sm text-muted-foreground">{$t('page.task.notFound')}</div>
{:else}
	<form
		onsubmit={(e) => {
			e.preventDefault();
		}}
		class="grid gap-8 p-6 sm:grid-cols-[1fr_16rem] sm:p-8"
	>
		<div class="flex min-w-0 flex-col gap-4">
			<div class="flex items-start gap-3">
				<button
					type="button"
					onclick={() => task && void toggleComplete(task, pageMutator, { removeWhenCompleted: false })}
					disabled={blocked}
					title={blocked ? $t('task.blockedTooltip') : undefined}
					aria-label={blocked
						? $t('task.blockedTooltip')
						: task?.status === 'completed'
							? $t('task.markIncomplete')
							: $t('task.markComplete')}
					class={checkboxClass}
					class:cursor-not-allowed={blocked}
				>
					{#if task?.status === 'completed'}
						<CheckIcon class="size-3" weight="bold" />
					{:else if blocked}
						<LockSimpleIcon class="size-5 {priorityTextClass}" weight="fill" />
					{/if}
				</button>
				<div class="min-w-0 flex-1">
					{#if showTitleRendered}
						<div
							role="textbox"
							tabindex="0"
							aria-label={$t('common.title')}
							onclick={() => void focusTitle()}
							onkeydown={(e) => {
								if (e.key === 'Enter' || e.key === ' ') {
									e.preventDefault();
									void focusTitle();
								}
							}}
							class="block w-full cursor-text break-words text-xl font-semibold leading-tight outline-none {task?.status === 'completed' ? 'text-muted-foreground line-through' : ''}"
						>
							<MarkdownText text={title} linkClass="text-muted-foreground underline underline-offset-2 hover:text-foreground" />{#if task?.isComplex}<span class="inline-flex align-middle" title={$t('task.complexTooltip')} aria-label={$t('task.complexMarker')}><GaugeIcon class="ml-2 inline-block size-5 text-red-500" weight="fill" /></span>{/if}{#if task?.autoSortedAt}<span class="inline-flex align-middle" title={$t('task.autoSortedTooltip')} aria-label={$t('task.autoSortedMarker')}><SparkleIcon class="ml-2 inline-block size-4 text-violet-500/70" weight="fill" /></span>{/if}{#if task?.autoSortUndecidedAt && !task?.autoSortedAt}<span class="inline-flex align-middle" title={$t('task.autoSortUndecidedTooltip')} aria-label={$t('task.autoSortUndecidedMarker')}><SealQuestionIcon class="ml-2 inline-block size-4 text-muted-foreground/60" /></span>{/if}
						</div>
					{:else}
						<textarea
							bind:this={titleEl}
							bind:value={title}
							use:cleanLinksOnPaste
							aria-label={$t('common.title')}
							placeholder={$t('page.task.namePlaceholder')}
							rows="1"
							oninput={(e) => {
								autoGrow(e.currentTarget as HTMLTextAreaElement);
								scheduleSave();
							}}
							onfocus={() => (titleFocused = true)}
							onblur={() => {
								titleFocused = false;
								if (title !== title.trim()) title = title.trim();
							}}
							onkeydown={(e) => {
								if (e.key === 'Enter') {
									e.preventDefault();
									(e.currentTarget as HTMLTextAreaElement).blur();
								}
							}}
							class="block w-full resize-none overflow-hidden break-words bg-transparent text-xl font-semibold leading-tight outline-none placeholder:text-muted-foreground/60 {task?.status === 'completed' ? 'text-muted-foreground line-through' : ''}"
						></textarea>
					{/if}
					{#if task}
						<div class="mt-1 flex items-center gap-1 text-xs text-muted-foreground">
							<span>#{task.id}</span>
							<button
								type="button"
								onclick={() => task && void copyTaskId(task)}
								aria-label={$t('page.task.copyId')}
								title={$t('page.task.copyId')}
								class="rounded p-0.5 transition-colors hover:bg-accent hover:text-foreground"
							>
								<CopyIcon class="size-3" />
							</button>
						</div>
					{/if}
				</div>
				{#if projectLockConflict}
					<p
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-project-lock-hint"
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
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-today-lock-hint"
					>
						<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
						<span>{$t('dialog.quickAdd.todayLockedHint')}</span>
					</p>
				{:else if weekLockConflict}
					<p
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-week-lock-hint"
					>
						<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
						<span>{$t('dialog.quickAdd.weekLockedHint')}</span>
					</p>
				{/if}
			</div>
			<div class="relative pl-2">
				{#if !description && !descriptionFocused}
					<TextAlignStartIcon class="pointer-events-none absolute left-2 top-[2px] size-3.5 text-muted-foreground/40" />
				{/if}
				{#if showDescriptionRendered}
					<div
						role="textbox"
						tabindex="0"
						aria-label={$t('common.description')}
						onclick={() => void focusDescription()}
						onkeydown={(e) => {
							if (e.key === 'Enter' || e.key === ' ') {
								e.preventDefault();
								void focusDescription();
							}
						}}
						class="block w-full cursor-text [overflow-wrap:anywhere] text-sm leading-relaxed text-foreground/70 outline-none"
					>
						{#if descriptionHasText}
							<MarkdownRich text={description} />
						{/if}
						{#if descriptionLinks.length > 0}
							<div class="mt-1 flex flex-wrap items-center gap-1.5">
								{#each descriptionLinks as link, i (i)}
									<ExternalLinkButton {link} />
								{/each}
							</div>
						{/if}
					</div>
				{:else}
					<textarea
						bind:this={descriptionEl}
						bind:value={description}
						use:cleanLinksOnPaste
						aria-label={$t('common.description')}
						placeholder={$t('page.task.descriptionPlaceholder')}
						rows="1"
						oninput={(e) => {
							autoGrow(e.currentTarget as HTMLTextAreaElement);
							scheduleSave();
						}}
						onfocus={() => (descriptionFocused = true)}
						onblur={() => (descriptionFocused = false)}
						class="block w-full resize-none overflow-hidden bg-transparent text-sm leading-relaxed text-foreground/70 outline-none placeholder:text-muted-foreground/60"
						class:pl-5={!description && !descriptionFocused}
					></textarea>
				{/if}
			</div>

			{#if task}
				<div class="px-2">
					<TaskRelationsSection {task} onUpdated={hydrate} />
				</div>
			{/if}

			<section class="flex flex-col gap-2">
				<div class="flex items-baseline justify-between gap-2">
					<span class="ml-2 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
						{$t('page.task.subtasks')}
					</span>
					{#if !inInbox && subtasks.items.length > 0}
						<span class="mr-2 text-[11px] text-muted-foreground/70">{subtasks.items.length}</span>
					{/if}
				</div>
				{#if inInbox}
					<div class="rounded-md border border-border/60 bg-muted/40 px-3 py-2.5 text-sm text-muted-foreground">
						{$t('page.task.inboxSubtasksNoticePre')}
						<button
							type="button"
							onclick={() => (moveDialogOpen = true)}
							class="underline underline-offset-2 transition-colors hover:text-foreground"
						>{$t('page.task.inboxSubtasksNoticeLink')}</button>.
					</div>
				{:else}
					{#if dependencyDrag.draggedId !== null}
						<TaskDragScrollZone direction="up" />
						<TaskDragScrollZone />
						<TaskDetachDropZone onDetach={(id) => void detachSubtask(id)} />
					{/if}
					{#if subtasks.items.length > 0}
						<div class="overflow-hidden rounded-md border border-border/60">
							{#if openSubtasks.length > 0}
								<TaskTree
									tasks={openSubtasks}
									showProject={false}
									draggable={task?.status !== 'completed'}
									collapseCompletedChildren
									mutator={subtaskMutator}
									onToggle={(t) =>
										toggleComplete(t, subtaskMutator, { removeWhenCompleted: false })}
									forceCompleted={task?.status === 'completed'}
								/>
							{/if}
							{#if completedSubtasks.length > 0}
								<CompletedTasksGroup
									tasks={completedSubtasks}
									draggable={false}
									mutator={subtaskMutator}
									onToggle={(t) =>
										toggleComplete(t, subtaskMutator, { removeWhenCompleted: false })}
								/>
							{/if}
						</div>
					{/if}
					<div class="flex items-center gap-2 rounded-md border border-dashed border-border/70 bg-muted/20 px-2.5 py-1.5 transition-colors focus-within:border-border focus-within:bg-muted/40">
						<PlusIcon class="size-3.5 shrink-0 text-muted-foreground" />
						<input
							bind:this={subtaskInputEl}
							bind:value={newSubtaskTitle}
							onkeydown={onSubtaskKeydown}
							disabled={creatingSubtask}
							placeholder={$t('page.task.addSubtaskPlaceholder')}
							aria-label={$t('page.task.addSubtaskPlaceholder')}
							class="w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground/60 disabled:opacity-60"
						/>
						{#if newSubtaskTitle.trim()}
							<Button
								type="button"
								size="xs"
								variant="secondary"
								onclick={() => void addSubtask()}
								disabled={creatingSubtask}
							>
								{$t('common.add')}
							</Button>
						{/if}
					</div>
				{/if}
			</section>
		</div>

		<aside class="flex flex-col gap-5 sm:border-l sm:border-border sm:pl-6">
			{#if !inInbox}
			<div class="flex flex-col gap-1.5">
				<span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
					{$t('page.task.date')}
				</span>
				<div class="flex items-center gap-1.5">
				<div
					class="inline-flex w-fit items-center gap-0.5 rounded-md border border-border bg-background p-0.5"
					role="group"
					aria-label={$t('dialog.quickAdd.dueDateAriaLabel')}
				>
					<button
						type="button"
						onclick={() => setDate(todayKey)}
						aria-pressed={isToday}
						class="inline-flex h-7 items-center rounded-[5px] px-2.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-[2px] focus-visible:ring-ring/50"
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
						class="inline-flex h-7 items-center rounded-[5px] px-2.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-[2px] focus-visible:ring-ring/50"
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
							class="relative inline-flex h-7 items-center gap-1 rounded-[5px] px-2 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-[2px] focus-visible:ring-ring/50 {isCustomDate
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
								align="end"
								sideOffset={6}
								class="z-50 rounded-md border border-border bg-popover text-popover-foreground shadow-md outline-none data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0"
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
				{#if dueDate}
					<button
						type="button"
						onclick={() => { dueDate = ''; scheduleSave(); }}
						aria-label={$t('page.task.clearDate')}
						title={$t('page.task.clearDate')}
						class="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
					>
						<XIcon class="size-3.5" />
					</button>
				{/if}
				</div>
				{#if projectLockConflict}
					<p
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-project-lock-hint"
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
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-today-lock-hint"
					>
						<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
						<span>{$t('dialog.quickAdd.todayLockedHint')}</span>
					</p>
				{:else if weekLockConflict}
					<p
						class="flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400"
						role="status"
						data-testid="task-week-lock-hint"
					>
						<LockSimpleIcon class="size-3.5 shrink-0" weight="fill" />
						<span>{$t('dialog.quickAdd.weekLockedHint')}</span>
					</p>
				{/if}
			</div>

			<div class="grid grid-cols-2 gap-5 sm:contents">
				<div class="flex flex-col gap-1.5">
					<span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
						{$t('page.task.priority')}
					</span>
					<PriorityPicker bind:value={priority} disabled={projectTroikiLocked} />
					{#if projectTroikiLocked}
						<span class="text-[10px] text-muted-foreground">
							{$t('page.task.priorityLockedByTroiki')}
						</span>
					{/if}
				</div>

				<div class="flex flex-col gap-1.5">
					<span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
						{$t('page.task.dayPart')}
					</span>
					<DayPartPicker bind:value={dayPart} />
				</div>
			</div>
			{/if}

			<div class="flex flex-col gap-1.5">
				<span class="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">
					{$t('page.task.repeat')}
				</span>
				<RecurrencePicker bind:value={recurrence} />
			</div>

			{#if allLabels.length > 0}
				<div class="flex flex-col gap-1.5">
					<span
						class="text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground"
					>
						{$t('page.task.labels')}
					</span>
					{#if selectedLabels.length > 0}
						<div class="flex flex-wrap gap-1">
							{#each selectedLabels as label (label.id)}
								<button
									type="button"
									onclick={() =>
										toggleLabel(label.id, label.name, autoLabelNames.has(label.name))}
									aria-label={$t('task.removeLabel', { values: { name: label.name } })}
									title={$t('task.removeLabel', { values: { name: label.name } })}
									class="group/chip inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-xs font-medium text-foreground transition-opacity hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
									style={label.color
										? `background-color: color-mix(in srgb, ${label.color} 32%, transparent);`
										: 'background-color: var(--accent);'}
								>
									{label.name}
									<XIcon
										class="size-3 opacity-0 transition-opacity group-hover/chip:opacity-60 group-focus/chip:opacity-60 group-focus-visible/chip:opacity-60"
									/>
								</button>
							{/each}
						</div>
					{/if}
					<LabelPicker value={labelIds} onValueChange={onLabelsChange} />
				</div>
			{/if}
		</aside>
	</form>
{/if}

<MoveTaskDialog bind:open={moveDialogOpen} task={task} mutator={pageMutator} />
<DependencyDragTooltip drag={dependencyDrag} tasks={subtasks.items} />
