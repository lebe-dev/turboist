<script lang="ts">
	import CalendarIcon from 'phosphor-svelte/lib/Calendar';
	import FunnelIcon from 'phosphor-svelte/lib/Funnel';
	import ChartBarIcon from 'phosphor-svelte/lib/ChartBar';
	import LockSimpleIcon from 'phosphor-svelte/lib/LockSimple';
	import { Button } from '$lib/components/ui/button';
	import { t, locale } from '$lib/i18n';
	import { views as viewsApi } from '$lib/api/endpoints/views';
	import { calendars as calendarsApi } from '$lib/api/endpoints/calendars';
	import { getApiClient } from '$lib/api/client';
	import { configStore } from '$lib/stores/config.svelte';
	import { userStateStore } from '$lib/stores/userState.svelte';
	import type { CalendarEvent, Task } from '$lib/api/types';
	import CalendarEventItem from '$lib/components/calendar/CalendarEventItem.svelte';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import ViewHeader from '$lib/components/view/ViewHeader.svelte';
	import ViewContent from '$lib/components/view/ViewContent.svelte';
	import LimitBadge from '$lib/components/view/LimitBadge.svelte';
	import LimitReachedBanner from '$lib/components/view/LimitReachedBanner.svelte';
	import GroupHeader from '$lib/components/view/GroupHeader.svelte';
	import CompletedThisWeekFooter from '$lib/components/view/CompletedThisWeekFooter.svelte';
	import WeekPlanStats from '$lib/components/view/WeekPlanStats.svelte';
	import { weekPlanStats } from '$lib/utils/weekPlanStats';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { groupTreeByDay } from '$lib/utils/viewGroup';
	import { buildTree, flattenTree, matchesSelfOrAncestor } from '$lib/utils/taskTree';
	import { calendarEventsOrEmpty, groupCalendarEventsByDay, isPastCalendarEvent } from '$lib/utils/calendar';
	import {
		dayKeyInTz,
		dayStartUtcInTz,
		daysBetweenKeys,
		formatDayKeyRange,
		parseIso,
		toIsoUtc,
		weekRangeKeys
	} from '$lib/utils/format';
	import { toggleComplete } from '$lib/utils/taskActions';
	import { nowStore } from '$lib/stores/now.svelte';
	import { useListMutator } from '$lib/hooks/useListMutator.svelte';
	import { usePageLoad } from '$lib/hooks/usePageLoad.svelte';
	import { useInvalidation } from '$lib/hooks/useInvalidation.svelte';
	import { untrack } from 'svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { weekLockStore } from '$lib/stores/weekLock.svelte';


	const ONLY_PLANNED_KEY = 'turboist:week:only-planned';

	function loadOnlyPlanned(): boolean {
		if (typeof localStorage === 'undefined') return false;
		return localStorage.getItem(ONLY_PLANNED_KEY) === '1';
	}

	let calendarEvents = $state<CalendarEvent[]>([]);
	let now = $state(new Date());
	let onlyPlanned = $state(loadOnlyPlanned());

	function toggleOnlyPlanned(): void {
		onlyPlanned = !onlyPlanned;
		if (typeof localStorage !== 'undefined') {
			localStorage.setItem(ONLY_PLANNED_KEY, onlyPlanned ? '1' : '0');
		}
	}

	const list = useListMutator<Task>();
	const { mutator } = list;
	const plannedTotal = $derived(
		list.items.filter((t) => t.planState === 'week' && t.status === 'open' && !t.parentId).length
	);

	// Only what was planned for the week: tasks that are here merely because they
	// fall due inside it say nothing about what the week was planned around.
	const planStats = $derived(
		weekPlanStats(
			list.items.filter((t) => t.planState === 'week'),
			projectsStore.items
		)
	);

	const tz = $derived(configStore.value?.timezone ?? null);
	const activeCalendarEvents = $derived(
		settingsStore.calendarHidePastEvents
			? calendarEvents.filter((event) => !isPastCalendarEvent(event, now, tz))
			: calendarEvents
	);
	// Group by the root task of each subtree (not each task's own due date) so
	// subtasks stay nested under their parent's day group even when they have
	// no due date of their own — the API already includes them regardless of
	// whether they individually belong to the week.
	const allRoots = $derived(buildTree(list.items));
	const visibleRoots = $derived(
		onlyPlanned ? allRoots.filter((r) => r.task.planState === 'week') : allRoots
	);
	const visibleTasks = $derived(flattenTree(visibleRoots));
	const groups = $derived(groupTreeByDay(visibleRoots, tz, nowStore.now));
	const eventGroups = $derived(
		groupCalendarEventsByDay(activeCalendarEvents, {
			today: $t('common.today'),
			tomorrow: $t('common.tomorrow'),
			yesterday: $t('common.yesterday')
		}, tz)
	);
	const combinedGroups = $derived.by(() => {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const byKey = new Map<
			string,
			{
				dayKey: string;
				label: string;
				tasks: Task[];
				events: CalendarEvent[];
			}
		>();
		for (const group of groups) {
			byKey.set(group.dayKey, {
				dayKey: group.dayKey,
				label: group.label,
				tasks: group.tasks,
				events: []
			});
		}
		for (const group of eventGroups) {
			const existing = byKey.get(group.dayKey);
			if (existing) existing.events = group.events;
			else {
				byKey.set(group.dayKey, {
					dayKey: group.dayKey,
					label: group.label,
					tasks: [],
					events: group.events
				});
			}
		}
		return [...byKey.values()]
			.filter(
				(g) =>
					g.dayKey === 'no-date' ||
					(g.dayKey >= weekRange.startKey && g.dayKey < weekRange.endKey)
			)
			.sort((a, b) => {
				if (a.dayKey === 'no-date') return 1;
				if (b.dayKey === 'no-date') return -1;
				return a.dayKey < b.dayKey ? -1 : a.dayKey > b.dayKey ? 1 : 0;
			});
	});
	const limit = $derived(configStore.value?.weekly.limit ?? null);
	const exceeded = $derived(limit !== null && plannedTotal >= limit);
	const weekRange = $derived(weekRangeKeys(nowStore.now, tz));
	const weekRangeLabel = $derived(
		formatDayKeyRange(weekRange.startKey, weekRange.endKey, $locale, tz)
	);
	const daysPassed = $derived(daysBetweenKeys(weekRange.startKey, nowStore.todayKey));
	const daysLeftCount = $derived(daysPassed >= 1 ? 7 - daysPassed : 0);
	const weekLocked = $derived(weekLockStore.isActive(nowStore.now));

	function dueInWeek(t: Task): boolean {
		const dt = parseIso(t.dueAt);
		if (!dt) return false;
		const key = dayKeyInTz(dt, tz);
		return key >= weekRange.startKey && key < weekRange.endKey;
	}

	function isWeekMember(t: Task): boolean {
		return t.planState === 'week' || dueInWeek(t);
	}

	// The week payload also carries the whole open subtree of every matched task
	// (see repo.ListWeek), so a subtask is legitimately here without any week
	// membership of its own. Judging it by `isWeekMember` alone would drop the row
	// on any in-place edit — changing its day part, for one.
	function belongs(t: Task): boolean {
		return matchesSelfOrAncestor(t, list.items, isWeekMember);
	}

	const loader = usePageLoad(async (isValid) => {
		const start = toIsoUtc(dayStartUtcInTz(weekRange.startKey, tz));
		const end = toIsoUtc(dayStartUtcInTz(weekRange.endKey, tz));
		const res = await viewsApi.week(getApiClient(), {
			contextId: userStateStore.activeContextId ?? undefined
		});
		if (!isValid()) return;
		list.setFromServer(res.items);
		void loadCalendarEvents(start, end, isValid);
	}, {
		errorMessage: $t('page.week.errorLoading'),
		autoLoad: false,
		initialLoading: true,
		epoch: () => list.epoch
	});

	async function loadCalendarEvents(
		start: string,
		end: string,
		isValid: () => boolean
	): Promise<void> {
		const events = await calendarEventsOrEmpty(calendarsApi.events(getApiClient(), start, end));
		if (isValid()) calendarEvents = events;
	}

	// See today/+page.svelte: $derived gates equal values, untrack keeps the
	// fetcher's own store reads out of this effect's dependency set.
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
</script>

