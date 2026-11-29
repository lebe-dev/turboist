<script lang="ts">
	import { onMount } from 'svelte';
	import CheckIcon from 'phosphor-svelte/lib/Check';
	import MagnifyingGlassIcon from 'phosphor-svelte/lib/MagnifyingGlass';
	import XIcon from 'phosphor-svelte/lib/X';
	import {
		filterDestinationGroups,
		type DestinationGroup,
		type DestinationItem
	} from '$lib/desktop/panelDestinations';
	import { t } from '$lib/i18n';

	let {
		groups,
		selected,
		onselect,
		onclose
	}: {
		groups: DestinationGroup[];
		selected: string;
		onselect: (value: string) => void;
		onclose: () => void;
	} = $props();

	let query = $state('');
	let active = $state(0);
	let searchEl = $state<HTMLInputElement | null>(null);
	let listEl = $state<HTMLElement | null>(null);
	const shown = $derived(filterDestinationGroups(groups, query));
	const items = $derived(shown.flatMap((group) => group.items));
	// Values are unique across groups, so one map gives every row its position.
	const indexByValue = $derived(new Map(items.map((item, index) => [item.value, index])));

	// The picker mounts on open, so this is the focus the user asked for: the
	// caret lands in the search field, never in the list.
	onMount(() => {
		const current = items.findIndex((item) => item.value === selected);
		active = current === -1 ? 0 : current;
		searchEl?.focus();
		scrollActiveIntoView();
	});

	function scrollActiveIntoView(): void {
		queueMicrotask(() => {
			listEl
				?.querySelector<HTMLElement>(`[data-row="${active}"]`)
				?.scrollIntoView?.({ block: 'nearest' });
		});
	}

	function move(step: number): void {
		if (!items.length) return;
		active = (active + step + items.length) % items.length;
		scrollActiveIntoView();
	}

	function onKeydown(event: KeyboardEvent): void {
		if (event.isComposing) return;
		if (event.key === 'Escape') {
			// Escape closes the picker only. Stopping here keeps the panel's own
			// Escape (hide) from firing on the same press.
			event.preventDefault();
			event.stopPropagation();
			onclose();
			return;
		}
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			move(1);
			return;
		}
		if (event.key === 'ArrowUp') {
			event.preventDefault();
			move(-1);
			return;
		}
		if (event.key === 'Enter') {
			event.preventDefault();
			const item = items[active];
			if (item) onselect(item.value);
		}
	}

	function onInput(): void {
		active = 0;
		scrollActiveIntoView();
	}

	function clear(): void {
		query = '';
		onInput();
		searchEl?.focus();
	}
</script>

{#snippet row(item: DestinationItem)}
	{@const index = indexByValue.get(item.value) ?? 0}
	<button
		type="button"
		id={`quick-add-destination-${index}`}
		data-row={index}
		role="option"
		aria-selected={index === active}
		onclick={() => onselect(item.value)}
		onpointermove={() => (active = index)}
		class="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-xs transition-colors {index ===
		active
			? 'bg-accent text-accent-foreground'
			: 'hover:bg-accent/60'}"
	>
		<span class="min-w-0 flex-1 truncate">{item.title}</span>
		{#if item.value === selected}
			<CheckIcon class="size-3.5 shrink-0 opacity-70" />
		{/if}
	</button>
{/snippet}

<div class="flex h-full min-h-0 flex-col">
	<div class="flex shrink-0 items-center gap-2 border-b border-border px-4 py-2">
		<MagnifyingGlassIcon class="size-3.5 shrink-0 text-muted-foreground" />
		<input
			bind:this={searchEl}
			bind:value={query}
			onkeydown={onKeydown}
			oninput={onInput}
			type="text"
			role="combobox"
			aria-label={$t('quickAddPanel.searchDestinations')}
			aria-expanded="true"
			aria-controls="quick-add-panel-destinations"
			aria-activedescendant={items.length ? `quick-add-destination-${active}` : undefined}
			aria-autocomplete="list"
			autocomplete="off"
			spellcheck="false"
			placeholder={$t('quickAddPanel.searchDestinations')}
			class="h-6 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
			data-testid="quick-add-panel-destination-search"
		/>
		{#if query}
			<button
				type="button"
				onclick={clear}
				aria-label={$t('quickAddPanel.clearSearch')}
				class="inline-flex size-5 shrink-0 items-center justify-center rounded-full bg-muted-foreground/30 text-background transition-colors hover:bg-muted-foreground/50"
			>
				<XIcon class="size-3" weight="bold" />
			</button>
		{:else}
			<button
				type="button"
				onclick={onclose}
				aria-label={$t('quickAddPanel.close')}
				class="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground/70 transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
			>
				<XIcon class="size-3.5" weight="bold" />
			</button>
		{/if}
	</div>

	<div
		bind:this={listEl}
		id="quick-add-panel-destinations"
		role="listbox"
		aria-label={$t('quickAddPanel.destination')}
		class="min-h-0 flex-1 overflow-y-auto p-1.5 [overflow-anchor:none]"
	>
		{#each shown as group (group.id)}
			{#if group.label}
				<div role="group" aria-label={group.label}>
					<div
						class="px-2 pt-1.5 pb-0.5 text-[11px] font-medium tracking-wide text-muted-foreground uppercase"
					>
						{group.label}
					</div>
					{#each group.items as item (item.value)}
						{@render row(item)}
					{/each}
				</div>
			{:else}
				{#each group.items as item (item.value)}
					{@render row(item)}
				{/each}
			{/if}
		{/each}
		{#if items.length === 0}
			<div class="px-2 py-6 text-center text-xs text-muted-foreground">
				{$t('quickAddPanel.noMatches')}
			</div>
		{/if}
	</div>
</div>
