<script lang="ts">
	import { onMount, setContext, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import FolderIcon from 'phosphor-svelte/lib/Folder';
	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import { getApiClient } from '$lib/api/client';
	import { ApiError } from '$lib/api/errors';
	import { projects as projectsApi } from '$lib/api/endpoints/projects';
	import { sections as sectionsApi } from '$lib/api/endpoints/sections';
	import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
	import QuickAddDialog from '$lib/components/task/QuickAddDialog.svelte';
	import type { TaskInput } from '$lib/api/types';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { recentProjectsStore } from '$lib/stores/recentProjects.svelte';
	import { recentItemsStore } from '$lib/stores/recentItems.svelte';
	import type { Project, ProjectSection, Task, TroikiCategory } from '$lib/api/types';
	import ProjectHeader from '$lib/components/project/ProjectHeader.svelte';
	import SectionList from '$lib/components/project/SectionList.svelte';
	import CompletedTasksGroup from '$lib/components/project/CompletedTasksGroup.svelte';
	import TaskTree from '$lib/components/task/TaskTree.svelte';
	import { splitByRootCompletion } from '$lib/utils/taskTree';
	import { compareTaskOrder } from '$lib/utils/priority';
	import ViewContent from '$lib/components/view/ViewContent.svelte';
	import ConfirmDestructiveDialog from '$lib/components/dialog/ConfirmDestructiveDialog.svelte';
	import ProjectDialog from '$lib/components/dialog/ProjectDialog.svelte';
	import ProjectLockDialog from '$lib/components/dialog/ProjectLockDialog.svelte';
	import SectionDialog from '$lib/components/dialog/SectionDialog.svelte';
	import { toggleComplete, describeError, type ListMutator } from '$lib/utils/taskActions';
	import { t } from '$lib/i18n';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { hasDragKind, readDraggedTask, setTouchTaskDragListener } from '$lib/utils/dnd';
	import { useListMutator } from '$lib/hooks/useListMutator.svelte';
	import { usePageLoad } from '$lib/hooks/usePageLoad.svelte';
	import { useInvalidation } from '$lib/hooks/useInvalidation.svelte';
	import { reconcileByVersion } from '$lib/utils/reconcile';
	import { SUBTASK_COLLAPSE_KEY } from '$lib/context/subtaskCollapse';
	import { readCollapsedIds, persistCollapsedIds } from '$lib/utils/subtaskCollapse';
	import { PROJECT_SECTIONS_KEY } from '$lib/context/projectSections';
	import { SvelteSet } from 'svelte/reactivity';



	import DependencyDragTooltip from '$lib/components/task/DependencyDragTooltip.svelte';
	import TaskDetachDropZone from '$lib/components/task/TaskDetachDropZone.svelte';
	import TaskDragScrollZone from '$lib/components/task/TaskDragScrollZone.svelte';
	import { useDependencyDrag, refusalsFromCheck } from '$lib/hooks/useDependencyDrag.svelte';
	import { DEPENDENCY_DRAG_KEY } from '$lib/context/dependencyDrag';
	import { stripMarkdownSyntax } from '$lib/utils/markdown';

	const projectId = $derived(Number(page.params.id));
	const belongs = (t: Task) => t.projectId === projectId;

	let project = $state<Project | null>(null);
	let notFound = $state(false);
	let sectionList = $state<ProjectSection[]>([]);
	let confirmDeleteOpen = $state(false);
	let confirmCompleteOpen = $state(false);
	let confirmSectionOpen = $state(false);
	let pendingSectionDelete = $state<ProjectSection | null>(null);
	let editProjectOpen = $state(false);
	let lockProjectOpen = $state(false);
	let sectionDialogOpen = $state(false);
	let editingSection = $state<ProjectSection | null>(null);
	let sectionQuickAddOpen = $state(false);
	let sectionQuickAddTarget = $state<ProjectSection | null>(null);
	let rootQuickAddOpen = $state(false);
	let bugQuickAddOpen = $state(false);

	function onCreateBug(): void {
		if (settingsStore.bugLabelIds.length === 0) {
			toast.error($t('project.bugLabelsNotConfigured'));
			return;
		}
		bugQuickAddOpen = true;
	}

	const taskList = useListMutator<Task>();
	const mutator: ListMutator = {
		...taskList.mutator,
		replace(updated) {
			const previous = taskList.items.find((t) => t.id === updated.id);
			taskList.mutator.replace(updated);
			// Completion or cancellation can release blockers on other project tasks.
			if (previous && previous.status !== updated.status) void loader.revalidate();
		},
		remove(id) {
			taskList.mutator.remove(id);
			void loader.revalidate();
		},
		removeSubtree(id) {
			taskList.mutator.removeSubtree(id);
			void loader.revalidate();
		}
	};

	const dependencyDrag = useDependencyDrag({
		tasks: () => taskList.items,
		check: async (draggedId, candidateIds) =>
			refusalsFromCheck(
				(await tasksApi.blockerCheck(getApiClient(), draggedId, candidateIds)).refused
			),
		onDependency: (draggedId, targetId) => void addDependency(draggedId, targetId),
		onNest: (draggedId, targetId) => void reparentTask(draggedId, targetId)
	});
	setContext(DEPENDENCY_DRAG_KEY, dependencyDrag);
	$effect(() =>
		setTouchTaskDragListener({
			begin: (id) => {
				if (taskList.items.some((t) => t.id === id && t.status === 'open')) dependencyDrag.begin(id);
			},
			over: (id, mode, x, y) => dependencyDrag.over(id, mode, x, y),
			drop: (id, mode) => dependencyDrag.drop(id, mode),
			detach: (id) => void detachTask(id)
		})
	);

	async function addDependency(draggedId: number, targetId: number): Promise<void> {
		const client = getApiClient();
		const blockerTitle = stripMarkdownSyntax(
			taskList.items.find((t) => t.id === targetId)?.title ?? ''
		);
		let updated: Task;
		try {
			updated = await tasksApi.addRelation(client, draggedId, {
				targetTaskId: targetId,
				type: 'blocks',
				direction: 'incoming'
			});
		} catch (err) {
			toast.error(describeError(err, $t('page.task.dependencyDrag.failed')));
			return;
		}
		taskList.mutator.replace(updated);
		// The blocker's own relation counter changed too; the answer only carries the
		// dropped task, and this client's own SSE echo is suppressed.
		void loader.revalidate();
		const relationId = updated.relations?.find(
			(r) => r.type === 'blocks' && r.direction === 'incoming' && r.task.id === targetId
		)?.id;
		toast.success($t('page.task.dependencyDrag.added', { values: { title: blockerTitle } }), {
			action:
				relationId === undefined
					? undefined
					: { label: $t('view.undo'), onClick: () => void undoDependency(draggedId, relationId) }
		});
	}

	async function undoDependency(taskId: number, relationId: number): Promise<void> {
		try {
			taskList.mutator.replace(await tasksApi.removeRelation(getApiClient(), taskId, relationId));
			void loader.revalidate();
		} catch (err) {
			toast.error(describeError(err, $t('page.task.relationRemoveFailed')));
		}
	}

	// Writable derived: reloads the persisted collapsed set whenever the project
	// changes (the route component is reused across projects), while the toggles
	// below reassign it and the value holds until the next project switch.
	let collapsedIds = $derived<Set<number>>(new Set(readCollapsedIds(projectId)));
	const parentTaskIds = $derived(
		new Set(taskList.items.filter((t) => taskList.items.some((c) => c.parentId === t.id)).map((t) => t.id))
	);
	const allSubtasksCollapsed = $derived(
		parentTaskIds.size > 0 && [...parentTaskIds].every((id) => collapsedIds.has(id))
	);
	function toggleAllSubtasks(): void {
		collapsedIds = allSubtasksCollapsed ? new Set() : new Set(parentTaskIds);
		persistCollapsedIds(projectId, collapsedIds);
	}
	setContext(SUBTASK_COLLAPSE_KEY, {
		get ids() { return collapsedIds; },
		get allCollapsed() { return allSubtasksCollapsed; },
		toggle(id: number) {
			const next = collapsedIds.has(id)
				? new Set([...collapsedIds].filter((x) => x !== id))
				: new Set([...collapsedIds, id]);
			collapsedIds = next;
			persistCollapsedIds(projectId, next);
		}
	});

	setContext(PROJECT_SECTIONS_KEY, {
		get sections() { return sectionList; }
	});

	// Re-sort tasks after every mutation so newly created or edited items move
	// to the slot the backend would have placed them in. Subtasks stay anchored
	// to their parent — `buildTree` (used downstream) re-parents them by id, so
	// the flat order only affects root tasks.
	const sortedTasks = $derived([...taskList.items].sort(compareTaskOrder));
	const tasksWithoutSection = $derived(sortedTasks.filter((t) => t.sectionId === null));
	const tasksWithoutSectionSplit = $derived(splitByRootCompletion(tasksWithoutSection));
	const tasksBySection = $derived.by(() => {
		const map: Record<number, Task[]> = {};
		for (const t of sortedTasks) {
			if (t.sectionId !== null) {
				(map[t.sectionId] ??= []).push(t);
			}
		}
		return map;
	});

	const loader = usePageLoad(async (isValid) => {
		if (!Number.isFinite(projectId)) {
			project = null;
			notFound = false;
			sectionList = [];
			taskList.setFromServer([]);
			return;
		}
		// One round-trip for project + sections + tasks (subtasks flattened).
		const data = await projectsApi.bundle(getApiClient(), projectId);
		if (!isValid()) return;
		notFound = false;
		// Opening a project is the only "recently used" signal the pickers get.
		recentProjectsStore.visit(data.project.id);
		recentItemsStore.visit({
			kind: 'project',
			id: data.project.id,
			title: data.project.title,
			labels: data.project.labels.map((l) => l.name)
		});
		// Reconcile by version so background revalidations (SSE catch-up,
		// reconnect) reuse unchanged object references and don't re-render the
		// whole tree. Refetch on navigation shows a spinner (loading=true), so we
		// never flash stale data while the previous project's state lingers here.
		if (
			!project ||
			project.id !== data.project.id ||
			project.updatedAt !== data.project.updatedAt ||
			project.workLockedUntil !== data.project.workLockedUntil
		) {
			project = data.project;
		}
		sectionList = reconcileByVersion(sectionList, data.sections.items);
		// Blocker counts can change when a peer completes, without changing this
		// task's timestamp. Keep row identity only when these derived fields agree.
		const currentById = new Map(taskList.items.map((t) => [t.id, t]));
		taskList.setFromServer(data.tasks.items.map((next) => {
			const previous = currentById.get(next.id);
			return previous && previous.updatedAt === next.updatedAt &&
				previous.blockedByCount === next.blockedByCount &&
				previous.relationCount === next.relationCount
				? previous
				: next;
		}));
	}, {
		errorMessage: $t('page.project.errorLoading'),
		autoLoad: false,
		initialLoading: true,
		epoch: () => taskList.epoch,
		onError(err) {
			if (err instanceof ApiError && err.code === 'not_found') {
				notFound = true;
				recentItemsStore.forget('project', projectId);
			}
		}
	});

	const ACTION_SUCCESS: Record<string, string> = {
		uncomplete: 'page.project.actionUncomplete',
		cancel: 'page.project.actionCancel',
		archive: 'page.project.actionArchive',
		unarchive: 'page.project.actionUnarchive',
		pin: 'page.project.actionPin',
		unpin: 'page.project.actionUnpin'
	};

	async function completeProject() {
		if (!project) return;
		const openIds = taskList.items.filter((t) => t.status !== 'completed').map((t) => t.id);
		try {
			const client = getApiClient();
			if (openIds.length > 0) {
				await tasksApi.bulkComplete(client, openIds);
				const ts = await projectsApi.listTasks(client, project.id, { limit: 500 });
				taskList.items = ts.items;
			}
			const updated = await projectsApi.complete(client, project.id);
			project = updated;
			projectsStore.upsert(updated);
			toast.success($t('page.project.completed'));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedComplete')));
		}
	}

	async function action(name: 'uncomplete' | 'cancel' | 'archive' | 'unarchive' | 'pin' | 'unpin') {
		if (!project) return;
		try {
			const client = getApiClient();
			const updated = await projectsApi[name](client, project.id);
			project = updated;
			projectsStore.upsert(updated);
			toast.success($t(ACTION_SUCCESS[name]));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedAction', { values: { action: name } })));
		}
	}

	async function togglePrivate() {
		if (!project) return;
		try {
			const client = getApiClient();
			const updated = await projectsApi.update(client, project.id, { isPrivate: !project.isPrivate });
			project = updated;
			projectsStore.upsert(updated);
			toast.success($t('common.privacyUpdated'));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedUpdatePrivacy')));
		}
	}

	async function setTroiki(category: TroikiCategory | null) {
		if (!project) return;
		try {
			const client = getApiClient();
			const updated = await projectsApi.setTroikiCategory(client, project.id, category);
			project = updated;
			projectsStore.upsert(updated);
			if (category) {
				const ts = await projectsApi.listTasks(client, project.id, { limit: 500 });
				taskList.items = ts.items;
			}
			toast.success(
				category
					? $t('page.project.assignedToTroiki', { values: { category: $t(`troiki.section.${category}`) } })
					: $t('page.project.removedFromTroiki')
			);
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedSetTroiki')));
		}
	}

	async function deleteProject() {
		if (!project) return;
		try {
			await projectsApi.remove(getApiClient(), project.id);
			projectsStore.remove(project.id);
			toast.success($t('page.project.deleted'));
			void goto(resolve('/inbox'));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedDelete')));
		}
	}

	async function deleteSection() {
		const sec = pendingSectionDelete;
		if (!sec) return;
		try {
			await sectionsApi.remove(getApiClient(), sec.id);
			sectionList = sectionList.filter((s) => s.id !== sec.id);
			taskList.items = taskList.items.map((t) => (t.sectionId === sec.id ? { ...t, sectionId: null } : t));
			toast.success($t('page.project.sectionDeleted'));
			pendingSectionDelete = null;
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedDeleteSection')));
		}
	}

	function renameSection(sec: ProjectSection) {
		editingSection = sec;
		sectionDialogOpen = true;
	}

	function addSection() {
		editingSection = null;
		sectionDialogOpen = true;
	}

	function openSectionQuickAdd(sec: ProjectSection) {
		sectionQuickAddTarget = sec;
		sectionQuickAddOpen = true;
	}

	async function onSectionTaskSubmit(
		payload: TaskInput,
		_target: { projectId: number | null; labels: string[]; parentId: number | null; sectionId: number | null }
	): Promise<void> {
		const sec = sectionQuickAddTarget;
		if (!sec) return;
		try {
			const created = await sectionsApi.createTask(getApiClient(), sec.id, payload);
			recentItemsStore.visitTask(created);
			taskList.items = [...taskList.items, created];
			toast.success($t('page.project.taskAdded'));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedAddTask')));
		}
	}

	async function onRootTaskSubmit(
		payload: TaskInput,
		_target: { projectId: number | null; labels: string[]; parentId: number | null; sectionId: number | null }
	): Promise<void> {
		try {
			const created = await projectsApi.createTask(getApiClient(), projectId, payload);
			recentItemsStore.visitTask(created);
			taskList.items = [...taskList.items, created];
			toast.success($t('page.project.taskAdded'));
		} catch (err) {
			toast.error(describeError(err, $t('page.project.failedAddTask')));
		}
	}

	let rootDropActive = $state(false);

	function onRootDragOver(e: DragEvent) {
		if (!hasDragKind(e, 'task')) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
		rootDropActive = true;
	}

	function onRootDragLeave(e: DragEvent) {
		const target = e.currentTarget as HTMLElement;
		const related = e.relatedTarget as Node | null;
		if (related && target.contains(related)) return;
		rootDropActive = false;
	}

	function onRootDrop(e: DragEvent) {
		const taskId = readDraggedTask(e);
		rootDropActive = false;
		if (taskId === null) return;
		e.preventDefault();
		dependencyDrag.cancel();
		void moveTask(taskId, null);
	}

	function collectDescendantIds(rootId: number, items: Task[]): SvelteSet<number> {
		const result = new SvelteSet<number>();
		const queue = [rootId];
		while (queue.length > 0) {
			const pid = queue.pop()!;
			for (const t of items) {
				if (t.parentId === pid) {
					result.add(t.id);
					queue.push(t.id);
				}
			}
		}
		return result;
	}

	async function moveTask(taskId: number, targetSectionId: number | null) {
		if (!project) return;
		const task = taskList.items.find((t) => t.id === taskId);
		if (!task) return;
		if (task.sectionId === targetSectionId && task.parentId === null) return;
		const oldItems = taskList.items;
		const descendantIds = collectDescendantIds(taskId, taskList.items);
		taskList.items = taskList.items.map((t) =>
			t.id === taskId
				? { ...t, sectionId: targetSectionId, parentId: null }
				: descendantIds.has(t.id) ? { ...t, sectionId: targetSectionId } : t
		);
		try {
			const target =
				targetSectionId !== null
					? { contextId: project.contextId, projectId: project.id, sectionId: targetSectionId }
					: { contextId: project.contextId, projectId: project.id };
			const updated = await tasksApi.move(getApiClient(), taskId, target);
			taskList.mutator.replace(updated);
			void loader.revalidate();
		} catch (err) {
			taskList.items = oldItems;
			toast.error(describeError(err, $t('page.project.failedMove')));
		}
	}

	function detachTask(id: number): void {
		const task = taskList.items.find((t) => t.id === id);
		if (!task || task.parentId === null) return;
		dependencyDrag.cancel();
		void moveTask(id, task.sectionId);
	}

	async function reparentTask(draggedId: number, targetId: number) {
		if (!project || draggedId === targetId) return;
		const dragged = taskList.items.find((t) => t.id === draggedId);
		const parent = taskList.items.find((t) => t.id === targetId);
		if (!dragged || !parent) return;
		if (dragged.parentId === targetId) return;
		// A task cannot become a child of one of its own descendants.
		if (collectDescendantIds(draggedId, taskList.items).has(targetId)) {
			toast.error($t('page.project.cannotNestUnderDescendant'));
			return;
		}
		const oldItems = taskList.items;
		// The moved subtree adopts the new parent's section (the backend cascades
		// project/section to descendants); only the dragged task changes parent.
		const descendantIds = collectDescendantIds(draggedId, taskList.items);
		taskList.items = taskList.items.map((t) => {
			if (t.id === draggedId) return { ...t, parentId: targetId, sectionId: parent.sectionId };
			if (descendantIds.has(t.id)) return { ...t, sectionId: parent.sectionId };
			return t;
		});
		try {
			const target =
				parent.sectionId !== null
					? { contextId: project.contextId, projectId: project.id, sectionId: parent.sectionId, parentId: targetId }
					: { contextId: project.contextId, projectId: project.id, parentId: targetId };
			const updated = await tasksApi.move(getApiClient(), draggedId, target);
			taskList.mutator.replace(updated);
			void loader.revalidate();
		} catch (err) {
			taskList.items = oldItems;
			toast.error(describeError(err, $t('page.project.failedMove')));
		}
	}

	async function reorderSection(draggedId: number, targetId: number, before: boolean) {
		if (draggedId === targetId) return;
		const arr = [...sectionList];
		const fromIdx = arr.findIndex((s) => s.id === draggedId);
		if (fromIdx < 0) return;
		const [dragged] = arr.splice(fromIdx, 1);
		let insertIdx = arr.findIndex((s) => s.id === targetId);
		if (insertIdx < 0) {
			sectionList = [...sectionList];
			return;
		}
		if (!before) insertIdx += 1;
		arr.splice(insertIdx, 0, dragged);
		if (arr.every((s, i) => s.id === sectionList[i]?.id)) return;
		const oldList = sectionList;
		sectionList = arr;
		try {
			const updated = await sectionsApi.reorder(getApiClient(), draggedId, insertIdx);
			sectionList = sectionList.map((s) => (s.id === updated.id ? updated : s));
		} catch (err) {
			sectionList = oldList;
			toast.error(describeError(err, $t('page.project.failedReorder')));
		}
	}

	function onSectionSaved(saved: ProjectSection) {
		const i = sectionList.findIndex((s) => s.id === saved.id);
		sectionList = i >= 0 ? sectionList.map((s) => (s.id === saved.id ? saved : s)) : [...sectionList, saved];
	}

	$effect(() => {
		if (Number.isFinite(projectId)) untrack(() => void loader.refetch());
	});

	useInvalidation(['tasks', 'sections', 'projects'], () => void loader.revalidate());

	$effect(() => {
		if (project && project.isPrivate && settingsStore.publicView) {
			toast.info($t('common.privateHidden'));
			void goto(resolve('/today'));
		}
	});

	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ task: Task; projectId: number | null }>).detail;
			if (!detail || detail.projectId !== projectId) return;
			taskList.items = [...taskList.items, detail.task];
		};
		window.addEventListener('turboist:task-created', handler);
		return () => window.removeEventListener('turboist:task-created', handler);
	});

	$effect(() => {
		const handler = (e: Event) => {
			const { taskId, sectionId } = (e as CustomEvent<{ taskId: number; sectionId: number | null }>).detail;
			const task = taskList.items.find((t) => t.id === taskId);
			if (!task || task.projectId !== projectId) return;
			void moveTask(taskId, sectionId);
		};
		window.addEventListener('turboist:task-touch-drop', handler);
		return () => window.removeEventListener('turboist:task-touch-drop', handler);
	});

	onMount(() => {
		if (!projectsStore.loaded) projectsStore.load().catch(() => undefined);
	});
