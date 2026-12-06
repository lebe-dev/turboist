<script lang="ts">
	import { onDestroy } from 'svelte';
	import ArrowDownIcon from 'phosphor-svelte/lib/ArrowDown';
	import ArrowUpIcon from 'phosphor-svelte/lib/ArrowUp';
	import { t } from '$lib/i18n';

	let { direction = 'down' }: { direction?: 'up' | 'down' } = $props();

	let zone: HTMLDivElement;
	let frame: number | null = null;

	const hint = $derived(
		direction === 'up' ? $t('page.project.dragScrollUpHint') : $t('page.project.dragScrollDownHint')
	);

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
		container.scrollBy({ top: direction === 'up' ? -12 : 12 });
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
	data-task-scroll={direction}
	role="status"
	class={[
		'fixed left-1/2 z-50 flex h-14 w-[min(28rem,calc(100vw-2rem))] -translate-x-1/2 items-center justify-center gap-2 rounded-xl border border-dashed border-primary/60 bg-background/95 px-4 text-center text-sm text-muted-foreground shadow-lg backdrop-blur',
		// The up target sits just under the topbar instead of under it.
		direction === 'up' ? 'top-[calc(env(safe-area-inset-top)+4rem)]' : 'bottom-4'
	]}
	ondragenter={onDragOver}
	ondragover={onDragOver}
	ondragleave={onDragLeave}
	ondrop={onDrop}
	onpointerenter={start}
	onpointermove={start}
	onpointerleave={stop}
>
	{#if direction === 'up'}
		<ArrowUpIcon class="size-3.5 shrink-0" weight="bold" />
	{:else}
		<ArrowDownIcon class="size-3.5 shrink-0" weight="bold" />
	{/if}
	{hint}
</div>
