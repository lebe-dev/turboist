<script lang="ts">
	import { toast } from 'svelte-sonner';
	import InboxIcon from 'phosphor-svelte/lib/Tray';
	import { t } from '$lib/i18n';
	import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
	import { getApiClient } from '$lib/api/client';
	import { configStore } from '$lib/stores/config.svelte';
	import { inboxStatsStore } from '$lib/stores/inboxStats.svelte';
	import { recentItemsStore } from '$lib/stores/recentItems.svelte';
	import type { Task, TaskInput } from '$lib/api/types';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import ViewContent from '$lib/components/view/ViewContent.svelte';
	import InboxProcessingButton from '$lib/components/inbox/InboxProcessingButton.svelte';
	import { toggleComplete, describeError } from '$lib/utils/taskActions';
	import { useListMutator } from '$lib/hooks/useListMutator.svelte';
	import { usePageLoad } from '$lib/hooks/usePageLoad.svelte';
	import { useInvalidation } from '$lib/hooks/useInvalidation.svelte';
	import { dayStartUtcInTz, toIsoUtc } from '$lib/utils/format';
	import { nowStore } from '$lib/stores/now.svelte';


	let creatingOverflow = $state(false);

	const warnThreshold = $derived(configStore.value?.inbox.warnThreshold ?? 0);
	const overflowTask = $derived(configStore.value?.inbox.overflowTask ?? null);
	const processingEnabled = $derived(configStore.value?.inbox.processingEnabled ?? false);

	function applyCount(count: number): void {
		inboxStatsStore.set(count, warnThreshold > 0 && count > warnThreshold);
	}

	const list = useListMutator<Task>({
		onRemove: () => applyCount(Math.max(0, inboxStatsStore.count - 1))
	});
	const { mutator } = list;

	const sortedTasks = $derived(
		[...list.items].sort((a, b) => b.createdAt.localeCompare(a.createdAt))
	);

	const loader = usePageLoad(async (isValid) => {
		const res = await tasksApi.inbox(getApiClient());
		if (!isValid()) return;
		list.setFromServer(res.tasks);
		inboxStatsStore.set(res.count, res.warnThresholdExceeded);
	}, { errorMessage: $t('page.inbox.errorLoading'), epoch: () => list.epoch });

	useInvalidation(['tasks', 'inbox'], () => void loader.revalidate());

	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ task: Task }>).detail;
			if (!detail?.task || detail.task.inboxId === null) return;
			if (list.items.some((x) => x.id === detail.task.id)) return;
			list.items = [...list.items, detail.task];
			applyCount(inboxStatsStore.count + 1);
		};
		window.addEventListener('turboist:task-created', handler);
		return () => window.removeEventListener('turboist:task-created', handler);
	});

	async function createOverflowTask(): Promise<void> {
		if (!overflowTask || creatingOverflow) return;
		creatingOverflow = true;
		try {
			const tz = configStore.value?.timezone ?? null;
			const todayKey = nowStore.todayKey;
			const payload: TaskInput = {
				title: overflowTask.title,
				priority: overflowTask.priority,
				dueAt: toIsoUtc(dayStartUtcInTz(todayKey, tz)),
				dueHasTime: false
			};
			const created = await tasksApi.createInbox(getApiClient(), payload);
			recentItemsStore.visitTask(created);
			list.items = [...list.items, created];
			applyCount(inboxStatsStore.count + 1);
			toast.success($t('page.inbox.cleanupTaskCreated'));
		} catch (err) {
			toast.error(describeError(err, $t('page.inbox.failedCreateCleanup')));
		} finally {
			creatingOverflow = false;
		}
	}

</script>

<div class="px-2 py-2">
	<div class="px-3 pt-2 pb-4">
		<div class="flex items-center justify-between gap-3">
			<h1 class="text-2xl font-bold tracking-tight">{$t('nav.inbox')}</h1>
			{#if processingEnabled && list.items.length > 0}
				<InboxProcessingButton />
			{/if}
		</div>
		<p class="mt-1 text-sm text-muted-foreground">{$t('page.inbox.subtitle')}</p>
	</div>
	{#if inboxStatsStore.warnThresholdExceeded && configStore.value}
		<p class="mt-3 mb-4 px-3 text-sm text-muted-foreground">
			{$t('page.inbox.overCapacity', {
				values: { count: inboxStatsStore.count, limit: configStore.value.inbox.warnThreshold }
			})} {#if overflowTask}<button
					type="button"
					class="underline underline-offset-2 hover:text-foreground disabled:opacity-50"
					disabled={creatingOverflow}
					onclick={createOverflowTask}
				>{$t('page.inbox.createCleanupButton', { values: { title: overflowTask.title } })}</button>.
			{/if}
		</p>
	{/if}
	<ViewContent
		loading={loader.loading}
		isEmpty={list.items.length === 0}
		emptyIcon={InboxIcon}
		emptyTitle={$t('page.inbox.emptyTitle')}
		emptyDescription={$t('page.inbox.emptyDescription')}
	>
		<TaskTree
			tasks={sortedTasks}
			showProject={false}
			{mutator}
			belongs={(t) => t.inboxId !== null}
			onToggle={(t) => toggleComplete(t, mutator)}
		/>
	</ViewContent>
</div>
