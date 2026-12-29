<script lang="ts">
	import Sidebar from '$lib/components/app/Sidebar.svelte';
	import Topbar from '$lib/components/app/Topbar.svelte';
	import ContextFilterBanner from '$lib/components/app/ContextFilterBanner.svelte';
	import CalendarReauthBanner from '$lib/components/app/CalendarReauthBanner.svelte';
	import OfflineBanner from '$lib/components/app/OfflineBanner.svelte';
	import TodayBanner from '$lib/components/app/TodayBanner.svelte';
	import QuickAddDialog from '$lib/components/task/QuickAddDialog.svelte';
	import ConfirmDestructiveDialog from '$lib/components/dialog/ConfirmDestructiveDialog.svelte';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { Progress } from '$lib/components/ui/progress';
	import QuickSwitcher from '$lib/components/app/QuickSwitcher.svelte';
	import SelectionActionBar from '$lib/components/task/SelectionActionBar.svelte';
	import { taskSelectionStore } from '$lib/stores/taskSelection.svelte';
	import type { DayPart, Priority, Task } from '$lib/api/types';
	import * as Sheet from '$lib/components/ui/sheet';
	import { sidebarStore } from '$lib/stores/sidebar.svelte';
	import { getAuthStore } from '$lib/auth/store.svelte';
	import { decideAuthRedirect } from '$lib/auth/guard';
	import { page } from '$app/state';
	import { projectsStore } from '$lib/stores/projects.svelte';
	import { configStore } from '$lib/stores/config.svelte';
	import { inboxStatsStore } from '$lib/stores/inboxStats.svelte';
	import { settingsStore } from '$lib/stores/settings.svelte';
	import { viewFilterStore } from '$lib/stores/viewFilter.svelte';
	import { currentTaskStore } from '$lib/stores/currentTask.svelte';
	import { templatesStore } from '$lib/stores/templates.svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { toast } from 'svelte-sonner';
	import { getApiClient } from '$lib/api/client';
	import { tasks as tasksApi } from '$lib/api/endpoints/tasks';
	import { projects as projectsApi } from '$lib/api/endpoints/projects';
	import { contexts as contextsApi } from '$lib/api/endpoints/contexts';
	import { templates as templatesApi } from '$lib/api/endpoints/templates';
	import ProjectPickerDialog from '$lib/components/dialog/ProjectPickerDialog.svelte';
	import BulkMoveDialog from '$lib/components/dialog/BulkMoveDialog.svelte';
	import type { TaskMoveInput } from '$lib/api/types';
	import { describeError } from '$lib/utils/taskActions';
	import { shiftDayKey } from '$lib/utils/format';
	import { findBugProjectId } from '$lib/utils/bugProject';
	import { nowStore } from '$lib/stores/now.svelte';
	import type { TaskInput } from '$lib/api/types';
	import { t, setLocale, isSupportedLocale } from '$lib/i18n';
	import { eventsClient, type EventScope } from '$lib/realtime/events.svelte';
	import { refreshForScopes, refreshWorkspace } from '$lib/realtime/refresh';
	import { createScopeCoalescer } from '$lib/realtime/scopeCoalescer';
	import { cacheWarmer, kickReplay, wireReplayTriggers, statusStore } from '$lib/offline';
	import { useCatchupRefetch } from '$lib/hooks';
	import {
		markAppLayoutReady,
		markAppLayoutGone,
		consumePendingQuickAdd,
		consumePendingQuickAddPrefill
	} from '$lib/native/deepLink';
	import { isCapacitorPlatform, isDesktopPlatform } from '$lib/native/platform';
	import { openExternalLink } from '$lib/native/externalLinks';
	import { updaterStore } from '$lib/desktop/updater.svelte';
	import { getServerUrl, normalizeServerUrl } from '$lib/native/serverUrl';
	import { recentItemsStore, recentItemsWorkspaceKey } from '$lib/stores/recentItems.svelte';
	import PullToRefresh from '$lib/components/app/PullToRefresh.svelte';

	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import CardsIcon from 'phosphor-svelte/lib/Cards';
	import BugIcon from 'phosphor-svelte/lib/Bug';

	let { children } = $props();

	const capacitor = isCapacitorPlatform();
	const desktop = isDesktopPlatform();

	let updateWarningOpen = $state(false);

	const pendingUpdate = $derived(updaterStore.available);

	$effect(() => {
		if (desktop) void updaterStore.load();
	});

	function requestUpdateInstall(): void {
		const work = updaterStore.pendingWork();
		if (work.draft || work.outbox > 0) {
			updateWarningOpen = true;
			return;
		}
		void updaterStore.install();
	}

	const TITLE_KEYS: Record<string, string> = {
		'/today': 'nav.today',
		'/tomorrow': 'nav.tomorrow',
		'/inbox': 'nav.inbox',
		'/week': 'nav.thisWeek',
		'/next-week': 'nav.nextWeek',
		'/labels': 'nav.labels',
		'/completed': 'nav.completed',
		'/search': 'nav.search',
		'/troiki': 'nav.troiki',
		'/settings': 'nav.settings'
	};

	const documentTitle = $derived.by(() => {
		const key = TITLE_KEYS[page.url.pathname];
		const pageName = key ? $t(key) : viewFilterStore.title;
		const appName = $t('app.name');
		return pageName ? `${pageName} — ${appName}` : appName;
	});

	const auth = getAuthStore();

	if (isDesktopPlatform()) {
		$effect.pre(() => {
			const user = auth.user;
			recentItemsStore.useStorageKey(
				user ? recentItemsWorkspaceKey(normalizeServerUrl(getServerUrl()), user.id) : null
			);
		});
	}

	const quickAddHidden = $derived(page.url.pathname === '/settings');

	// Day and week screens are read by scanning; dragging the pointer across
	// them must not start a text selection.
	const noTextSelection = $derived(
		page.url.pathname === '/today' ||
			page.url.pathname === '/tomorrow' ||
			page.url.pathname === '/week'
	);

	let dataReady = $state(false);
	let loadStarted = $state(false);
	let loadFailed = $state(false);
	let quickOpen = $state(false);
	let quickBug = $state(false);
	let mobileSidebarOpen = $state(false);
	let templateSheetOpen = $state(false);
	let projectPickerOpen = $state(false);
	let pendingTemplateId = $state<number | null>(null);
	let followUpOverride = $state<{
		projectId: number | null;
		labelIds: number[];
		priority: Priority;
		dayPart: DayPart;
		parentId: number | null;
		parentTitle: string;
		sectionId: number | null;
	} | null>(null);
	let quickAddPrefill = $state<{
		title: string;
		description: string;
		dueDate: string;
		dayPart: DayPart;
	} | null>(null);
	let groupOpen = $state(false);
	let groupBusy = $state(false);
	let bulkMoveOpen = $state(false);
	let bulkBusy = $state(false);
	let groupSnapshot = $state<{
		tasks: Array<{ id: number; title: string }>;
		warning: string | null;
		defaultProjectId: number | null;
		defaultContextId: number | null;
		defaultSectionId: number | null;
		childIds: number[];
	} | null>(null);

	$effect(() => {
		void page.url.pathname;
		mobileSidebarOpen = false;
		taskSelectionStore.disable();
	});

	$effect(() => {
		if (!quickOpen) {
			followUpOverride = null;
			quickAddPrefill = null;
		}
	});

	// Spending longer than this in the background makes an "open" SSE stream
	// untrustworthy. A locked phone suspends the radio and a proxy drops idle
	// connections without the browser ever firing an error, so `connected` keeps
	// reporting true on a socket that has been dead for hours — and the woken tab
	// shows data that stopped updating when the screen went off. Past the
	// threshold we re-handshake unconditionally; the fresh stream reports a gap,
	// which runs the one-shot catch-up refresh below. Short tab-switches stay
	// free.
	const FORCE_RECONNECT_AFTER_HIDDEN_MS = 60_000;
	let hiddenSince: number | null = null;

	// Wake handling. Besides re-reading the clock, this nudges the SSE stream back
	// up immediately: a hidden tab's reconnect timer is throttled to minutes, so
	// the queued attempt would otherwise fire (and run its catch-up refresh) a few
	// seconds into the user's first interaction. eventsClient.resume() is a no-op
	// on a healthy stream unless we force it.
	$effect(() => {
		function onWake(force = false): void {
			nowStore.refresh();
			const hiddenFor = hiddenSince === null ? 0 : Date.now() - hiddenSince;
			hiddenSince = null;
			eventsClient.resume(force || hiddenFor >= FORCE_RECONNECT_AFTER_HIDDEN_MS);
		}
		function onVisibility(): void {
			if (document.visibilityState === 'visible') {
				onWake();
				return;
			}
			hiddenSince = Date.now();
		}
		function onFocus(): void {
			onWake();
		}
		// A page restored from the back/forward cache was frozen wholesale — its
		// stream cannot have survived, whatever readyState claims.
		function onPageShow(e: PageTransitionEvent): void {
			onWake(e.persisted);
		}
		function onOnline(): void {
			onWake();
		}

		if (document.visibilityState === 'hidden') hiddenSince = Date.now();
		nowStore.scheduleMidnight();
		document.addEventListener('visibilitychange', onVisibility);
		window.addEventListener('focus', onFocus);
		window.addEventListener('pageshow', onPageShow);
		window.addEventListener('online', onOnline);
		return () => {
			document.removeEventListener('visibilitychange', onVisibility);
			window.removeEventListener('focus', onFocus);
			window.removeEventListener('pageshow', onPageShow);
			window.removeEventListener('online', onOnline);
			nowStore.teardown();
		};
	});

	function startLoad(): void {
		loadStarted = true;
		loadFailed = false;
		void (async () => {
			try {
				// configStore.load() pulls everything the workspace needs in one
				// round-trip and fans it out to the per-domain stores: contexts,
				// projects, labels, settings, appSettings, userState, troiki,
				// planStats, inboxStats, pinnedTasks, harpoon and taskTemplates.
				// Per-domain stores keep their own SSE invalidation channels for
				// refreshes.
				await configStore.load();
				if (isSupportedLocale(settingsStore.locale)) {
					setLocale(settingsStore.locale);
				}
				dataReady = true;
				// Background-prewarm the key screens (today/tomorrow/week/inbox and
				// the projects/labels/contexts lists) into the offline read-through
				// cache (FEATURE-OFFLINE-ARCH.md §7 B5). Debounced, online-gated and
				// fire-and-forget — never blocks the workspace, degrades to a no-op
				// when IndexedDB is unavailable.
				cacheWarmer.schedule();
			} catch (err) {
				const message = err instanceof Error ? err.message : $t('app.workspaceFailed');
				toast.error(message);
				loadFailed = true;
			}
		})();
	}

	$effect(() => {
		const redirect = decideAuthRedirect(auth, page.url.pathname);
		if (redirect && redirect !== page.url.pathname) {
			void goto(resolve(redirect));
			return;
		}
		if (auth.status !== 'authenticated' || loadStarted) return;
		startLoad();
	});

	const ALL_SCOPES: EventScope[] = [
		'tasks',
		'calendar',
		'inbox',
		'projects',
		'labels',
		'contexts',
		'sections',
		'plan'
	];

	function dispatchInvalidate(scope: EventScope): void {
		window.dispatchEvent(new CustomEvent('turboist:invalidate', { detail: { scope } }));
	}

	// Real-time invalidation channel. Started after the user is authenticated
	// and the initial workspace load has finished — so that the shell refresh
	// below does not race the initial fetch. Page-level views subscribe via
	// `useInvalidation` and receive their own scope events.
	//
	// Scopes are coalesced over a short window before we refetch anything. A
	// single remote change fans out to several scopes (a bulk move emits tasks +
	// plan + inbox + projects), and this used to mean one GET per scope handler.
	// Now the whole burst resolves to at most one aggregate request.
	$effect(() => {
		if (auth.status !== 'authenticated' || !dataReady) return;
		eventsClient.start();

		const coalescer = createScopeCoalescer({
			flush(scopes) {
				// At most one aggregate GET for the whole burst — see refreshForScopes.
				void refreshForScopes(scopes).catch(() => {});
				// Page-level views revalidate off the scopes exactly as before.
				for (const s of scopes) dispatchInvalidate(s);
			}
		});

		const unsubs = ALL_SCOPES.map((scope) =>
			eventsClient.on(scope, () => coalescer.add(scope))
		);
		return () => {
			coalescer.cancel();
			for (const u of unsubs) u();
		};
	});

	// Refreshes the whole shell and tells every page-level view (via
	// `useInvalidation`) to revalidate. Used after an SSE reconnect (the server
	// has no replay), after the outbox drains, and from the native
	// pull-to-refresh gesture.
	//
	// One GET /api/v1/config, not the six per-store GETs this used to fan out:
	// the aggregate is a superset of all of them, and a phone that reconnects on
	// every unlock pays for connection count far more than for payload size.
	async function refreshAll(): Promise<void> {
		await refreshWorkspace();
		for (const scope of ALL_SCOPES) dispatchInvalidate(scope);
	}

	// On SSE reconnect after a drop (e.g., the tab was suspended), the server
	// has no replay — so refresh everything once.
	useCatchupRefetch(
		() => eventsClient.reconnectedAt,
		() => void refreshAll()
	);

	// Outbox replay triggers (FEATURE-OFFLINE-ARCH.md §4.6). The DOM/lifecycle
	// triggers (window 'online', visibilitychange, app-start kick) are centralised
	// in the offline module; wire them once the workspace is up.
	$effect(() => {
		if (auth.status !== 'authenticated' || !dataReady) return;
		return wireReplayTriggers();
	});

	// A fresh SSE connection is real-time proof the network is back (and healthier
	// than 'online', which misses captive portals) — drain the outbox on every
	// transition to connected. Ordering vs. the reconnect refetch above does not
	// matter: the drain fires its own catch-up refetch when it empties (§4.8).
	// Plain `let`, not $state: writing a rune the same effect reads would schedule
	// a pointless second run of it on every connection change.
	let lastReplayConnected = false;
	$effect(() => {
		const connected = eventsClient.connected;
		if (connected && !lastReplayConnected) kickReplay();
		lastReplayConnected = connected;
	});

	// After the outbox drains (§4.8), pull server truth once — the same one-shot
	// catch-up as the SSE reconnect above, but keyed on the replay-finished signal
	// so a page that reconnected before replay completed still sees the result.
	useCatchupRefetch(
		() => statusStore.syncedAt,
		() => void refreshAll()
	);

	$effect(() => {
		if (auth.status !== 'authenticated') {
			eventsClient.stop();
		}
	});

	function retryLoad(): void {
		loadStarted = false;
		startLoad();
	}

	function onQuickAdd(): void {
		followUpOverride = null;
		quickAddPrefill = null;
		quickBug = false;
		quickOpen = true;
	}

	function onBugAdd(): void {
		if (settingsStore.bugLabelIds.length === 0) {
			toast.error($t('project.bugLabelsNotConfigured'));
			return;
		}
		followUpOverride = null;
		quickAddPrefill = null;
		quickBug = true;
		quickOpen = true;
	}

	const bugButtonEnabled = $derived(
		settingsStore.bugButtonEnabled && settingsStore.bugLabelIds.length > 0
	);

	/** The project a bug is filed into: bugs are about this product. */
	const bugProjectId = $derived(findBugProjectId(projectsStore.items));

	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ title?: string; description?: string; dueDate?: string; dayPart?: DayPart }>).detail;
			quickAddPrefill = {
				title: detail?.title ?? '',
				description: detail?.description ?? '',
				dueDate: detail?.dueDate ?? '',
				dayPart: detail?.dayPart ?? 'none'
			};
			followUpOverride = null;
			quickBug = false;
			quickOpen = true;
		};
		window.addEventListener('turboist:quick-add', handler);

		const onTaskCreated = (e: Event) => {
			const task = (e as CustomEvent<{ task?: Task }>).detail?.task;
			if (task) recentItemsStore.visitTask(task);
		};
		const onStorage = (e: StorageEvent) => {
			if (e.key === null || e.key.startsWith('turboist:recentItems')) {
				recentItemsStore.reload();
			}
		};
		window.addEventListener('turboist:task-created', onTaskCreated);
		window.addEventListener('storage', onStorage);

		// A native deep link (lock-screen widget) that arrived before this layout
		// was mounted stashes a pending flag instead of dispatching; drain it now
		// that the listener is live, and let warm deep links dispatch normally.
		markAppLayoutReady();
		const sharedPrefill = consumePendingQuickAddPrefill();
		if (sharedPrefill) {
			handler(new CustomEvent('turboist:quick-add', { detail: sharedPrefill }));
		} else if (consumePendingQuickAdd()) onQuickAdd();

		return () => {
			markAppLayoutGone();
			window.removeEventListener('turboist:quick-add', handler);
			window.removeEventListener('turboist:task-created', onTaskCreated);
			window.removeEventListener('storage', onStorage);
		};
	});

	async function onGroupRequest(): Promise<void> {
		const ids = Array.from(taskSelectionStore.ids);
		if (ids.length < 2) return;
		groupBusy = true;
		try {
			const client = getApiClient();
			const fetched = await Promise.all(ids.map((id) => tasksApi.get(client, id)));
			const projectIds = new Set(fetched.map((t) => t.projectId));
			const sectionIds = new Set(fetched.map((t) => t.sectionId));
			const contextIds = new Set(fetched.map((t) => t.contextId));
			const sameScope = projectIds.size === 1 && sectionIds.size === 1 && contextIds.size === 1;
			const first = fetched[0];
			groupSnapshot = {
				tasks: fetched.map((t) => ({ id: t.id, title: t.title })),
				warning: sameScope ? null : $t('dialog.quickAdd.wrap.warningMixed'),
				defaultProjectId: sameScope ? first.projectId : null,
				defaultContextId: sameScope ? first.contextId : null,
				defaultSectionId: sameScope ? first.sectionId : null,
				childIds: ids
			};
			groupOpen = true;
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedGroup')));
		} finally {
			groupBusy = false;
		}
	}

	async function onGroupSubmit(
		payload: TaskInput,
		target: { projectId: number | null; sectionId: number | null }
	): Promise<void> {
		if (!groupSnapshot) return;
		try {
			const client = getApiClient();
			let contextId = groupSnapshot.defaultContextId;
			if (target.projectId !== null) {
				const project = projectsStore.items.find((p) => p.id === target.projectId);
				if (project) contextId = project.contextId;
			}
			const result = await tasksApi.group(client, {
				...payload,
				projectId: target.projectId,
				sectionId: target.sectionId,
				contextId,
				childIds: groupSnapshot.childIds
			});
			const failedCount = result.failed.length;
			if (failedCount > 0) {
				toast.error(
					$t('task.toast.groupedPartial', {
						values: { ok: result.succeeded.length, failed: failedCount }
					})
				);
			} else {
				toast.success(
					$t('task.toast.grouped', { values: { count: result.succeeded.length } })
				);
			}
			taskSelectionStore.disable();
			window.dispatchEvent(
				new CustomEvent('turboist:task-created', {
					detail: {
						task: result.parent,
						projectId: result.parent.projectId,
						contextId: result.parent.contextId
					}
				})
			);
			window.dispatchEvent(
				new CustomEvent('turboist:tasks-grouped', {
					detail: {
						parent: result.parent,
						childIds: result.succeeded
					}
				})
			);
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedGroup')));
			throw err;
		}
	}

	// Bulk actions from the SelectionActionBar run from the layout (which has no
	// list mutator), so after a successful mutation we broadcast a `tasks`
	// invalidation for the active list view to refetch — the same channel SSE
	// uses, but for this tab's own change (whose SSE echo is suppressed).
	function invalidateAfterBulk(scopes: EventScope[]): void {
		for (const scope of scopes) {
			window.dispatchEvent(new CustomEvent('turboist:invalidate', { detail: { scope } }));
		}
	}

	function onBulkMoveRequest(): void {
		if (taskSelectionStore.count < 1) return;
		bulkMoveOpen = true;
	}

	async function onBulkMoveSubmit(target: TaskMoveInput): Promise<void> {
		const ids = Array.from(taskSelectionStore.ids);
		if (ids.length < 1) return;
		bulkBusy = true;
		try {
			const result = await tasksApi.bulkMove(getApiClient(), ids, target);
			const failedCount = result.failed.length;
			if (failedCount > 0) {
				toast.error(
					$t('task.toast.bulkMovedPartial', {
						values: { ok: result.succeeded.length, failed: failedCount }
					})
				);
			} else {
				toast.success(
					$t('task.toast.bulkMoved', { values: { count: result.succeeded.length } })
				);
			}
			taskSelectionStore.disable();
			invalidateAfterBulk(['tasks', 'plan', 'inbox']);
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedBulkMove')));
			throw err;
		} finally {
			bulkBusy = false;
		}
	}

	async function onBulkSetPriority(priority: Priority): Promise<void> {
		const ids = Array.from(taskSelectionStore.ids);
		if (ids.length < 1) return;
		bulkBusy = true;
		try {
			const result = await tasksApi.bulkSetPriority(getApiClient(), ids, priority);
			const failedCount = result.failed.length;
			if (failedCount > 0) {
				toast.error(
					$t('task.toast.bulkPrioritySetPartial', {
						values: { ok: result.succeeded.length, failed: failedCount }
					})
				);
			} else {
				toast.success(
					$t('task.toast.bulkPrioritySet', { values: { count: result.succeeded.length } })
				);
			}
			taskSelectionStore.disable();
			invalidateAfterBulk(['tasks', 'plan']);
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedBulkPriority')));
		} finally {
			bulkBusy = false;
		}
	}

	function onFollowUpNext(task: Task): void {
		quickBug = false;
		followUpOverride = {
			projectId: task.projectId,
			labelIds: task.labels.map((l) => l.id),
			priority: task.priority,
			dayPart: task.dayPart,
			parentId: task.parentId,
			parentTitle: task.parentTitle ?? '',
			sectionId: task.sectionId
		};
		quickOpen = true;
	}

	$effect(() => {
		const handler = (e: Event) => {
			const detail = (e as CustomEvent<{ task: Task }>).detail;
			if (detail?.task) onFollowUpNext(detail.task);
		};
		window.addEventListener('turboist:followUpNext', handler);
		return () => window.removeEventListener('turboist:followUpNext', handler);
	});

	const quickAddDefaults = $derived.by(() => {
		const path = page.url.pathname;
		const todayKey = nowStore.todayKey;
		const tomorrowKey = shiftDayKey(todayKey, 1);

		let projectId: number | null = null;
		let contextId: number | null = null;
		let labelIds: number[] = [];
		let dueDate = '';
		let parentId: number | null = null;
		let parentTitle = '';

		if (path === '/today') {
			dueDate = todayKey;
		} else if (path === '/tomorrow') {
			dueDate = tomorrowKey;
		} else if (path.startsWith('/task/')) {
			projectId = currentTaskStore.projectId;
			labelIds = currentTaskStore.labelIds;
			// Adding from a task page starts a subtask of that task; an inbox task
			// has no project to place one in, so it stays a separate task.
			if (currentTaskStore.canHostSubtasks) {
				parentId = currentTaskStore.taskId;
				parentTitle = currentTaskStore.title;
			}
		} else if (path.startsWith('/project/')) {
			const id = Number(page.params.id);
			if (Number.isFinite(id)) projectId = id;
		} else if (path.startsWith('/label/')) {
			const id = Number(page.params.id);
			if (Number.isFinite(id)) labelIds = [id];
		} else if (path.startsWith('/context/')) {
			const id = Number(page.params.id);
			if (Number.isFinite(id)) contextId = id;
		}

		return { projectId, contextId, labelIds, dueDate, parentId, parentTitle };
	});

	// The bug shortcut is hardcoded to the product's own project; everything else
	// follows the screen or the follow-up that opened the sheet.
	const quickAddProjectId = $derived.by(() => {
		if (quickBug) return bugProjectId;
		if (followUpOverride) return followUpOverride.projectId;
		return quickAddDefaults.projectId;
	});

	// Quick add opens as a subtask of the task being viewed. Follow-up keeps its
	// own parent, and a shared prefill is never nested.
	const quickAddParent = $derived.by(() => {
		if (followUpOverride) {
			return { id: followUpOverride.parentId, title: followUpOverride.parentTitle };
		}
		if (quickAddPrefill) return { id: null, title: '' };
		return { id: quickAddDefaults.parentId, title: quickAddDefaults.parentTitle };
	});

	async function applySectionMove(
		client: ReturnType<typeof getApiClient>,
		taskId: number,
		contextId: number | null,
		projectId: number,
		sectionId: number | null
	): Promise<void> {
		if (sectionId === null || contextId === null) return;
		try {
			await tasksApi.move(client, taskId, { contextId, projectId, sectionId });
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedSetSection')));
		}
	}

	async function onQuickSubmit(
		payload: TaskInput,
		target: {
			projectId: number | null;
			labels: string[];
			parentId: number | null;
			sectionId: number | null;
		}
	): Promise<void> {
		try {
			const client = getApiClient();
			if (target.parentId !== null) {
				const created = await tasksApi.createSubtask(client, target.parentId, payload);
				toast.success($t('task.toast.subtaskAdded'));
				window.dispatchEvent(
					new CustomEvent('turboist:task-created', {
						detail: {
							task: created,
							projectId: created.projectId,
							contextId: created.contextId
						}
					})
				);
				return;
			}
			if (target.projectId !== null) {
				const created = await projectsApi.createTask(client, target.projectId, payload);
				await applySectionMove(
					client,
					created.id,
					created.contextId,
					target.projectId,
					target.sectionId
				);
				toast.success($t('task.toast.addedToProject'));
				window.dispatchEvent(
					new CustomEvent('turboist:task-created', {
						detail: {
							task: created,
							projectId: created.projectId,
							contextId: created.contextId
						}
					})
				);
				return;
			}
			const ctxId = quickAddDefaults.contextId;
			if (ctxId !== null) {
				const created = await contextsApi.createTask(client, ctxId, payload);
				toast.success($t('task.toast.addedToContext'));
				window.dispatchEvent(
					new CustomEvent('turboist:task-created', {
						detail: {
							task: created,
							projectId: created.projectId,
							contextId: created.contextId
						}
					})
				);
				return;
			}
			const created = await tasksApi.createInbox(client, payload);
			toast.success($t('task.toast.addedToInbox'));
			void inboxStatsStore.load().catch(() => {});
			window.dispatchEvent(
				new CustomEvent('turboist:task-created', {
					detail: {
						task: created,
						projectId: created.projectId,
						contextId: created.contextId
					}
				})
			);
		} catch (err) {
			toast.error(describeError(err, $t('task.toast.failedAdd')));
		}
	}

	async function instantiateTemplate(
		templateId: number,
		target: { projectId?: number | null; parentId?: number | null }
	): Promise<void> {
		try {
			const client = getApiClient();
			const result = await templatesApi.instantiate(client, templateId, target);
			toast.success(
				$t('template.toast.created', { values: { count: result.subtasks.length + 1 } })
			);
			// Announce the root AND each subtask so optimistic list views render the
			// whole tree immediately. The SSE echo for this tab is suppressed
			// (self-origin), so without per-subtask events the children would only
			// appear after a manual refresh.
			for (const task of [result.root, ...result.subtasks]) {
				window.dispatchEvent(
					new CustomEvent('turboist:task-created', {
						detail: {
							task,
							projectId: task.projectId,
							contextId: task.contextId
						}
					})
				);
			}
			// A task page owns its subtree rather than reading the lists the events
			// above feed, so it is told to reload the tree it is showing.
			if (target.parentId != null) {
				window.dispatchEvent(
					new CustomEvent('turboist:subtasks-created', {
						detail: { parentId: target.parentId }
					})
				);
			}
		} catch (err) {
			toast.error(describeError(err, $t('template.toast.failed')));
		}
	}

	// Materialize a template into the current context. A task page nests the whole
	// tree under the task being viewed; any other route adds it as a top-level task
	// in the active project, asking for one when the route names none.
	function onPickTemplate(templateId: number): void {
		templateSheetOpen = false;
		if (quickAddDefaults.parentId !== null) {
			void instantiateTemplate(templateId, { parentId: quickAddDefaults.parentId });
			return;
		}
		const projectId = quickAddDefaults.projectId;
		if (projectId !== null) {
			void instantiateTemplate(templateId, { projectId });
			return;
		}
		pendingTemplateId = templateId;
		projectPickerOpen = true;
	}

	function onProjectPicked(projectId: number): void {
		const templateId = pendingTemplateId;
		pendingTemplateId = null;
		if (templateId !== null) void instantiateTemplate(templateId, { projectId });
	}

	// Mobile FAB: a tap opens quick-add; a long-press opens the template sheet.
	let fabLongPressTimer: ReturnType<typeof setTimeout> | null = null;
	let fabLongPressed = false;

	function fabPointerDown(): void {
		fabLongPressed = false;
		fabLongPressTimer = setTimeout(() => {
			fabLongPressed = true;
			templateSheetOpen = true;
		}, 450);
	}

	function fabPointerCancel(): void {
		if (fabLongPressTimer !== null) {
			clearTimeout(fabLongPressTimer);
			fabLongPressTimer = null;
		}
	}

	function fabClick(): void {
		fabPointerCancel();
		if (fabLongPressed) {
			fabLongPressed = false;
			return;
		}
		onQuickAdd();
	}

	let quickSwitcherOpen = $state(false);

	function onKeydown(e: KeyboardEvent): void {
		// ⌘/Ctrl+P opens the quick switcher from anywhere, inputs included, and
		// takes the shortcut away from the browser's print dialog.
		if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && (e.key === 'p' || e.key === 'P')) {
			e.preventDefault();
			quickSwitcherOpen = !quickSwitcherOpen;
			return;
		}
		if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && (e.key === 'j' || e.key === 'J')) {
			e.preventDefault();
			sidebarStore.toggle();
			return;
		}
		if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
			const routes: Record<string, '/today' | '/tomorrow' | '/week'> = {
				'1': '/today',
				'2': '/tomorrow',
				'3': '/week'
			};
			const route = routes[e.key];
			if (route) {
				e.preventDefault();
				void goto(resolve(route));
				return;
			}
		}
		if (e.metaKey || e.ctrlKey || e.altKey) return;
		const target = e.target as HTMLElement | null;
		if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) {
			return;
		}
		if (e.key === 'q' || e.key === 'Q') {
			e.preventDefault();
			onQuickAdd();
		} else if (e.key === '/') {
			e.preventDefault();
			void goto(resolve('/search'));
		}
	}
