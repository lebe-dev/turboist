<script lang="ts">
	import type { ProjectSection, Task } from '$lib/api/types';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import CompletedTasksGroup from './CompletedTasksGroup.svelte';
	import { Button } from '$lib/components/ui/button';
	import { splitByRootCompletion } from '$lib/utils/taskTree';
	import type { ListMutator } from '$lib/utils/taskActions';
	import {
		clearSectionDrag,
		hasDragKind,
		isUpperHalf,
		readDraggedSection,
		readDraggedTask,
		setSectionDrag
	} from '$lib/utils/dnd';
	import CaretDownIcon from 'phosphor-svelte/lib/CaretDown';
	import CaretRightIcon from 'phosphor-svelte/lib/CaretRight';
	import DotsSixVerticalIcon from 'phosphor-svelte/lib/DotsSixVertical';
	import PencilIcon from 'phosphor-svelte/lib/Pencil';
	import TrashIcon from 'phosphor-svelte/lib/Trash';
	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import { t } from '$lib/i18n';
	import { isDesktopPlatform } from '$lib/native/platform';

	let {
		section,
		tasks,
		mutator,
		belongs,
		onToggle,
		collapseCompletedChildren = false,
		collapsibleSubtasks = false,
		onRename,
		onRemove,
		onAddTask,
		onSectionDrop,
		onTaskDrop,
		onReparent,
		taskDraggable = true
	}: {
		section: ProjectSection;
		tasks: Task[];
		mutator?: ListMutator;
		belongs?: (task: Task) => boolean;
		onToggle?: (task: Task) => void;
		collapseCompletedChildren?: boolean;
		collapsibleSubtasks?: boolean;
		onRename?: (section: ProjectSection) => void;
		onRemove?: (section: ProjectSection) => void;
		onAddTask?: (section: ProjectSection) => void;
		onSectionDrop?: (draggedId: number, targetId: number, before: boolean) => void;
		onTaskDrop?: (taskId: number, targetSectionId: number) => void;
		onReparent?: (draggedId: number, targetId: number) => void;
		taskDraggable?: boolean;
	} = $props();

	let open = $state(true);
	const split = $derived(splitByRootCompletion(tasks));
	let dragIndicator = $state<'none' | 'top' | 'bottom' | 'task'>('none');
	let sectionEl = $state<HTMLElement | null>(null);
	let dragging = $state(false);

	function onHeaderDragStart(e: DragEvent) {
		setSectionDrag(e, section.id);
		dragging = true;
	}

	function onHeaderDragEnd() {
		clearSectionDrag();
		dragging = false;
		dragIndicator = 'none';
	}

	// Desktop shell: WKWebView swallows the HTML5 drag events, so the header
	// is moved with pointer events instead.
	const desktop = isDesktopPlatform();
	const POINTER_DRAG_THRESHOLD = 5;
	let pointerId: number | null = null;
	let pointerStartX = 0;
	let pointerStartY = 0;
	let pointerDragging = false;
	let pointerTarget: HTMLElement | null = null;
	let suppressClickTimer: ReturnType<typeof setTimeout> | null = null;

	function onHeaderPointerDown(e: PointerEvent) {
		if (e.button !== 0 || e.pointerType === 'touch' || pointerId !== null) return;
		pointerId = e.pointerId;
		pointerStartX = e.clientX;
		pointerStartY = e.clientY;
		pointerDragging = false;
		window.addEventListener('pointermove', onHeaderPointerMove, { passive: false });
		window.addEventListener('pointerup', onHeaderPointerUp);
		window.addEventListener('pointercancel', onHeaderPointerCancel);
	}

	function onHeaderPointerMove(e: PointerEvent) {
		if (e.pointerId !== pointerId) return;
		if (!pointerDragging) {
			const dx = e.clientX - pointerStartX;
			const dy = e.clientY - pointerStartY;
			if (Math.sqrt(dx * dx + dy * dy) < POINTER_DRAG_THRESHOLD) return;
			pointerDragging = true;
		}
		e.preventDefault();
		const target = document
			.elementFromPoint(e.clientX, e.clientY)
			?.closest('[data-section-id]') as HTMLElement | null;
		const next = target && target !== sectionEl ? target : null;
		if (next !== pointerTarget) {
			pointerTarget?.classList.remove('touch-drag-over');
			pointerTarget = next;
			pointerTarget?.classList.add('touch-drag-over');
		}
	}

	function onHeaderPointerUp(e: PointerEvent) {
		if (e.pointerId !== pointerId) return;
		const moved = pointerDragging;
		pointerCleanup();
		if (!moved) return;
		suppressNextClick();
		const target = document
			.elementFromPoint(e.clientX, e.clientY)
			?.closest('[data-section-id]');
		if (!target) return;
		const targetId = Number(target.getAttribute('data-section-id'));
		if (!Number.isFinite(targetId) || targetId === section.id) return;
		const rect = target.getBoundingClientRect();
		onSectionDrop?.(section.id, targetId, e.clientY < rect.top + rect.height / 2);
	}

	function onHeaderPointerCancel(e: PointerEvent) {
		if (e.pointerId !== pointerId) return;
		pointerCleanup();
	}

	function pointerCleanup() {
		pointerId = null;
		pointerDragging = false;
		pointerTarget?.classList.remove('touch-drag-over');
		pointerTarget = null;
		window.removeEventListener('pointermove', onHeaderPointerMove);
		window.removeEventListener('pointerup', onHeaderPointerUp);
		window.removeEventListener('pointercancel', onHeaderPointerCancel);
	}

	function suppressNextClick() {
		const handler = (ev: MouseEvent) => {
			ev.preventDefault();
			ev.stopPropagation();
		};
		window.addEventListener('click', handler, { capture: true, once: true });
		if (suppressClickTimer !== null) clearTimeout(suppressClickTimer);
		suppressClickTimer = setTimeout(() => {
			window.removeEventListener('click', handler, true);
			suppressClickTimer = null;
		}, 350);
	}

	function onDragOver(e: DragEvent) {
		if (dragging) return;
		const isSection = hasDragKind(e, 'section');
		const isTask = hasDragKind(e, 'task');
		if (!isSection && !isTask) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
		if (isSection && sectionEl) {
			const rect = sectionEl.getBoundingClientRect();
			dragIndicator = isUpperHalf(e, rect) ? 'top' : 'bottom';
		} else if (isTask) {
			dragIndicator = 'task';
		}
	}

	function onDragLeave(e: DragEvent) {
		if (!sectionEl) return;
		const related = e.relatedTarget as Node | null;
		if (related && sectionEl.contains(related)) return;
		dragIndicator = 'none';
	}

	function onDrop(e: DragEvent) {
		const sectionId = readDraggedSection(e);
		if (sectionId !== null) {
			e.preventDefault();
			if (sectionId !== section.id && sectionEl) {
				const before = isUpperHalf(e, sectionEl.getBoundingClientRect());
				onSectionDrop?.(sectionId, section.id, before);
			}
			dragIndicator = 'none';
			return;
		}
		const taskId = readDraggedTask(e);
		if (taskId !== null) {
			e.preventDefault();
			onTaskDrop?.(taskId, section.id);
			dragIndicator = 'none';
		}
	}
