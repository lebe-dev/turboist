<script lang="ts">
	import { untrack } from 'svelte';
	import { positionDayPartDropBar, type DragPoint } from '$lib/utils/dayPartDropPosition';
	import type { DayPart } from '$lib/api/types';
	import type { DayPartDrag } from '$lib/hooks/useDayPartDrag.svelte';
	import type { DayPartGroupMeta } from '$lib/utils/viewGroup';
	import { iconFor } from './dayPartIcon';
	import { t } from '$lib/i18n';

	let { drag, parts }: { drag: DayPartDrag; parts: DayPartGroupMeta[] } = $props();
	let width = $state(0);
	let height = $state(0);
	let viewportWidth = $state(0);
	let viewportHeight = $state(0);
	let position = $state.raw<DragPoint | null>(null);

	$effect(() => {
		const pointer = drag.pointer;
		if (!pointer || !width || !height || !viewportWidth || !viewportHeight) return;
		position = positionDayPartDropBar(
			pointer,
			{ width, height },
			{ width: viewportWidth, height: viewportHeight },
			untrack(() => position)
		);
	});

	function trackPointer(event: DragEvent): void {
		drag.movePointer({ x: event.clientX, y: event.clientY });
	}

	function onDragOver(e: DragEvent, part: DayPart): void {
		if (drag.draggedId === null) return;
		e.stopPropagation();
		drag.over(part);
		if (part === drag.origin) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
	}

	function onDragLeave(e: DragEvent, part: DayPart): void {
		const related = e.relatedTarget as Node | null;
		if (related && (e.currentTarget as HTMLElement).contains(related)) return;
		if (drag.hover === part) drag.over(null);
	}

	function onDrop(e: DragEvent, part: DayPart): void {
		e.preventDefault();
		e.stopPropagation();
		drag.drop(part);
	}
</script>

<svelte:window
	bind:innerWidth={viewportWidth}
	bind:innerHeight={viewportHeight}
	ondragovercapture={trackPointer}
/>

<div
	bind:offsetWidth={width}
	bind:offsetHeight={height}
	style:left={position ? `${position.x}px` : undefined}
	style:top={position ? `${position.y}px` : undefined}
	class:invisible={!position}
	class="fixed z-50 w-[calc(100%-1rem)] max-w-sm rounded-xl border bg-popover p-2 shadow-lg"
	data-testid="day-part-drop-bar"
>
		<div class="px-2 pb-1.5 text-xs text-muted-foreground">{$t('page.today.dayPartDropHint')}</div>
		<div class="grid grid-cols-4 gap-1">
			{#each parts as meta (meta.part)}
				{@const Icon = iconFor(meta.part)}
				{@const landing = drag.landing === meta.part}
				<div
					class="flex flex-col items-center gap-1 rounded-lg px-1 py-2 text-center text-xs transition-colors"
					class:bg-accent={landing}
					class:text-foreground={landing}
					class:text-muted-foreground={!landing}
					class:opacity-45={drag.origin === meta.part}
					data-day-part-drop={meta.part}
					ondragover={(e) => onDragOver(e, meta.part)}
					ondragleave={(e) => onDragLeave(e, meta.part)}
					ondrop={(e) => onDrop(e, meta.part)}
					role="region"
					aria-label={meta.label}
				>
					<Icon class="size-5" />
					<span>{meta.label}</span>
				</div>
			{/each}
		</div>
</div>
