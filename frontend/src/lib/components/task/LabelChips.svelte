<script lang="ts">
	import type { Label } from '$lib/api/types';
	import XIcon from 'phosphor-svelte/lib/X';
	import { t } from '$lib/i18n';

	let {
		labels,
		onRemove
	}: {
		labels: Label[];
		/** When set, each chip gains a remove control; without it the chips stay static. */
		onRemove?: (label: Label) => void;
	} = $props();
</script>

{#if labels.length > 0}
	<div class="flex flex-wrap items-center gap-1">
		{#each labels as label (label.id)}
			<span
				class="group/chip inline-flex items-center rounded-full bg-accent/50 py-0.5 text-[11px] font-medium text-muted-foreground {onRemove
					? 'gap-0.5 pr-0.5 pl-2'
					: 'px-2'}"
			>
				{label.name}
				{#if onRemove}
					<button
						type="button"
						class="inline-flex size-3.5 shrink-0 items-center justify-center rounded-full opacity-0 transition-opacity group-hover/chip:opacity-100 hover:bg-foreground/15 hover:text-foreground focus:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
						aria-label={$t('task.removeLabel', { values: { name: label.name } })}
						title={$t('task.removeLabel', { values: { name: label.name } })}
						onclick={(e) => {
							e.preventDefault();
							e.stopPropagation();
							onRemove?.(label);
						}}
						onpointerdown={(e) => e.stopPropagation()}
						ontouchstart={(e) => e.stopPropagation()}
						ondragstart={(e) => {
							e.preventDefault();
							e.stopPropagation();
						}}
					>
						<XIcon class="size-2.5" weight="bold" />
					</button>
				{/if}
			</span>
		{/each}
	</div>
{/if}
