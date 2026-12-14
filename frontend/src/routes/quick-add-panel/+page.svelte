<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { cleanLinksOnPaste } from '$lib/actions/cleanLinksOnPaste';
	import CaretUpDownIcon from 'phosphor-svelte/lib/CaretUpDown';
	import ClipboardTextIcon from 'phosphor-svelte/lib/ClipboardText';
	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import SpinnerIcon from 'phosphor-svelte/lib/Spinner';
	import XIcon from 'phosphor-svelte/lib/X';
	import SparkleIcon from 'phosphor-svelte/lib/Sparkle';
	import { setApiClient } from '$lib/api/client';
	import { linkPreview } from '$lib/api/endpoints/linkPreview';
	import { loadPublicConfig } from '$lib/api/publicConfig';
	import { config as configApi } from '$lib/api/endpoints/config';
	import type { ConfigResponse, Project, Task } from '$lib/api/types';
	import DestinationPicker from '$lib/components/task/DestinationPicker.svelte';
	import {
		readRecentItems,
		recentItemsWorkspaceKey,
		taskToRecentEntry,
		visitRecentItemInStorage
	} from '$lib/stores/recentItems.svelte';
	import type { RecentEntry } from '$lib/utils/quickSwitcher';
	import { isProjectVisible } from '$lib/utils/visibility';
	import { isSupportedLocale, setLocale, t } from '$lib/i18n';
	import { loadServerUrl, normalizeServerUrl } from '$lib/native/serverUrl';
	import { tauriDesktopIpc } from '$lib/native/desktopIpc';
	import { tauriQuickAddIpc } from '$lib/native/quickAddIpc';
	import { tauriShareIpc } from '$lib/native/shareIpc';
	import { connectPanel, type PanelConnection } from '$lib/desktop/panelConnection';
	import { createQuickAddPanel } from '$lib/desktop/quickAddPanel.svelte';
	import { createPanelSaver } from '$lib/desktop/quickAddPanel';
	import {
		groupPanelProjects,
		loadPanelRecentTasks,
		loadPanelTodayProjects,
		type DestinationGroup,
		type DestinationItem
	} from '$lib/desktop/panelDestinations';
	import { createShareCapture } from '$lib/desktop/shareCapture';
	import { createShareInbox } from '$lib/desktop/shareInbox';
	import { quickAddSuggestionText } from '$lib/utils/quickAddDraft';
	import { resolveProjectSuggestion } from '$lib/utils/projectSuggestions';
	import { kickReplay } from '$lib/offline';

	let connection: PanelConnection | null = null;
	let workspace = $state.raw<ConfigResponse | null>(null);
	let history = $state.raw<RecentEntry[]>([]);
	let todayProjectIds = $state.raw<number[]>([]);
	let recentTasks = $state.raw<Task[]>([]);
	let selectedParent = $state.raw<Task | null>(null);
	let destinationsRequest = 0;
	let opening = false;
	let signIn = $state(false);
	let titleEl: HTMLTextAreaElement | undefined = $state();
	let descriptionEl: HTMLTextAreaElement | undefined = $state();
	let dragging = $state(false);
	// GET /api/config capability. An older server omits it, so no preview call.
	let previewCapable = $state(false);
	let destinationOpen = $state(false);
	let destinationButton = $state<HTMLButtonElement | null>(null);

	const saveDraft = createPanelSaver({
		getClient: () => {
			if (!connection) throw new Error('quick add panel is not connected');
			return connection.client;
		},
		getSubmitOptions: () => ({
			labels: workspace?.labels ?? [],
			projects,
			projectRules,
			onCreated: (task) => {
				if (connection) {
					visitRecentItemInStorage(
						recentItemsWorkspaceKey(connection.baseUrl, connection.userId),
						taskToRecentEntry(task)
					);
				}
			}
		}),
		// One lease-gated drain through the shared replay engine, never a loop.
		onQueued: () => kickReplay()
	});

	const shareInbox = createShareInbox();

	const panel = createQuickAddPanel({
		readClipboard: () => tauriQuickAddIpc.readClipboard(),
		save: saveDraft,
		hide: hidePanel,
		preview: {
			enabled: () => previewCapable && workspace?.appSettings?.linkTitles?.enabled === true,
			request: (url) => {
				if (!connection) throw new Error('quick add panel is not connected');
				return linkPreview.preview(connection.client, url);
			}
		},
		shares: {
			saved: (identifier) => shareInbox.remove(identifier),
			dismissed: (identifier) => shareInbox.remove(identifier),
			next: () => shareInbox.first()
		}
	});

	// The panel window is the only Share consumer. The queue survives a quit;
	// the shell keeps each envelope claimed until this controller acknowledges it.
	const shareCapture = createShareCapture({
		ipc: tauriShareIpc,
		inbox: shareInbox,
		offer: (record) => panel.receiveShared(record),
		onError: (error) => console.warn('quick-add panel: share handoff failed', error)
	});

	const projects = $derived(
		(workspace?.projects ?? []).filter(
			(project) => project.status !== 'completed' && isProjectVisible(project, publicView)
		)
	);
	const publicView = $derived(workspace?.settings?.publicView ?? false);
	const projectRules = $derived(workspace?.appSettings?.projectSuggestions ?? []);
	const projectGroups = $derived(groupPanelProjects(projects, history, todayProjectIds));
	const parent = $derived(panel.draft.parentId === selectedParent?.id ? selectedParent : null);
	const destination = $derived(
		resolveProjectSuggestion(projectRules, quickAddSuggestionText(panel.draft), projects, {
			choice: panel.draft.projectId
		})
	);
	const destinationValue = $derived(
		parent
			? `task:${parent.id}`
			: destination.projectId === null
				? ''
				: String(destination.projectId)
	);
	const suggested = $derived(!destination.explicit && destination.projectId !== null);

	// Recent projects on Today carry the marker in their row text, so the row
	// reads the same as it did in the closed button and a search for "today"
	// finds it. The Today group needs no marker.
	function projectDestination(project: Project, markToday: boolean): DestinationItem {
		return {
			value: String(project.id),
			title:
				markToday && todayProjectIds.includes(project.id)
					? $t('quickAddPanel.recentProjectOnToday', { values: { title: project.title } })
					: project.title
		};
	}

	const destinationLabel = $derived.by(() => {
		if (parent) return parent.title;
		if (destination.projectId === null) return $t('nav.inbox');
		const project = projects.find((item) => item.id === destination.projectId);
		return project ? projectDestination(project, true).title : $t('nav.inbox');
	});

	const destinationGroups = $derived.by<DestinationGroup[]>(() => {
		const inbox: DestinationItem[] = [{ value: '', title: $t('nav.inbox') }];
		// A parent chosen for this draft stays reachable even when it is not one of
		// the recent tasks offered below.
		if (parent && !recentTasks.some((task) => task.id === parent.id)) {
			inbox.push({ value: `task:${parent.id}`, title: parent.title });
		}
		const groups: DestinationGroup[] = [{ id: 'inbox', label: '', items: inbox }];
		if (projectGroups.recent.length) {
			groups.push({
				id: 'recent-projects',
				label: $t('quickAddPanel.recentProjects'),
				items: projectGroups.recent.map((project) => projectDestination(project, true))
			});
		}
		if (recentTasks.length) {
			groups.push({
				id: 'recent-tasks',
				label: $t('quickAddPanel.recentTasks'),
				items: recentTasks.map((task) => ({
					value: `task:${task.id}`,
					title: task.title
				}))
			});
		}
		if (projectGroups.today.length) {
			groups.push({
				id: 'today-projects',
				label: $t('quickAddPanel.todayProjects'),
				items: projectGroups.today.map((project) => projectDestination(project, false))
			});
		}
		if (projectGroups.other.length) {
			groups.push({
				id: 'other-projects',
				label: $t('quickAddPanel.otherProjects'),
				items: projectGroups.other.map((project) => projectDestination(project, false))
			});
		}
		return groups;
	});

	function clearWorkspace(): void {
		workspace = null;
		history = [];
		todayProjectIds = [];
		recentTasks = [];
		selectedParent = null;
		panel.chooseProject(undefined);
		previewCapable = false;
		panel.cancelPreview();
	}

	async function refreshDestinations(ready: PanelConnection): Promise<void> {
		const request = ++destinationsRequest;
		const isCurrent = () => connection === ready && request === destinationsRequest;
		const opened = readRecentItems(recentItemsWorkspaceKey(ready.baseUrl, ready.userId));
		history = opened;
		try {
			const cfg = await configApi.get(ready.client);
			if (!isCurrent()) return;
			if (workspace?.userState?.activeContextId !== cfg.userState?.activeContextId) {
				todayProjectIds = [];
			}
			if (cfg.settings?.publicView && !publicView) {
				recentTasks = [];
				selectedParent = null;
				panel.chooseProject(undefined);
			}
			workspace = cfg;
			const locale = cfg.settings?.locale;
			if (isSupportedLocale(locale)) setLocale(locale);
			panel.refreshPreview();
		} catch (error) {
			console.warn('quick-add panel: workspace unavailable', error);
		}
		if (!isCurrent() || !workspace) return;
		const cfg = workspace;
		// Independent reads: failure to load Today must not hide the recent tasks.
		await Promise.all([
			loadPanelTodayProjects(ready.client, cfg.userState?.activeContextId ?? undefined)
				.then((ids) => {
					if (isCurrent()) todayProjectIds = ids;
				})
				.catch(() => {
					if (isCurrent()) todayProjectIds = [];
				}),
			loadPanelRecentTasks(ready.client, opened, cfg.projects, publicView).then((tasks) => {
				if (isCurrent()) recentTasks = tasks;
			})
		]);
	}

	/**
	 * Preview is gated by `capabilities.linkPreview` from the public config. A
	 * server without it is never asked, and an unreachable config leaves the
	 * panel working with the link as typed.
	 */
	async function refreshPreviewCapability(): Promise<void> {
		const config = await loadPublicConfig();
		previewCapable = config?.capabilities?.linkPreview === true;
		panel.refreshPreview();
	}

	async function ensureConnection(): Promise<PanelConnection | null> {
		const stored = await loadServerUrl();
		if (!stored) {
			connection = null;
			clearWorkspace();
			signIn = true;
			return null;
		}
		if (connection) {
			const status = await tauriDesktopIpc.sessionStatus();
			const sameUser = status.user?.id === connection.userId;
			const sameInstance = normalizeServerUrl(stored) === connection.baseUrl;
			if (status.state !== 'anonymous' && sameUser && sameInstance) {
				signIn = false;
				return connection;
			}
			connection = null;
			clearWorkspace();
		}
		try {
			connection = await connectPanel({ ipc: tauriDesktopIpc, baseUrl: stored });
		} catch (error) {
			console.warn('quick-add panel: connect failed', error);
			connection = null;
		}
		signIn = connection === null;
		if (!connection) return null;
		setApiClient(connection.client);
		void refreshPreviewCapability();
		return connection;
	}

	async function hidePanel(): Promise<void> {
		panel.cancelPreview();
		try {
			await tauriQuickAddIpc.hidePanel();
		} catch (error) {
			console.warn('quick-add panel: hide failed', error);
		}
	}

	async function openFlow(): Promise<void> {
		if (opening) return;
		opening = true;
		// Every open starts in the draft, never in a picker left from last time.
		destinationOpen = false;
		try {
			// A Share may have arrived while the panel was hidden; claim it before
			// the user sees the draft. This never opens or resets the panel.
			void shareCapture.sync();
			const paste = await tauriQuickAddIpc.takePaste();
			const ready = await ensureConnection();
			if (ready) void refreshDestinations(ready);
			await tick();
			autoGrow(titleEl);
			autoGrow(descriptionEl);
			focusTitle();
			if (paste && ready) {
				await panel.paste();
			}
		} finally {
			opening = false;
		}
	}

	function focusTitle(): void {
		if (!titleEl) return;
		titleEl.focus();
		const end = titleEl.value.length;
		titleEl.setSelectionRange(end, end);
	}

	function autoGrow(element: HTMLTextAreaElement | undefined): void {
		if (!element) return;
		element.style.height = 'auto';
		element.style.height = `${element.scrollHeight}px`;
	}

	// Link metadata, a Share or a paste can replace the draft after the fields
	// were measured, so their height follows the text and not only the typing.
	$effect(() => {
		void panel.draft.title;
		autoGrow(titleEl);
	});

	$effect(() => {
		void panel.draft.description;
		autoGrow(descriptionEl);
	});

	function onKeydown(event: KeyboardEvent): void {
		if (event.key === 'Escape') {
			event.preventDefault();
			// The picker owns Escape while it is open; only the panel hides otherwise.
			if (destinationOpen) {
				void closeDestinationPicker();
				return;
			}
			void hidePanel();
			return;
		}
		if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
			event.preventDefault();
			void panel.submit();
			return;
		}
		if ((event.metaKey || event.ctrlKey) && (event.key === 'v' || event.key === 'V')) {
			const target = event.target as HTMLElement | null;
			const editing =
				target !== null && (target.tagName === 'TEXTAREA' || target.tagName === 'INPUT');
			// Inside a field the webview's own paste keeps the cursor and undo stack.
			if (editing) return;
			event.preventDefault();
			void panel.paste();
		}
	}

	function onDragOver(event: DragEvent): void {
		event.preventDefault();
		dragging = true;
	}

	function onDragLeave(): void {
		dragging = false;
	}

	function onDrop(event: DragEvent): void {
		event.preventDefault();
		dragging = false;
		const transfer = event.dataTransfer;
		if (!transfer) return;
		const text =
			transfer.getData('text/uri-list') ||
			transfer.getData('text/plain') ||
			transfer.getData('text/html');
		if (text.trim()) panel.applyText(text);
	}

	function onDestinationChange(value: string): void {
		if (value.startsWith('task:')) {
			const task = recentTasks.find((task) => `task:${task.id}` === value);
			if (task) {
				selectedParent = task;
				panel.chooseParent(task.id, task.projectId);
			}
			return;
		}
		selectedParent = null;
		panel.chooseProject(value === '' ? null : Number(value));
	}

	function openDestinationPicker(): void {
		if (destinationOpen) return;
		destinationOpen = true;
	}

	async function closeDestinationPicker(restoreFocus = true): Promise<void> {
		destinationOpen = false;
		if (!restoreFocus) return;
		await tick();
		destinationButton?.focus();
	}

	function selectDestination(value: string): void {
		destinationOpen = false;
		onDestinationChange(value);
		// Capture continues where it left off: a chosen destination returns the
		// caret to the title instead of leaving it on the closed picker.
		void tick().then(() => focusTitle());
	}

	onMount(() => {
		let disposed = false;
		let stop: (() => void) | null = null;
		let stopShare: (() => void) | null = null;
		void (async () => {
			try {
				// Restore what a previous run already accepted but the user has not
				// acted on. This runs while the window is hidden, so a Share never
				// needs the main window or a visible panel.
				for (const record of shareInbox.list()) panel.receiveShared(record);
				stopShare = await tauriShareIpc.listen(() => {
					void shareCapture.sync();
				});
				void shareCapture.sync();
				stop = await tauriQuickAddIpc.listenOpen(() => {
					void openFlow();
				});
				const status = await tauriQuickAddIpc.panelStatus();
				// A press before the listener was attached still needs to open the
				// panel; a hidden window must stay idle and must not touch the clipboard.
				if (!disposed && status.visible) void openFlow();
			} catch (error) {
				console.warn('quick-add panel: listener failed', error);
			}
		})();
		return () => {
			disposed = true;
			stop?.();
			stopShare?.();
			panel.cancelPreview();
		};
	});
