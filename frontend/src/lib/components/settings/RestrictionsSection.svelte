<script lang="ts">
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { Switch } from '$lib/components/ui/switch';
	import { getApiClient } from '$lib/api/client';
	import { projects as projectsApi } from '$lib/api/endpoints/projects';
	import type { Project } from '$lib/api/types';
	import { configStore } from '$lib/stores/config.svelte';
	import { nowStore } from '$lib/stores/now.svelte';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { todayLockStore } from '$lib/stores/todayLock.svelte';
	import { weekLockStore } from '$lib/stores/weekLock.svelte';
	import { formatProjectLockUntil, isProjectLocked } from '$lib/utils/projectLock';
	import { describeError } from '$lib/utils/taskActions';
	import { locale, t } from '$lib/i18n';

	type ExemptField = 'todayLockExempt' | 'weekLockExempt';

	const busyKeys = new SvelteSet<string>();

	const todayActive = $derived(todayLockStore.isActive(nowStore.now));
	const weekActive = $derived(weekLockStore.isActive(nowStore.now));
	const openProjects = $derived(projectsStore.items.filter((p) => p.status === 'open'));
	const lockedProjects = $derived(
		projectsStore.items.filter((p) => isProjectLocked(p, nowStore.now))
	);

	function formatUntil(until: string | null): string {
		if (!until) return '';
		const date = new Date(until);
		if (!Number.isFinite(date.getTime())) return until;
		const tz = configStore.value?.timezone;
		return date.toLocaleString($locale === 'ru' ? 'ru-RU' : 'en-US', {
			dateStyle: 'medium',
			timeStyle: 'short',
			...(tz ? { timeZone: tz } : {})
		});
	}

	async function setWeekLockEnabled(v: boolean): Promise<void> {
		try {
			await settingsStore.setWeekLockEnabled(v);
			toast.success($t('settings.restrictions.updated'));
		} catch (err) {
			toast.error(describeError(err, $t('settings.restrictions.updateFailed')));
		}
	}

	async function toggleExempt(project: Project, field: ExemptField, value: boolean): Promise<void> {
		const key = `${project.id}:${field}`;
		if (busyKeys.has(key)) return;
		busyKeys.add(key);
		try {
			const updated = await projectsApi.update(getApiClient(), project.id, { [field]: value });
			projectsStore.upsert(updated);
		} catch (err) {
			toast.error(describeError(err, $t('settings.restrictions.exemptUpdateFailed')));
		} finally {
			busyKeys.delete(key);
		}
	}
</script>

<section class="flex flex-col gap-3 rounded-lg border border-border bg-card p-5 shadow-sm">
	<div class="flex items-start justify-between gap-3">
		<div class="flex flex-col gap-0.5">
			<h2 class="text-sm font-semibold">{$t('settings.restrictions.weekLockHeading')}</h2>
			<p class="text-xs text-muted-foreground">
				{$t('settings.restrictions.weekLockDescription')}
			</p>
		</div>
		<Switch
			checked={settingsStore.weekLockEnabled}
			onCheckedChange={setWeekLockEnabled}
			aria-label={$t('settings.restrictions.weekLockToggle')}
		/>
	</div>
</section>

<section class="flex flex-col gap-3 rounded-lg border border-border bg-card p-5 shadow-sm">
	<h2 class="text-sm font-semibold">{$t('settings.restrictions.statusHeading')}</h2>
	<div class="flex flex-col gap-2 text-xs">
		<div class="flex items-center justify-between gap-3">
			<span class="font-medium text-foreground">{$t('settings.restrictions.todayLockLabel')}</span>
			<span class={todayActive ? 'text-primary' : 'text-muted-foreground'}>
				{todayActive
					? $t('settings.restrictions.statusActiveUntil', {
							values: { until: formatUntil(todayLockStore.until) }
						})
					: $t('settings.restrictions.statusInactive')}
			</span>
		</div>
		<div class="flex items-center justify-between gap-3">
			<span class="font-medium text-foreground">{$t('settings.restrictions.weekLockLabel')}</span>
			<span class={weekActive ? 'text-primary' : 'text-muted-foreground'}>
				{weekActive
					? $t('settings.restrictions.statusActiveUntil', {
							values: { until: formatUntil(weekLockStore.until) }
						})
					: $t('settings.restrictions.statusInactive')}
			</span>
		</div>
		{#if lockedProjects.length > 0}
			<div
				class="mt-1 flex flex-col gap-2 border-t border-border/50 pt-2.5"
				data-testid="locked-projects-list"
			>
				<span class="font-medium text-foreground">{$t('settings.restrictions.projectLocksLabel')}</span>
				<div class="flex flex-col gap-1.5">
					{#each lockedProjects as project (project.id)}
						<div class="flex items-center justify-between gap-3">
							<div class="flex min-w-0 items-center gap-2">
								<span
									class="size-2 shrink-0 rounded-full"
									style="background-color: {project.color};"
								></span>
								<span class="truncate text-foreground">{project.title}</span>
							</div>
							<span class="shrink-0 text-primary">
								{$t('settings.restrictions.statusActiveUntil', {
									values: {
										until: formatProjectLockUntil(
											project.workLockedUntil,
											$locale,
											configStore.value?.timezone ?? null
										)
									}
								})}
							</span>
						</div>
					{/each}
				</div>
			</div>
		{/if}
	</div>
</section>

<section class="flex flex-col gap-3 rounded-lg border border-border bg-card p-5 shadow-sm">
	<div class="flex flex-col gap-0.5">
		<h2 class="text-sm font-semibold">{$t('settings.restrictions.exemptionsHeading')}</h2>
		<p class="text-xs text-muted-foreground">
			{$t('settings.restrictions.exemptionsDescription')}
		</p>
	</div>

	{#if openProjects.length === 0}
		<p class="text-sm text-muted-foreground">{$t('settings.restrictions.exemptionsEmpty')}</p>
	{:else}
		<div class="flex flex-col divide-y divide-border/50">
			<div class="flex items-center justify-end gap-4 pb-2 text-xs font-medium text-muted-foreground">
				<span class="w-14 text-center">{$t('settings.restrictions.todayColumn')}</span>
				<span class="w-14 text-center">{$t('settings.restrictions.weekColumn')}</span>
			</div>
			{#each openProjects as project (project.id)}
				<div class="flex items-center justify-between gap-3 py-2.5">
					<div class="flex min-w-0 items-center gap-2">
						<span
							class="size-2.5 shrink-0 rounded-full"
							style="background-color: {project.color};"
						></span>
						<span class="truncate text-sm text-foreground">{project.title}</span>
					</div>
					<div class="flex shrink-0 items-center gap-4">
						<div class="flex w-14 justify-center">
							<Switch
								checked={!!project.todayLockExempt}
								disabled={busyKeys.has(`${project.id}:todayLockExempt`)}
								onCheckedChange={(v) => void toggleExempt(project, 'todayLockExempt', v)}
								aria-label={$t('settings.restrictions.todayExemptAria', {
									values: { project: project.title }
								})}
							/>
						</div>
						<div class="flex w-14 justify-center">
							<Switch
								checked={!!project.weekLockExempt}
								disabled={busyKeys.has(`${project.id}:weekLockExempt`)}
								onCheckedChange={(v) => void toggleExempt(project, 'weekLockExempt', v)}
								aria-label={$t('settings.restrictions.weekExemptAria', {
									values: { project: project.title }
								})}
							/>
						</div>
					</div>
				</div>
			{/each}
		</div>
	{/if}
</section>