</script>

<svelte:head>
	<title>{documentTitle}</title>
</svelte:head>

<svelte:window onkeydown={onKeydown} />

{#if auth.status !== 'authenticated' || (!dataReady && !loadFailed)}
	<div class="flex h-screen items-center justify-center text-sm text-muted-foreground">
		{$t('app.loadingWorkspace')}
	</div>
{:else if loadFailed && !dataReady}
	<div class="flex h-screen flex-col items-center justify-center gap-3 text-sm">
		<p class="text-muted-foreground">{$t('app.workspaceFailed')}</p>
		<button class="rounded-md border px-3 py-1 hover:bg-muted" onclick={retryLoad}>{$t('app.retry')}</button>
	</div>
{:else}
	<div class="flex h-screen overflow-hidden bg-background">
		<div
				class="hidden overflow-hidden transition-[width] duration-200 ease-in-out md:flex"
				style:width={sidebarStore.collapsed ? '0' : '16rem'}
			>
				<Sidebar />
			</div>
		<div class="flex min-w-0 flex-1 flex-col" class:select-none={noTextSelection}>
			<Topbar
				onQuickAdd={quickAddHidden ? undefined : onQuickAdd}
				onBugAdd={quickAddHidden || !bugButtonEnabled ? undefined : onBugAdd}
				onQuickSwitcher={() => (quickSwitcherOpen = true)}
				onPickTemplate={quickAddHidden ? undefined : onPickTemplate}
				onMenuClick={() => (mobileSidebarOpen = true)}
			/>
			<OfflineBanner />
			{#if desktop && updaterStore.bannerVisible && page.url.pathname !== '/settings'}
				<div
					role="status"
					class="flex flex-wrap items-center gap-3 border-b border-border bg-muted/40 py-2 pl-3 pr-4 text-sm sm:pl-4 sm:pr-6"
				>
					<span class="min-w-0 flex-1">
						{$t('updates.banner.version', {
							values: { version: pendingUpdate?.version ?? '' }
						})}
					</span>
					{#if pendingUpdate?.isPrerelease}
						<Badge variant="secondary">{$t('updates.banner.betaBadge')}</Badge>
					{/if}
					{#if pendingUpdate?.releaseUrl}
						<Button
							variant="ghost"
							size="sm"
							onclick={() => openExternalLink(pendingUpdate?.releaseUrl ?? '')}
						>
							{$t('updates.banner.releaseNotes')}
						</Button>
					{/if}
					{#if updaterStore.state === 'downloading'}
						<span class="flex w-32 items-center gap-2">
							<Progress value={updaterStore.progressPercent ?? 0} />
							<span class="text-xs tabular-nums text-muted-foreground">
								{updaterStore.progressPercent ?? 0}%
							</span>
						</span>
					{:else}
						<Button size="sm" onclick={requestUpdateInstall} disabled={updaterStore.busy}>
							{$t('updates.banner.install')}
						</Button>
					{/if}
					<Button variant="ghost" size="sm" onclick={() => void updaterStore.dismiss()}>
						{$t('updates.banner.dismiss')}
					</Button>
				</div>
			{/if}
			{#if !page.url.pathname.startsWith('/settings')}
				<ContextFilterBanner />
				<CalendarReauthBanner />
			{/if}
			{#if page.url.pathname === '/today'}
				<TodayBanner />
			{/if}
			{#if capacitor}
				<PullToRefresh
					tag="main"
					onRefresh={refreshAll}
					class="flex-1 overflow-x-hidden overflow-y-auto {quickAddHidden ? '' : 'pb-24 md:pb-0'}"
				>
					{@render children()}
				</PullToRefresh>
			{:else}
				<main class="flex-1 overflow-x-hidden overflow-y-auto {quickAddHidden ? '' : 'pb-24 md:pb-0'}">
					{@render children()}
				</main>
			{/if}
		</div>
	</div>
	<Sheet.Root bind:open={mobileSidebarOpen}>
		<Sheet.Content
			side="left"
			class="w-[82vw] border-sidebar-border bg-sidebar p-0 md:hidden"
			showCloseButton={false}
		>
			<Sheet.Title class="sr-only">{$t('sidebar.navigation')}</Sheet.Title>
			<Sheet.Description class="sr-only">{$t('sidebar.navigationDesc')}</Sheet.Description>
			<Sidebar />
		</Sheet.Content>
	</Sheet.Root>
	<QuickSwitcher bind:open={quickSwitcherOpen} />
	<QuickAddDialog
		bind:open={quickOpen}
		defaultTitle={quickAddPrefill?.title ?? ''}
		defaultDescription={followUpOverride ? '' : (quickAddPrefill?.description ?? '')}
		defaultProjectId={quickAddProjectId}
		defaultLabelIds={followUpOverride ? followUpOverride.labelIds : quickAddDefaults.labelIds}
		defaultDueDate={followUpOverride ? '' : quickAddPrefill?.dueDate ?? quickAddDefaults.dueDate}
		defaultPriority={followUpOverride?.priority ?? 'no-priority'}
		defaultDayPart={followUpOverride?.dayPart ?? quickAddPrefill?.dayPart ?? 'none'}
		defaultParentId={quickAddParent.id}
		defaultParentTitle={quickAddParent.title}
		defaultSectionId={followUpOverride?.sectionId ?? null}
		defaultBug={quickBug}
		onSubmit={onQuickSubmit}
	/>
	{#if groupSnapshot}
		<QuickAddDialog
			bind:open={groupOpen}
			defaultProjectId={groupSnapshot.defaultProjectId}
			defaultSectionId={groupSnapshot.defaultSectionId}
			wrap={{ tasks: groupSnapshot.tasks, warning: groupSnapshot.warning }}
			onSubmit={onGroupSubmit}
		/>
	{/if}
	<BulkMoveDialog
		bind:open={bulkMoveOpen}
		count={taskSelectionStore.count}
		onMove={onBulkMoveSubmit}
	/>
	<ConfirmDestructiveDialog
		bind:open={updateWarningOpen}
		variant="default"
		title={$t('updates.banner.install')}
		description={$t('settings.updates.restartWarning')}
		confirmLabel={$t('settings.updates.available.installAndRestart')}
		onConfirm={() => updaterStore.install()}
	/>
	<SelectionActionBar
		onGroup={onGroupRequest}
		onMove={onBulkMoveRequest}
		onSetPriority={onBulkSetPriority}
		busy={groupBusy || bulkBusy}
	/>
	{#if !quickAddHidden && !taskSelectionStore.mode}
		{#if bugButtonEnabled}
			<button
				onclick={onBugAdd}
				class="fixed bottom-[calc(5.75rem+env(safe-area-inset-bottom))] right-6 z-50 flex h-14 w-14 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg active:scale-95 transition-transform md:hidden"
				aria-label={$t('project.createBugAriaLabel')}
				title={$t('project.createBugAriaLabel')}
			>
				<BugIcon class="h-7 w-7" />
			</button>
		{/if}
		<button
			onclick={fabClick}
			onpointerdown={fabPointerDown}
			onpointerup={fabPointerCancel}
			onpointerleave={fabPointerCancel}
			oncontextmenu={(e) => e.preventDefault()}
			class="fixed bottom-[calc(1.5rem+env(safe-area-inset-bottom))] right-6 z-50 flex h-14 w-14 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg active:scale-95 transition-transform md:hidden"
			aria-label={$t('topbar.quickAdd')}
		>
			<PlusIcon class="h-7 w-7" />
		</button>
	{/if}
	<Sheet.Root bind:open={templateSheetOpen}>
		<Sheet.Content side="bottom" class="max-h-[70vh] overflow-y-auto rounded-t-lg p-3 md:hidden">
			<Sheet.Header class="px-2 pb-1 pt-0">
				<Sheet.Title>{$t('topbar.quickAddMenu')}</Sheet.Title>
			</Sheet.Header>
			<div class="flex flex-col gap-1 pb-4 pt-2">
				<button
					type="button"
					onclick={() => {
						templateSheetOpen = false;
						onQuickAdd();
					}}
					class="flex items-center gap-3 rounded-md px-3 py-3 text-left text-sm transition-colors hover:bg-accent"
				>
					<PlusIcon class="size-4" />
					{$t('topbar.newTask')}
				</button>
				{#if templatesStore.items.length > 0}
					<div class="mt-1 flex items-center gap-2 px-3 pb-1 text-xs font-medium text-muted-foreground">
						<CardsIcon class="size-3.5" />
						{$t('topbar.fromTemplate')}
					</div>
					{#each templatesStore.items as template (template.id)}
						<button
							type="button"
							onclick={() => onPickTemplate(template.id)}
							class="flex items-center gap-3 rounded-md px-3 py-3 text-left text-sm transition-colors hover:bg-accent"
						>
							<span class="flex-1 truncate">{template.name}</span>
						</button>
					{/each}
				{:else}
					<p class="px-3 py-2 text-xs text-muted-foreground">{$t('settings.templates.empty')}</p>
				{/if}
			</div>
		</Sheet.Content>
	</Sheet.Root>
	<ProjectPickerDialog bind:open={projectPickerOpen} onSelect={onProjectPicked} />
{/if}