</script>

<svelte:window onkeydown={onKeydown} />

<div
	class="relative flex h-screen flex-col overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-2xl"
	class:ring-2={dragging}
	class:ring-primary={dragging}
	role="group"
	aria-label={$t('quickAddPanel.title')}
	ondragover={onDragOver}
	ondragleave={onDragLeave}
	ondrop={onDrop}
	data-testid="quick-add-panel"
>
	<header class="flex shrink-0 items-center justify-between px-4 pt-3 pb-1">
		<div class="flex items-center gap-2">
			<span class="text-[11px] font-semibold tracking-wide text-muted-foreground uppercase"
				>{$t('quickAddPanel.title')}</span
			>
			{#if signIn}
				<span class="text-[11px] text-muted-foreground">{$t('quickAddPanel.signIn')}</span>
			{:else if panel.previewLoading}
				<span
					role="status"
					aria-live="polite"
					data-testid="quick-add-panel-preview-loading"
					class="inline-flex items-center gap-1 text-[11px] text-muted-foreground"
				>
					<SpinnerIcon class="size-3 animate-spin" aria-hidden="true" />
					{$t('dialog.quickAdd.fetchingLinkPreview')}
				</span>
			{/if}
		</div>
		<button
			type="button"
			onclick={() => void hidePanel()}
			aria-label={$t('quickAddPanel.close')}
			title={$t('quickAddPanel.close')}
			class="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground/70 transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
		>
			<XIcon class="size-3.5" weight="bold" />
		</button>
	</header>

	{#if signIn}
		<div class="flex flex-1 items-center justify-center px-6 text-sm text-muted-foreground">
			{$t('quickAddPanel.signIn')}
		</div>
	{:else}
		<div class="min-h-0 flex-1 overflow-y-auto px-4">
			<textarea
				bind:this={titleEl}
				value={panel.draft.title}
				use:cleanLinksOnPaste
				data-testid="quick-add-panel-title"
				oninput={(event) => {
					panel.setTitle(event.currentTarget.value);
					autoGrow(event.currentTarget);
				}}
				placeholder={$t('quickAddPanel.titlePlaceholder')}
				aria-label={$t('quickAddPanel.titlePlaceholder')}
				rows="1"
				class="block w-full resize-none overflow-hidden bg-transparent text-lg leading-tight font-medium break-words outline-none placeholder:text-muted-foreground/70"
			></textarea>
			<textarea
				bind:this={descriptionEl}
				value={panel.draft.description}
				use:cleanLinksOnPaste
				oninput={(event) => {
					panel.setDescription(event.currentTarget.value);
					autoGrow(event.currentTarget);
				}}
				placeholder={$t('quickAddPanel.descriptionPlaceholder')}
				aria-label={$t('quickAddPanel.descriptionPlaceholder')}
				rows="1"
				class="mt-1.5 block w-full resize-none overflow-hidden bg-transparent text-sm leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/60"
			></textarea>
		</div>

		{#if panel.notice}
			{@const notice = panel.notice}
			<div
				role="status"
				class="mx-4 mb-1 flex shrink-0 flex-wrap items-center gap-2 rounded-md border border-border bg-muted/50 px-2.5 py-1.5 text-xs text-muted-foreground"
				data-testid="quick-add-panel-notice"
			>
				{#if notice.kind === 'empty'}
					<span class="flex-1">{$t('quickAddPanel.pasteEmpty')}</span>
				{:else if notice.kind === 'unsupported'}
					<span class="flex-1">{$t('quickAddPanel.pasteUnsupported')}</span>
				{:else if notice.kind === 'emptyDraft'}
					<span class="flex-1">{$t('quickAddPanel.nothingToAdd')}</span>
				{:else if notice.kind === 'queued'}
					<span class="flex-1">{$t('quickAddPanel.offlineQueued')}</span>
				{:else if notice.kind === 'error'}
					<span class="flex-1">
						{notice.code === 'offline_unsupported'
							? $t('quickAddPanel.offlineUnavailable')
							: $t('quickAddPanel.saveFailed')}
					</span>
				{:else if notice.kind === 'choice'}
					<span class="flex-1">{$t('quickAddPanel.pasteNeedsChoice')}</span>
					<button
						type="button"
						onclick={() => panel.replaceWithPending()}
						class="rounded border border-border px-2 py-0.5 font-medium text-foreground transition-colors hover:bg-accent"
						data-testid="quick-add-panel-replace"
					>
						{$t('quickAddPanel.replaceDraft')}
					</button>
					<button
						type="button"
						onclick={() => panel.keepDraft()}
						class="rounded px-2 py-0.5 font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
						data-testid="quick-add-panel-keep"
					>
						{$t('quickAddPanel.keepDraft')}
					</button>
				{:else if notice.kind === 'shareChoice'}
					<span class="flex-1">{$t('quickAddPanel.shareNeedsChoice')}</span>
					<button
						type="button"
						onclick={() => panel.replaceWithShared()}
						class="rounded border border-border px-2 py-0.5 font-medium text-foreground transition-colors hover:bg-accent"
						data-testid="quick-add-panel-use-share"
					>
						{$t('quickAddPanel.useShared')}
					</button>
					<button
						type="button"
						onclick={() => panel.keepShared()}
						class="rounded px-2 py-0.5 font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
						data-testid="quick-add-panel-keep-share"
					>
						{$t('quickAddPanel.keepDraft')}
					</button>
				{/if}
			</div>
		{/if}

		<footer class="flex shrink-0 items-center gap-2 border-t border-border px-4 py-2.5">
			<button
				type="button"
				onclick={() => void panel.paste()}
				title={$t('quickAddPanel.pasteHint')}
				class="inline-flex h-8 items-center gap-1.5 rounded-md border border-border bg-background px-2.5 text-xs font-medium transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
			>
				<ClipboardTextIcon class="size-3.5" />
				{$t('quickAddPanel.paste')}
			</button>

			<div class="flex min-w-0 items-center gap-1.5">
				<button
					bind:this={destinationButton}
					type="button"
					onclick={openDestinationPicker}
					aria-label={$t('quickAddPanel.destination')}
					aria-haspopup="listbox"
					aria-expanded={destinationOpen}
					data-testid="quick-add-panel-destination"
					class="inline-flex h-8 max-w-[14rem] min-w-0 items-center gap-1 rounded-md border border-border bg-background px-2 text-xs font-medium transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
				>
					<span class="truncate">{destinationLabel}</span>
					<CaretUpDownIcon class="size-3 shrink-0 text-muted-foreground" />
				</button>
				{#if suggested}
					<span
						class="inline-flex items-center gap-0.5 text-[11px] font-medium text-primary"
						title={$t('quickAddPanel.suggestedHint')}
					>
						<SparkleIcon class="size-3" weight="fill" />
						{$t('quickAddPanel.suggested')}
					</span>
				{/if}
			</div>

			<span class="ml-auto hidden text-[11px] text-muted-foreground sm:block">
				{$t('quickAddPanel.hint')}
			</span>

			<button
				type="button"
				onclick={() => void panel.submit()}
				disabled={panel.busy || !panel.hasContent}
				class="inline-flex h-8 items-center gap-1.5 rounded-md bg-primary px-3 text-xs font-semibold text-primary-foreground transition-opacity hover:opacity-90 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none disabled:opacity-50"
				data-testid="quick-add-panel-submit"
			>
				<PlusIcon class="size-3.5" weight="bold" />
				{$t('quickAddPanel.add')}
			</button>
		</footer>
	{/if}

	{#if destinationOpen}
		<!-- The picker covers the whole card: the window is only 248 points tall,
		     so an anchored popover would be clipped. -->
		<div class="absolute inset-0 z-10 bg-popover">
			<DestinationPicker
				groups={destinationGroups}
				selected={destinationValue}
				onselect={selectDestination}
				onclose={() => void closeDestinationPicker()}
			/>
		</div>
	{/if}
</div>

<style>
	:global(html),
	:global(body) {
		background: transparent;
	}
</style>
