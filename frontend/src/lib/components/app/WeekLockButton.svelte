<script lang="ts">
	import LockSimpleIcon from 'phosphor-svelte/lib/LockSimple';
	import LockSimpleOpenIcon from 'phosphor-svelte/lib/LockSimpleOpen';
	import { toast } from 'svelte-sonner';
	import * as Tooltip from '$lib/components/ui/tooltip';
	import { Button } from '$lib/components/ui/button';
	import ConfirmDestructiveDialog from '$lib/components/dialog/ConfirmDestructiveDialog.svelte';
	import { weekLockStore } from '$lib/stores/weekLock.svelte';
	import { nowStore } from '$lib/stores/now.svelte';
	import { describeError } from '$lib/utils/taskActions';
	import { t } from '$lib/i18n';

	// The weekly lock control. Off, it offers to lock the week after a
	// confirmation; on, it only explains itself - the lock cannot be lifted
	// early, it runs out at Monday 00:00.

	let confirmOpen = $state(false);

	const active = $derived(weekLockStore.isActive(nowStore.now));
	const tooltip = $derived(
		active ? $t('page.week.lock.activeTooltip') : $t('page.week.lock.tooltip')
	);

	function handleClick(): void {
		if (active) {
			toast.info($t('page.week.lock.activeTooltip'));
			return;
		}
		confirmOpen = true;
	}

	async function lock(): Promise<void> {
		try {
			await weekLockStore.lock();
			toast.success($t('page.week.lock.locked'));
		} catch (err) {
			toast.error(describeError(err, $t('page.week.lock.failed')));
		}
	}
</script>

<Tooltip.Provider delayDuration={200}>
	<Tooltip.Root>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<Button
					{...props}
					variant="ghost"
					size="icon-sm"
					class={active ? 'shrink-0 text-primary' : 'shrink-0 text-muted-foreground'}
					onclick={handleClick}
					aria-label={active ? $t('page.week.lock.activeTooltip') : $t('page.week.lock.button')}
					aria-pressed={active}
					data-testid="week-lock"
				>
					{#if active}
						<LockSimpleIcon class="size-4" weight="fill" />
					{:else}
						<LockSimpleOpenIcon class="size-4" />
					{/if}
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="bottom" class="max-w-64 text-center">{tooltip}</Tooltip.Content>
	</Tooltip.Root>
</Tooltip.Provider>

<ConfirmDestructiveDialog
	bind:open={confirmOpen}
	variant="default"
	title={$t('page.week.lock.confirmTitle')}
	description={$t('page.week.lock.confirmDescription')}
	confirmLabel={$t('page.week.lock.confirm')}
	busyLabel={$t('page.week.lock.locking')}
	onConfirm={lock}
/>