</script>

<section
	bind:this={sectionEl}
	data-section-id={section.id}
	class={[
		'relative rounded-md border border-border/60 odd:bg-muted/20',
		dragIndicator === 'task' && 'bg-accent/40'
	]}
	ondragover={onDragOver}
	ondragleave={onDragLeave}
	ondrop={onDrop}
	aria-label={section.title}
>
	{#if dragIndicator === 'top'}
		<div class="pointer-events-none absolute inset-x-0 top-0 h-0.5 bg-primary"></div>
	{:else if dragIndicator === 'bottom'}
		<div class="pointer-events-none absolute inset-x-0 bottom-0 h-0.5 bg-primary"></div>
	{/if}
	<header
		class="flex items-center justify-between gap-2 px-3 py-2"
		draggable={!desktop}
		ondragstart={onHeaderDragStart}
		ondragend={onHeaderDragEnd}
		onpointerdown={desktop ? onHeaderPointerDown : undefined}
		role="group"
		aria-roledescription="Draggable section"
	>
		<button
			type="button"
			class="flex flex-1 items-center gap-2 text-left text-base font-semibold hover:text-foreground"
			onclick={() => (open = !open)}
			aria-expanded={open}
		>
			<DotsSixVerticalIcon class="size-3.5 text-muted-foreground/60 cursor-grab" />
			{#if open}
				<CaretDownIcon class="size-3 text-muted-foreground" />
			{:else}
				<CaretRightIcon class="size-3 text-muted-foreground" />
			{/if}
			<span class="truncate">{section.title}</span>
			<span class="text-xs text-muted-foreground">{tasks.length}</span>
		</button>
		<div class="flex items-center gap-1">
			{#if onAddTask}
				<Button
					variant="ghost"
					size="icon"
					class="size-7"
					onclick={() => onAddTask?.(section)}
					aria-label={$t('section.addTaskAriaLabel')}
				>
					<PlusIcon class="size-3.5" />
				</Button>
			{/if}
			{#if onRename}
				<Button
					variant="ghost"
					size="icon"
					class="size-7"
					onclick={() => onRename?.(section)}
					aria-label={$t('section.renameAriaLabel')}
				>
					<PencilIcon class="size-3.5" />
				</Button>
			{/if}
			{#if onRemove}
				<Button
					variant="ghost"
					size="icon"
					class="size-7"
					onclick={() => onRemove?.(section)}
					aria-label={$t('section.deleteAriaLabel')}
				>
					<TrashIcon class="size-3.5" />
				</Button>
			{/if}
		</div>
	</header>
	{#if open}
		{#if tasks.length === 0}
			<div class="px-6 py-2 text-xs text-muted-foreground">{$t('section.noTasks')}</div>
		{:else}
			{#if split.open.length > 0}
				<TaskTree
					tasks={split.open}
					showProject={false}
					draggable={taskDraggable}
					{collapseCompletedChildren}
					{collapsibleSubtasks}
					{mutator}
					{belongs}
					{onToggle}
					{onReparent}
				/>
			{/if}
			{#if split.done.length > 0}
				<CompletedTasksGroup
					tasks={split.done}
					draggable={taskDraggable}
					{mutator}
					{belongs}
					{onToggle}
				/>
			{/if}
		{/if}
	{/if}
</section>
