<script lang="ts">
	import LockSimpleIcon from 'phosphor-svelte/lib/LockSimple';
	import WarningIcon from 'phosphor-svelte/lib/Warning';
	import { toast } from 'svelte-sonner';
	import * as AlertDialog from '$lib/components/ui/alert-dialog';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { getApiClient } from '$lib/api/client';
	import { projects as projectsApi } from '$lib/api/endpoints/projects';
	import type { Project } from '$lib/api/types';
	import { configStore } from '$lib/stores/config.svelte';
	import { nowStore } from '$lib/stores/now.svelte';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { dayKeyInTz, shiftDayKey, weekRangeKeys } from '$lib/utils/format';
	import {
		formatProjectLockUntil,
		isProjectLocked,
		maxProjectLockDate,
		minProjectLockDate
	} from '$lib/utils/projectLock';
	import { describeError } from '$lib/utils/taskActions';
	import { locale, t } from '$lib/i18n';

	let {
		open = $bindable(false),
		project,
		onLocked
	}: {
		open?: boolean;
		project: Project;
		onLocked?: (updated: Project) => void;
	} = $props();

	let selectedDate = $state('');
	let busy = $state(false);

	const tz = $derived(configStore.value?.timezone ?? null);
	const now = $derived(nowStore.now);
	const todayKey = $derived(dayKeyInTz(now, tz));
	const alreadyLocked = $derived(isProjectLocked(project, now));
	const minDate = $derived(minProjectLockDate(project, now, tz));
	const maxDate = $derived(maxProjectLockDate(now, tz));
	const canExtend = $derived(minDate <= maxDate);

	const presets = $derived.by(() => {
		const endOfWeek = weekRangeKeys(now, tz).endKey;
		const in7Days = shiftDayKey(todayKey, 7);
		const in14Days = shiftDayKey(todayKey, 14);
		const items = [
			{ id: 'week', labelKey: 'project.lockDialog.presetEndOfWeek', date: endOfWeek },
			{ id: '7d', labelKey: 'project.lockDialog.preset7Days', date: in7Days },
			{ id: '14d', labelKey: 'project.lockDialog.preset14Days', date: in14Days },
			{ id: '1m', labelKey: 'project.lockDialog.preset1Month', date: maxDate }
		];
		return items.map((item) => ({
			...item,
			disabled: item.date < minDate || item.date > maxDate
		}));
	});

	const currentLockLabel = $derived(
		alreadyLocked ? formatProjectLockUntil(project.workLockedUntil, $locale, tz) : ''
	);

	const isValidSelection = $derived(
		canExtend && !!selectedDate && selectedDate >= minDate && selectedDate <= maxDate
	);

	$effect(() => {
		if (!open) return;
		if (!canExtend) {
			selectedDate = '';
			return;
		}
		const firstValid = presets.find((p) => !p.disabled);
		selectedDate = firstValid ? firstValid.date : minDate;
	});

	async function confirm(): Promise<void> {
		if (busy || !isValidSelection) return;
		busy = true;
		try {
			const res = await projectsApi.lock(getApiClient(), project.id, selectedDate);
			const updated: Project =
				res && typeof res === 'object' && 'id' in res
					? res
					: {
							...project,
							workLockedUntil:
								(res as { workLockedUntil?: string | null })?.workLockedUntil ??
								project.workLockedUntil
						};
			projectsStore.upsert(updated);
			onLocked?.(updated);
			const untilLabel =
				formatProjectLockUntil(updated.workLockedUntil, $locale, tz) || selectedDate;
			toast.success($t('project.lockDialog.lockedToast', { values: { until: untilLabel } }));
			open = false;
		} catch (err) {
			toast.error(describeError(err, $t('project.lockDialog.failedToast')));
		} finally {
			busy = false;
		}
	}
</script>

<AlertDialog.Root bind:open>
	<AlertDialog.Content class="max-w-md">
		<AlertDialog.Header>
			<AlertDialog.Title class="flex items-center gap-2">
				<LockSimpleIcon class="size-4 shrink-0 text-amber-600 dark:text-amber-400" weight="fill" />
				{alreadyLocked ? $t('project.lockDialog.extendTitle') : $t('project.lockDialog.title')}
			</AlertDialog.Title>
			<AlertDialog.Description>
				{$t('project.lockDialog.description')}
			</AlertDialog.Description>
		</AlertDialog.Header>

		<div class="flex flex-col gap-4 py-1">
			{#if alreadyLocked}
				<p class="text-xs font-medium text-muted-foreground" data-testid="project-lock-current">
					{$t('project.lockDialog.currentLockNotice', { values: { until: currentLockLabel } })}
				</p>
			{/if}

			<div
				class="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200"
				role="note"
				data-testid="project-lock-warning"
			>
				<WarningIcon class="mt-0.5 size-4 shrink-0" weight="fill" />
				<span>{$t('project.lockDialog.irreversibleWarning')}</span>
			</div>

			{#if !canExtend}
				<p class="text-xs text-muted-foreground" data-testid="project-lock-max-reached">
					{$t('project.lockDialog.cannotExtendFurther')}
				</p>
			{:else}
				<div class="flex flex-col gap-2">
					<span class="text-xs font-medium text-muted-foreground">
						{$t('project.lockDialog.presetsLabel')}
					</span>
					<div class="flex flex-wrap gap-1.5">
						{#each presets as preset (preset.id)}
							<Button
								type="button"
								size="sm"
								variant={selectedDate === preset.date ? 'default' : 'outline'}
								disabled={preset.disabled || busy}
								onclick={() => (selectedDate = preset.date)}
								data-testid={`project-lock-preset-${preset.id}`}
							>
								{$t(preset.labelKey)}
							</Button>
						{/each}
					</div>
				</div>

				<div class="flex flex-col gap-1.5">
					<Label for="project-lock-until">{$t('project.lockDialog.unlockDateLabel')}</Label>
					<Input
						id="project-lock-until"
						type="date"
						bind:value={selectedDate}
						min={minDate}
						max={maxDate}
						disabled={busy}
						data-testid="project-lock-date-input"
					/>
					<p class="text-xs text-muted-foreground">
						{$t('project.lockDialog.unlockDateHint', { values: { max: maxDate } })}
					</p>
				</div>
			{/if}
		</div>

		<AlertDialog.Footer>
			<div class="flex flex-col-reverse gap-2 sm:flex-row">
				<AlertDialog.Cancel disabled={busy}>{$t('common.cancel')}</AlertDialog.Cancel>
				<Button
					onclick={confirm}
					disabled={busy || !isValidSelection}
					data-testid="project-lock-confirm"
				>
					{busy
						? $t('project.lockDialog.locking')
						: alreadyLocked
							? $t('project.lockDialog.confirmExtend')
							: $t('project.lockDialog.confirm')}
				</Button>
			</div>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
