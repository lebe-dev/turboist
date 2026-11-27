<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { t } from '$lib/i18n';
	import { tauriQuickAddIpc, type ShortcutsStatus } from '$lib/native/quickAddIpc';

	const actions = ['open', 'openWithPaste'] as const;
	const id = $props.id();

	let status = $state<ShortcutsStatus>();
	let draft = $state({ open: '', openWithPaste: '' });
	let loading = $state(true);
	let saving = $state(false);
	let saved = $state(false);
	let failure = $state<string>();

	const canSave = $derived.by(() => {
		const current = status;
		if (!current || saving || !actions.every((action) => draft[action].trim())) return false;
		return (
			!!current.loadError ||
			actions.some(
				(action) =>
					!current[action].registered || draft[action].trim() !== current[action].accelerator
			)
		);
	});

	function updateStatus(next: ShortcutsStatus) {
		status = next;
		for (const action of actions) draft[action] = next[action].accelerator;
	}

	async function load() {
		loading = true;
		failure = undefined;
		try {
			updateStatus(await tauriQuickAddIpc.shortcutsStatus());
		} catch (error) {
			failure = String(error);
		} finally {
			loading = false;
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!canSave) return;
		saving = true;
		saved = false;
		failure = undefined;
		try {
			const next = await tauriQuickAddIpc.setShortcuts(
				draft.open.trim(),
				draft.openWithPaste.trim()
			);
			updateStatus(next);
			saved = actions.every((action) => next[action].registered);
		} catch (error) {
			failure = String(error);
		} finally {
			saving = false;
		}
	}

	function onEdit() {
		failure = undefined;
		saved = false;
	}

	onMount(() => {
		void load();
	});
</script>

<section class="flex flex-col gap-4 rounded-lg border border-border bg-card p-5 shadow-sm">
	<div class="flex flex-col gap-0.5">
		<h2 class="text-sm font-semibold">{$t('settings.shortcuts.heading')}</h2>
		<p class="text-xs text-muted-foreground">{$t('settings.shortcuts.description')}</p>
	</div>

	{#if loading}
		<p role="status" class="text-xs text-muted-foreground">{$t('app.loading')}</p>
	{:else if status}
		{#if status.loadError}
			<p role="alert" class="text-xs break-words text-destructive">
				{$t('settings.shortcuts.configFailed')}
				{status.loadError}
			</p>
		{/if}
		<form class="flex flex-col gap-3" onsubmit={save}>
			<p id={`${id}-hint`} class="text-xs text-muted-foreground">
				{$t('settings.shortcuts.hint', { values: { example: 'Command+Shift+K' } })}
			</p>
			{#each actions as action (action)}
				{@const current = status[action]}
				{@const unchanged = draft[action].trim() === current.accelerator}
				<div class="flex flex-col gap-1.5">
					<label for={`${id}-${action}`} class="text-xs font-medium">
						{$t(`settings.shortcuts.${action}`)}
					</label>
					<Input
						id={`${id}-${action}`}
						class="max-w-md font-mono"
						type="text"
						autocomplete="off"
						spellcheck={false}
						aria-describedby={unchanged ? `${id}-hint ${id}-${action}-status` : `${id}-hint`}
						bind:value={draft[action]}
						oninput={onEdit}
						disabled={saving}
					/>
					{#if unchanged}
						<p
							id={`${id}-${action}-status`}
							role="status"
							class={current.registered
								? 'text-xs text-muted-foreground'
								: 'text-xs break-words text-destructive'}
						>
							{#if current.registered}
								{$t('settings.shortcuts.active')}
							{:else}
								{$t('settings.shortcuts.inactive')}
								{#if current.error}<span>{current.error}</span>{/if}
							{/if}
						</p>
					{/if}
				</div>
			{/each}
			{#if failure}
				<p role="alert" class="text-xs break-words text-destructive">
					{$t('settings.shortcuts.saveFailed')}
					{failure}
				</p>
			{/if}
			<div class="flex flex-wrap items-center justify-end gap-3">
				{#if saved}
					<p role="status" class="text-xs text-muted-foreground">
						{$t('settings.shortcuts.saved')}
					</p>
				{/if}
				<Button type="submit" size="sm" disabled={!canSave}>
					{$t(saving ? 'common.saving' : 'common.save')}
				</Button>
			</div>
		</form>
	{:else}
		<p role="alert" class="text-xs break-words text-destructive">
			{$t('settings.shortcuts.loadFailed')}
			{failure}
		</p>
		<Button type="button" size="sm" variant="outline" class="self-start" onclick={load}>
			{$t('app.retry')}
		</Button>
	{/if}
</section>
