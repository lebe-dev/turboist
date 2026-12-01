<script lang="ts">
	import SunIcon from 'phosphor-svelte/lib/Sun';
	import WarningIcon from 'phosphor-svelte/lib/Warning';
	import { views as viewsApi } from '$lib/api/endpoints/views';
	import { calendars as calendarsApi } from '$lib/api/endpoints/calendars';
	import { getApiClient } from '$lib/api/client';
	import type { CalendarEvent, Task } from '$lib/api/types';
	import { t } from '$lib/i18n';
	import CalendarEventItem from '$lib/components/calendar/CalendarEventItem.svelte';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import ViewContent from '$lib/components/view/ViewContent.svelte';
	import DayPartSection from '$lib/components/view/DayPartSection.svelte';
	import CompletedTodayFooter from '$lib/components/view/CompletedTodayFooter.svelte';
	import CompleteOverdueDialog from '$lib/components/dialog/CompleteOverdueDialog.svelte';
	import { activeDayPart, dayPartGroupMeta, groupByDayPart } from '$lib/utils/viewGroup';
	import { parseIso, dayKeyInTz, dayStartUtcInTz, isOverdue, shiftDayKey, toIsoUtc } from '$lib/utils/format';
	import { calendarEventsOrEmpty, groupCalendarEventsByDayPart, isPastCalendarEvent } from '$lib/utils/calendar';
	import { configStore } from '$lib/stores/config.svelte';
	import { nowStore } from '$lib/stores/now.svelte';
	import { todayProjectsStore, distinctProjectIds } from '$lib/stores/todayProjects.svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { userStateStore } from '$lib/stores/userState.svelte';
	import { toggleComplete, updateTaskFields } from '$lib/utils/taskActions';
	import type { DayPart } from '$lib/api/types';
	import type { DayPartGroup } from '$lib/utils/viewGroup';
	import { useListMutator } from '$lib/hooks/useListMutator.svelte';
	import { usePageLoad } from '$lib/hooks/usePageLoad.svelte';
	import { useInvalidation } from '$lib/hooks/useInvalidation.svelte';
	import { setContext, untrack } from 'svelte';
	import DayPartDropBar from '$lib/components/view/DayPartDropBar.svelte';
	import { useDayPartDrag } from '$lib/hooks/useDayPartDrag.svelte';
	import { DAY_PART_DRAG_KEY } from '$lib/context/dependencyDrag';
	import { setTouchDayPartDragListener } from '$lib/utils/dnd';

	let total = $state(0);
	let completedCount = $state(0);
	let calendarEvents = $state<CalendarEvent[]>([]);
	let now = $state(new Date());

	const list = useListMutator<Task>({
		onRemove: () => {
			total = Math.max(0, total - 1);
			completedCount += 1;
		}
	});

	// When a parent task is removed (completed), cascade-remove its subtasks so
	// they don't linger as orphaned roots in day-part sections.
	const baseMutator = list.mutator;
	const mutator = {
		replace: (t: Task) => baseMutator.replace(t),
		remove(id: number) {
			const toRemove: number[] = [];
			const collect = (parentId: number) => {
				for (const t of list.items) {
					if (t.parentId === parentId) {
						toRemove.push(t.id);
						collect(t.id);
					}
				}
			};
			collect(id);
			baseMutator.remove(id);
			for (const subId of toRemove) baseMutator.remove(subId);
		},
		insertAfter: (id: number, t: Task) => baseMutator.insertAfter(id, t),
		add: (t: Task) => baseMutator.add(t),
		// A write that reaches a task's subtasks needs the whole list on screen.
		all: () => list.items
	};

	const tz = $derived(configStore.value?.timezone ?? null);
	const dayParts = $derived(configStore.value?.dayParts);

	// Offer the projects worked on today in the quick-add dialog; gone with the page.
	$effect(() => {
		todayProjectsStore.set(distinctProjectIds(list.items));
	});
	$effect(() => () => todayProjectsStore.clear());

	const overdueTasks = $derived(list.items.filter((t) => isOverdue(t.dueAt, tz)));
	const todayTasks = $derived(list.items.filter((t) => !isOverdue(t.dueAt, tz)));
	const groups = $derived(groupByDayPart(todayTasks, dayParts));
	const pastCalendarEvents = $derived(
		settingsStore.calendarHidePastEvents
			? calendarEvents.filter((event) => isPastCalendarEvent(event, now, tz))
			: []
	);
	const activeCalendarEvents = $derived(
		settingsStore.calendarHidePastEvents
			? calendarEvents.filter((event) => !isPastCalendarEvent(event, now, tz))
			: calendarEvents
	);
	const calendarGroups = $derived(groupCalendarEventsByDayPart(activeCalendarEvents, dayParts, tz));
	const combinedGroups = $derived(
		dayPartGroupMeta(dayParts)
			.map((meta) => ({
				...meta,
				tasks: groups.find((g) => g.part === meta.part)?.tasks ?? [],
				events: calendarGroups.find((g) => g.part === meta.part)?.events ?? []
			}))
			.filter((g) => g.tasks.length > 0 || g.events.length > 0)
	);

	const active = $derived(activeDayPart(nowStore.now, dayParts, tz));

	// Carrying a task from one phase of the day to another. Only a task filed
	// under a phase can be picked up — an overdue one stays put, since a new
	// phase would leave it overdue all the same.
	const dayPartDrag = useDayPartDrag({
		originOf: (id) => {
			const task = todayTasks.find((x) => x.id === id);
			return task && task.status === 'open' ? (task.dayPart ?? 'none') : null;
		},
		onMove: (id, part) => {
			const task = todayTasks.find((x) => x.id === id);
			if (task) void updateTaskFields(task, mutator, { dayPart: part });
		}
	});
	setContext(DAY_PART_DRAG_KEY, dayPartDrag);
	$effect(() =>
		setTouchDayPartDragListener({
			begin: (id, point) => dayPartDrag.begin(id, point),
			over: (part, point) => {
				dayPartDrag.movePointer(point);
				dayPartDrag.over(part);
			},
			drop: (part) => dayPartDrag.drop(part)
		})
	);

	let completeDialogOpen = $state(false);
	let pendingCompleteTask = $state<Task | null>(null);

	const loader = usePageLoad(
		async (isValid) => {
			const ctxId = userStateStore.activeContextId ?? undefined;
			const todayKey = dayKeyInTz(new Date(), tz);
			const start = toIsoUtc(dayStartUtcInTz(todayKey, tz));
			const end = toIsoUtc(dayStartUtcInTz(shiftDayKey(todayKey, 1), tz));
			const bundle = await viewsApi.today(getApiClient(), { contextId: ctxId });
			if (!isValid()) return;
			const { today: open, overdue, completedToday: completed } = bundle;
			const seen: Record<number, true> = {};
			const merged: Task[] = [];
			for (const t of [...overdue.items, ...open.items]) {
				if (seen[t.id]) continue;
				seen[t.id] = true;
				merged.push(t);
			}
			list.setFromServer(merged);
			total = open.total + overdue.total;
			completedCount = completed.total;
			void loadCalendarEvents(start, end, isValid);
		},
		{
			errorMessage: $t('page.today.errorLoading'),
			autoLoad: false,
			initialLoading: true,
			epoch: () => list.epoch
		}
	);

	async function loadCalendarEvents(
		start: string,
		end: string,
		isValid: () => boolean
	): Promise<void> {
		const events = await calendarEventsOrEmpty(calendarsApi.events(getApiClient(), start, end));
		if (isValid()) calendarEvents = events;
	}

	// Reload when the user switches the active context — and ONLY then. The trigger
	// goes through a $derived so an equal value never fires, and the refetch is
	// untracked so the reads the fetcher performs before its first await (timezone,
	// context id) do not silently become dependencies of this effect. Without
	// either guard a routine /api/v1/config refresh re-ran this and blanked the
	// list behind a spinner mid-click.
	const activeContextId = $derived(userStateStore.activeContextId);
	$effect(() => {
		void activeContextId;
		untrack(() => void loader.refetch());
	});

	let lastDayKey = $state(nowStore.todayKey);
	$effect(() => {
		const k = nowStore.todayKey;
		if (k !== lastDayKey) {
			lastDayKey = k;
			void loader.revalidate();
		}
	});

	useInvalidation(['tasks', 'calendar'], () => void loader.revalidate());

	$effect(() => {
		const timer = window.setInterval(() => {
			now = new Date();
		}, 60_000);
		return () => window.clearInterval(timer);
	});

	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ task: Task }>).detail;
			const t = detail?.task;
			if (!t || t.status !== 'open' || !belongs(t)) return;
			const ctxId = userStateStore.activeContextId ?? null;
			if (ctxId !== null && t.contextId !== ctxId) return;
			if (list.items.some((x) => x.id === t.id)) return;
			list.items = [...list.items, t];
			total += 1;
		};
		window.addEventListener('turboist:task-created', handler);
		return () => window.removeEventListener('turboist:task-created', handler);
	});

	function isToday(t: Task): boolean {
		const dt = parseIso(t.dueAt);
		if (!dt) return false;
		return dayKeyInTz(dt, tz) === nowStore.todayKey;
	}

	// Tasks belong on this page when they are due today OR are overdue.
	// Overdue tasks rendered above the day-part sections; rescheduling them to
	// today moves them into the day-part sections without a refetch.
	function belongs(t: Task): boolean {
		return isToday(t) || isOverdue(t.dueAt, tz);
	}

	function bulkMove(group: DayPartGroup, targetPart: DayPart): void {
		for (const task of group.tasks) {
			void updateTaskFields(task, mutator, { dayPart: targetPart });
		}
	}

	function onUncompletedFromFooter(): void {
		completedCount = Math.max(0, completedCount - 1);
	}

	async function handleToggle(task: Task): Promise<void> {
		if (task.status !== 'completed' && isOverdue(task.dueAt, tz)) {
			pendingCompleteTask = task;
			completeDialogOpen = true;
			return;
		}
		await toggleComplete(task, mutator, { belongs });
	}

	async function confirmOverdueComplete(completedAt: string): Promise<void> {
		const task = pendingCompleteTask;
		if (!task) return;
		await toggleComplete(task, mutator, { belongs, completedAt });
		pendingCompleteTask = null;
	}