<ViewHeader stackOnMobile>
	{#snippet meta()}
		<p class="text-xl font-semibold leading-tight tracking-tight text-foreground sm:text-2xl">
			{weekRangeLabel}
		</p>
		{#if daysLeftCount > 0}
			<p class="mt-1 text-sm text-muted-foreground">
				{$t('page.week.daysLeft', { values: { count: daysLeftCount } })}
			</p>
		{/if}
		<WeekPlanStats stats={planStats} showTroiki={settingsStore.troikiEnabled} />
	{/snippet}
	{#snippet actions()}
		<Button href="/week/summary" variant="outline" size="sm" title={$t('page.weekSummary.open')}>
			<ChartBarIcon />
			<span>{$t('page.weekSummary.action')}</span>
		</Button>
		<Button
			variant={onlyPlanned ? 'secondary' : 'outline'}
			size="sm"
			onclick={toggleOnlyPlanned}
			aria-pressed={onlyPlanned}
			title={$t('page.week.onlyPlannedTooltip')}
		>
			<FunnelIcon weight={onlyPlanned ? 'fill' : 'regular'} />
			<span>{$t('page.week.onlyPlanned')}</span>
		</Button>
		{#if limit !== null}
			<LimitBadge count={plannedTotal} {limit} />
		{/if}
		{#if weekLocked}
			<span
				data-testid="week-lock-badge"
				class="inline-flex items-center gap-1 rounded-full border border-primary/30 bg-primary/10 px-2.5 py-0.5 text-xs font-medium text-primary"
			>
				<LockSimpleIcon class="size-3.5" weight="fill" />
				<span>{$t('page.week.lock.activeBadge')}</span>
			</span>
		{/if}
	{/snippet}
	{#snippet banner()}
		{#if weekLocked}
			<div
				role="status"
				data-testid="week-lock-banner"
				class="flex items-center gap-2 rounded-md border border-primary/30 bg-primary/5 px-3 py-2 text-xs text-foreground"
			>
				<LockSimpleIcon class="size-4 shrink-0 text-primary" weight="fill" />
				<span>{$t('page.week.lock.activeBanner')}</span>
			</div>
		{/if}
		{#if exceeded && limit !== null}
			<LimitReachedBanner
				message={$t('page.week.limitReached', { values: { total: plannedTotal, limit } })}
			/>
		{/if}
	{/snippet}
</ViewHeader>

<div class="px-2 py-2">
	<ViewContent
		loading={loader.loading}
		isEmpty={visibleTasks.length === 0 && activeCalendarEvents.length === 0}
		emptyIcon={CalendarIcon}
		emptyTitle={$t('page.week.emptyTitle')}
		emptyDescription={$t('page.week.emptyDescription')}
	>
		<div class="flex flex-col gap-4 py-2">
			{#each combinedGroups as group (group.dayKey)}
				<section>
					<GroupHeader label={group.label} />
					{#each group.events as event (event.id)}
						<CalendarEventItem {event} timezone={tz} />
					{/each}
					<TaskTree
						tasks={group.tasks}
						showUnplannedBadge
						{mutator}
						{belongs}
						onToggle={(t) => toggleComplete(t, mutator)}
					/>
				</section>
			{/each}
		</div>
	</ViewContent>
	{#if !loader.loading}
		<CompletedThisWeekFooter />
	{/if}
</div>