</script>

{#if loader.loading}
	<div class="px-6 py-8 text-sm text-muted-foreground">{$t('app.loading')}</div>
{:else if loader.error && !notFound}
	<div class="px-6 py-8 text-sm text-muted-foreground">{loader.error}</div>
{:else if notFound || !project}
	<div class="px-6 py-8 text-sm text-muted-foreground">{$t('page.project.notFound')}</div>
{:else}
	<ProjectHeader
		{project}
		hasCollapsible={parentTaskIds.size > 0}
		{allSubtasksCollapsed}
		onToggleAllSubtasks={toggleAllSubtasks}
		onAddSection={addSection}
		onComplete={() => (confirmCompleteOpen = true)}
		onUncomplete={() => action('uncomplete')}
		onCancel={() => action('cancel')}
		onArchive={() => action('archive')}
		onUnarchive={() => action('unarchive')}
		onPin={() => action('pin')}
		onUnpin={() => action('unpin')}
		onEdit={() => (editProjectOpen = true)}
		onDelete={() => (confirmDeleteOpen = true)}
		onSetTroiki={setTroiki}
		onTogglePrivate={togglePrivate}
		onLock={() => (lockProjectOpen = true)}
		{onCreateBug}
	/>

	<div class="px-2">
		{#if dependencyDrag.draggedId !== null}
			<TaskDragScrollZone direction="up" />
			<TaskDragScrollZone />
			{#if taskList.items.some((t) => t.id === dependencyDrag.draggedId && t.parentId !== null)}
				<TaskDetachDropZone onDetach={detachTask} />
			{/if}
		{/if}
		<ViewContent
			loading={false}
			isEmpty={sectionList.length === 0 && taskList.items.length === 0}
			emptyIcon={FolderIcon}
			emptyTitle={$t('page.project.emptyTitle')}
			emptyDescription={$t('page.project.emptyDescription')}
		>
			<div
				data-section-root="true"
				class={[
					'rounded-md transition-colors',
					rootDropActive && 'bg-accent/40',
					tasksWithoutSection.length === 0 && sectionList.length > 0 && 'min-h-12'
				]}
				ondragover={onRootDragOver}
				ondragleave={onRootDragLeave}
				ondrop={onRootDrop}
				role="list"
			>
				{#if tasksWithoutSection.length > 0}
					{#if tasksWithoutSectionSplit.open.length > 0}
						<div class="px-1 py-2">
							<TaskTree
								tasks={tasksWithoutSectionSplit.open}
								showProject={false}
								draggable
								collapseCompletedChildren
								collapsibleSubtasks
								{mutator}
								{belongs}
								onToggle={(t) => toggleComplete(t, mutator, { removeWhenCompleted: false })}
							/>
						</div>
					{/if}
					{#if tasksWithoutSectionSplit.done.length > 0}
						<CompletedTasksGroup
							tasks={tasksWithoutSectionSplit.done}
							{mutator}
							{belongs}
							onToggle={(t) => toggleComplete(t, mutator, { removeWhenCompleted: false })}
						/>
					{/if}
				{:else if sectionList.length > 0}
					<div class="px-3 py-2 text-xs text-muted-foreground/60">
						{$t('page.project.dropZoneHint')}
					</div>
				{/if}
			</div>
			{#if sectionList.length > 0}
				<SectionList
					sections={sectionList}
					{tasksBySection}
					{mutator}
					{belongs}
					collapseCompletedChildren
					collapsibleSubtasks
					onToggle={(t) => toggleComplete(t, mutator, { removeWhenCompleted: false })}
					onRenameSection={renameSection}
					onRemoveSection={(sec) => {
						pendingSectionDelete = sec;
						confirmSectionOpen = true;
					}}
					onAddSection={openSectionQuickAdd}
					onSectionDrop={reorderSection}
					onTaskDrop={(taskId, targetSectionId) => moveTask(taskId, targetSectionId)}
				/>
			{/if}
		</ViewContent>
		{#if project.status === 'open' && !settingsStore.publicView}
			<button
				class="flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
				onclick={() => (rootQuickAddOpen = true)}
			>
				<PlusIcon class="size-4" />
				{$t('task.addTask')}
			</button>
		{/if}
	</div>

	<QuickAddDialog
		bind:open={sectionQuickAddOpen}
		defaultProjectId={projectId}
		onSubmit={onSectionTaskSubmit}
	/>
	<QuickAddDialog
		bind:open={rootQuickAddOpen}
		defaultProjectId={projectId}
		onSubmit={onRootTaskSubmit}
	/>
	<QuickAddDialog
		bind:open={bugQuickAddOpen}
		defaultProjectId={projectId}
		defaultLabelIds={settingsStore.bugLabelIds}
		onSubmit={onRootTaskSubmit}
	/>
	<ProjectDialog
		bind:open={editProjectOpen}
		initial={project}
		onSaved={(p) => (project = p)}
	/>
	<ProjectLockDialog
		bind:open={lockProjectOpen}
		{project}
		onLocked={(p) => (project = p)}
	/>
	<SectionDialog
		bind:open={sectionDialogOpen}
		initial={editingSection}
		projectId={project.id}
		onSaved={onSectionSaved}
	/>
	<ConfirmDestructiveDialog
		bind:open={confirmCompleteOpen}
		title={$t('page.project.confirmCompleteTitle')}
		description={$t('page.project.confirmCompleteDesc')}
		confirmLabel={$t('page.project.confirmCompleteButton')}
		busyLabel={$t('page.project.completing')}
		variant="default"
		onConfirm={completeProject}
	/>
	<ConfirmDestructiveDialog
		bind:open={confirmDeleteOpen}
		title={$t('page.project.confirmDeleteTitle')}
		description={$t('page.project.confirmDeleteDesc')}
		onConfirm={deleteProject}
	/>
	<ConfirmDestructiveDialog
		bind:open={confirmSectionOpen}
		title={$t('page.project.confirmDeleteSectionTitle')}
		description={$t('page.project.confirmDeleteSectionDesc')}
		onConfirm={deleteSection}
	/>
{/if}

<DependencyDragTooltip drag={dependencyDrag} tasks={taskList.items} />