</script>

<div class="px-2 py-2">
	<ViewContent
		loading={loader.loading}
		isEmpty={list.items.length === 0 && completedCount === 0 && calendarEvents.length === 0}
		emptyIcon={SunIcon}
		emptyTitle={$t('page.today.emptyTitle')}
		emptyDescription={$t('page.today.emptyDescription')}
	>
		<div class="flex flex-col gap-4 py-2">
			{#if overdueTasks.length > 0}
				<section class="rounded-lg border border-destructive/40 px-1 py-2">
					<header class="flex items-center gap-2 px-2 py-1 text-sm font-medium text-destructive">
						<WarningIcon class="size-4" weight="fill" />
						<span>{$t('page.today.overdueTitle')}</span>
						<span class="text-muted-foreground">({overdueTasks.length})</span>
					</header>
					<TaskTree
						tasks={overdueTasks}
						hideTodayBadge
						showUnplannedBadge
						{mutator}
						{belongs}
						onToggle={handleToggle}
					/>
				</section>
			{/if}

			{#each combinedGroups as group (group.part)}
				<DayPartSection
					part={group.part}
					label={group.label}
					interval={group.interval}
					count={group.tasks.length + group.events.length}
					active={group.part === active || combinedGroups.length === 1}
					onBulkMove={(targetPart) => bulkMove(group, targetPart)}
				>
					{#each group.events as event (event.id)}
						<CalendarEventItem {event} timezone={tz} dayPart={group.part} />
					{/each}
					<TaskTree
						tasks={group.tasks}
						hideTodayBadge
						showUnplannedBadge
						draggable
						{mutator}
						{belongs}
						onToggle={handleToggle}
					/>
				</DayPartSection>
			{/each}

			<CompletedTodayFooter
				count={completedCount}
				calendarEvents={pastCalendarEvents}
				timezone={tz}
				onUncompleteOutside={onUncompletedFromFooter}
			/>
		</div>
	</ViewContent>
</div>

{#if dayPartDrag.draggedId !== null}
	<DayPartDropBar drag={dayPartDrag} parts={dayPartGroupMeta(dayParts)} />
{/if}

<CompleteOverdueDialog
	bind:open={completeDialogOpen}
	task={pendingCompleteTask}
	onConfirm={confirmOverdueComplete}
/>
