<script lang="ts">
	import { onDestroy } from 'svelte';
	import { t } from '$lib/i18n';

	let zone: HTMLDivElement;
	let frame: number | null = null;

	function stop(): void {
		if (frame !== null) cancelAnimationFrame(frame);
		frame = null;
	}

	function scroll(): void {
		const container = zone.closest('main');
		if (!(container instanceof HTMLElement)) {
			stop();
			return;
		}
		container.scrollBy({ top: 12 });
		frame = requestAnimationFrame(scroll);
	}

	function start(): void {
		if (frame === null) frame = requestAnimationFrame(scroll);
	}

	function onDragOver(event: DragEvent): void {
		event.preventDefault();
		event.stopPropagation();
		if (event.dataTransfer) event.dataTransfer.dropEffect = 'move';
		start();
	}

	function onDragLeave(event: DragEvent): void {
		const related = event.relatedTarget as Node | null;
		if (related && zone.contains(related)) return;
		stop();
	}

	function onDrop(event: DragEvent): void {
		event.preventDefault();
		event.stopPropagation();
		stop();
	}

	onDestroy(stop);
</script>

<svelte:window onpointerup={stop} onpointercancel={stop} ondragend={stop} />

<div
	bind:this={zone}
	data-task-scroll-down="true"
	role="status"
	class="fixed bottom-4 left-1/2 z-50 flex h-14 w-[min(28rem,calc(100vw-2rem))] -translate-x-1/2 items-center justify-center rounded-xl border border-dashed border-primary/60 bg-background/95 px-4 text-center text-sm text-muted-foreground shadow-lg backdrop-blur"
	ondragenter={onDragOver}
	ondragover={onDragOver}
	ondragleave={onDragLeave}
	ondrop={onDrop}
	onpointerenter={start}
	onpointermove={start}
	onpointerleave={stop}
>
	{$t('page.project.dragScrollDownHint')}
</div>
