import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import type { LinkPreviewResponse, Project } from '$lib/api/types';
import { recentItemsStore, recentItemsWorkspaceKey } from '$lib/stores/recentItems.svelte';
import { PREVIEW_DEBOUNCE_MS } from '$lib/utils/linkPreview';
import Panel from './+page.svelte';

const native = vi.hoisted(() => ({
	connect: vi.fn(),
	listenOpen: vi.fn(),
	hidePanel: vi.fn(),
	readClipboard: vi.fn(),
	loadPublicConfig: vi.fn<() => Promise<unknown>>(async () => null)
}));
vi.mock('$lib/desktop/panelConnection', () => ({ connectPanel: native.connect }));
vi.mock('$lib/api/publicConfig', () => ({ loadPublicConfig: native.loadPublicConfig }));
vi.mock('$lib/native/serverUrl', () => ({
	loadServerUrl: async () => 'https://workspace.example',
	normalizeServerUrl: (url: string) => url
}));
vi.mock('$lib/native/desktopIpc', () => ({
	tauriDesktopIpc: { sessionStatus: async () => ({ state: 'authenticated', user: { id: 7 } }) }
}));
vi.mock('$lib/native/quickAddIpc', () => ({
	tauriQuickAddIpc: {
		listenOpen: native.listenOpen,
		panelStatus: async () => ({ visible: true }),
		takePaste: async () => false,
		readClipboard: native.readClipboard,
		hidePanel: native.hidePanel
	}
}));
vi.mock('$lib/native/shareIpc', () => ({
	tauriShareIpc: { listen: async () => () => {}, takePending: async () => [] }
}));

const instance = 'https://workspace.example';
const project = (id: number, status: Project['status'] = 'open') => ({
	id,
	title: `Project ${id}`,
	status
});
const task = (id: number, projectId: number | null, inboxId: number | null = null) => ({
	id,
	projectId,
	inboxId,
	title: `Task ${id}`,
	status: 'open',
	parentId: null
});
const page = (items: unknown[], total = items.length) => ({ items, total, limit: 1, offset: 0 });
const group = (name: string) => screen.findByRole('group', { name });

function labels(elements: HTMLElement[]) {
	return elements.map((element) => element.textContent?.replace(/\s+/g, ' ').trim());
}
function optionLabels(group: HTMLElement) {
	return labels(within(group).getAllByRole('option'));
}
function allOptionLabels() {
	return labels(screen.getAllByRole('option'));
}

async function openPicker(): Promise<HTMLElement> {
	await fireEvent.click(screen.getByTestId('quick-add-panel-destination'));
	return screen.findByRole('combobox', { name: 'Search projects and tasks...' });
}

afterEach(() => {
	vi.useRealTimers();
	recentItemsStore.clear();
	recentItemsStore.useStorageKey('turboist:recentItems');
	vi.clearAllMocks();
	native.loadPublicConfig.mockResolvedValue(null);
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

it('searches destinations, keeps recent and Today groups, and creates a subtask', async () => {
	const storage = new Map<string, string>();
	vi.stubGlobal('localStorage', {
		getItem: (key: string) => storage.get(key) ?? null,
		setItem: (key: string, value: string) => storage.set(key, value)
	});
	const historyKey = recentItemsWorkspaceKey(instance, 7);
	recentItemsStore.useStorageKey(historyKey);
	for (const id of [1, 2, 3, 4, 5]) {
		recentItemsStore.visit({ kind: 'project', id, title: `Old project ${id}`, labels: [] });
	}
	for (const id of [11, 12, 13, 14, 15]) {
		recentItemsStore.visit({ kind: 'task', id, title: `Old task ${id}`, labels: [] });
	}
	let onOpen = () => {};
	native.listenOpen.mockImplementation(async (callback: () => void) => {
		onOpen = callback;
		return () => {};
	});
	const requests = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
		const url = new URL(String(input));
		const { pathname } = url;
		let body: unknown;
		if (pathname === '/api/v1/config') {
			body = {
				projects: [1, 2, 3, 4, 6].map((id) => project(id)).concat(project(5, 'completed')),
				labels: [],
				settings: { locale: 'en' },
				userState: { activeContextId: 8 }
			};
		} else if (pathname === '/api/v1/tasks/today') {
			expect(url.searchParams.get('contextId')).toBe('8');
			const offset = url.searchParams.get('offset');
			body = {
				today: page([task(90, offset ? 6 : 4)], 2),
				overdue: page([]),
				completedToday: page([])
			};
		} else if (pathname.endsWith('/subtasks') && init?.method === 'POST') {
			body = task(99, 4);
		} else {
			const id = Number(pathname.split('/').at(-1));
			if (id === 15) return new Response(null, { status: 404 });
			body = id === 14 ? task(id, null, 9) : task(id, 4);
		}
		return Response.json(body);
	});
	const client = new ApiClient({
		baseUrl: instance,
		fetchImpl: requests,
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {}
	});
	native.connect.mockResolvedValue({ client, baseUrl: instance, userId: 7 });
	render(Panel);

	// The panel focuses the title once the open flow settles; only then does the
	// footer accept a click.
	await vi.waitFor(() => expect(screen.getByTestId('quick-add-panel-title')).toHaveFocus());
	const destination = screen.getByTestId('quick-add-panel-destination');
	expect(destination).toHaveTextContent('Inbox');

	const search = await openPicker();
	expect(search).toHaveFocus();
	expect(optionLabels(await group('Projects on Today'))).toEqual(['Project 6']);
	expect(optionLabels(await group('Recent projects'))).toEqual([
		'Project 4 · Today',
		'Project 3',
		'Project 2'
	]);
	expect(optionLabels(await group('Recent tasks — add as a subtask'))).toEqual([
		'Task 13',
		'Task 12',
		'Task 11'
	]);
	expect(optionLabels(await group('Other projects'))).toEqual(['Project 1']);
	expect(screen.getByRole('option', { name: 'Inbox' })).toHaveAttribute('aria-selected', 'true');

	await fireEvent.input(search, { target: { value: 'task 13' } });
	expect(allOptionLabels()).toEqual(['Task 13']);
	await fireEvent.input(search, { target: { value: 'nothing here' } });
	expect(screen.getByText('No matches')).toBeInTheDocument();
	await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));
	expect(allOptionLabels()).toContain('Project 1');

	// Escape leaves the picker without closing the panel.
	await fireEvent.keyDown(search, { key: 'Escape' });
	expect(native.hidePanel).not.toHaveBeenCalled();
	expect(screen.queryByRole('combobox')).not.toBeInTheDocument();

	recentItemsStore.visit({ kind: 'project', id: 1, title: 'Project 1', labels: [] });
	onOpen();
	await vi.waitFor(() => expect(destination).toHaveTextContent('Inbox'));
	await openPicker();
	await vi.waitFor(() =>
		expect(optionLabels(screen.getByRole('group', { name: 'Recent projects' }))).toEqual([
			'Project 1',
			'Project 4 · Today',
			'Project 3'
		])
	);

	await fireEvent.click(screen.getByRole('option', { name: 'Task 13' }));
	expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
	expect(destination).toHaveTextContent('Task 13');
	await fireEvent.input(screen.getByTestId('quick-add-panel-title'), {
		target: { value: 'New child' }
	});
	await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
	await vi.waitFor(() => expect(native.hidePanel).toHaveBeenCalledOnce());
	expect(requests).toHaveBeenCalledWith(
		`${instance}/api/v1/tasks/13/subtasks`,
		expect.objectContaining({ method: 'POST' })
	);
});

it('grows the fields when a paste replaces the draft', async () => {
	// jsdom has no layout; the scroll height stands in for the rendered text and
	// only changes when the field is measured again.
	vi.spyOn(HTMLTextAreaElement.prototype, 'scrollHeight', 'get').mockImplementation(
		function (this: HTMLTextAreaElement) {
			return this.value.length * 2;
		}
	);
	const headline =
		'Article about reviewing code: a long headline that wraps over several lines';
	native.readClipboard.mockResolvedValue({ kind: 'text', text: headline });
	const client = new ApiClient({
		baseUrl: instance,
		fetchImpl: async (input: RequestInfo | URL) => {
			const { pathname } = new URL(String(input));
			if (pathname === '/api/v1/config') return Response.json({ projects: [], labels: [] });
			return Response.json({ today: page([]), overdue: page([]), completedToday: page([]) });
		},
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {}
	});
	native.connect.mockResolvedValue({ client, baseUrl: instance, userId: 7 });
	render(Panel);

	const title = screen.getByTestId('quick-add-panel-title') as HTMLTextAreaElement;
	await vi.waitFor(() => expect(title).toHaveFocus());
	await fireEvent.click(screen.getByRole('button', { name: 'Paste' }));

	await vi.waitFor(() => expect(title.value).toBe(headline));
	await vi.waitFor(() => expect(title.style.height).toBe(`${headline.length * 2}px`));
});

function deferred<T>(): { promise: Promise<T>; resolve: (value: T) => void } {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => {
		resolve = done;
	});
	return { promise, resolve };
}

async function setupPreviewPanel(options: {
	linkTitlesEnabled: boolean;
	previewCapable?: boolean;
	onPreview?: () => Promise<Response>;
}) {
	native.loadPublicConfig.mockResolvedValue(
		options.previewCapable === false ? null : { capabilities: { linkPreview: true } }
	);
	let configLoaded!: () => void;
	const configReady = new Promise<void>((resolve) => {
		configLoaded = resolve;
	});
	const previewCalls: string[] = [];
	const createdTasks: { title: string; description?: string }[] = [];
	const requests = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
		const { pathname } = new URL(String(input));
		if (pathname === '/api/v1/config') {
			queueMicrotask(configLoaded);
			return Response.json({
				projects: [],
				labels: [],
				settings: { locale: 'en' },
				appSettings: { linkTitles: { enabled: options.linkTitlesEnabled } }
			});
		}
		if (pathname === '/api/v1/link-preview') {
			const body = JSON.parse(String(init?.body ?? '{}')) as { url: string };
			previewCalls.push(body.url);
			if (options.onPreview) return options.onPreview();
			const reply: LinkPreviewResponse = {
				url: body.url,
				title: 'Fetched article',
				description: 'Article summary',
				fallback: false
			};
			return Response.json(reply);
		}
		if (pathname === '/api/v1/inbox/tasks' && init?.method === 'POST') {
			const body = JSON.parse(String(init.body ?? '{}')) as {
				title: string;
				description?: string;
			};
			createdTasks.push(body);
			return Response.json(task(42, null, 1));
		}
		return Response.json({ today: page([]), overdue: page([]), completedToday: page([]) });
	});
	const client = new ApiClient({
		baseUrl: instance,
		fetchImpl: requests,
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {}
	});
	native.connect.mockResolvedValue({ client, baseUrl: instance, userId: 7 });
	render(Panel);

	const title = screen.getByTestId('quick-add-panel-title') as HTMLTextAreaElement;
	await vi.waitFor(() => expect(title).toHaveFocus());
	await configReady;
	await tick();
	return { title, previewCalls, createdTasks };
}

it('skips link preview when workspace linkTitles setting is disabled', async () => {
	const { title, previewCalls } = await setupPreviewPanel({
		linkTitlesEnabled: false,
		previewCapable: true
	});
	vi.useFakeTimers();

	await fireEvent.input(title, { target: { value: 'https://example.com/article' } });
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 2);
	await tick();

	expect(previewCalls).toEqual([]);
	expect(screen.queryByTestId('quick-add-panel-preview-loading')).not.toBeInTheDocument();
	expect(title.value).toBe('https://example.com/article');
});

it('shows a loading indicator while preview is in flight and clears it on settlement', async () => {
	const link = 'https://example.com/article';
	const pending = deferred<Response>();
	const { title, previewCalls } = await setupPreviewPanel({
		linkTitlesEnabled: true,
		onPreview: () => pending.promise
	});
	vi.useFakeTimers();

	await fireEvent.input(title, { target: { value: link } });
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
	await tick();
	expect(screen.queryByTestId('quick-add-panel-preview-loading')).not.toBeInTheDocument();

	await vi.advanceTimersByTimeAsync(1);
	await tick();
	expect(previewCalls).toEqual([link]);
	expect(screen.getByTestId('quick-add-panel-preview-loading')).toHaveTextContent(
		'Fetching link info...'
	);

	pending.resolve(
		Response.json({
			url: link,
			title: 'Fetched article',
			description: 'Article summary',
			fallback: false
		})
	);
	await vi.advanceTimersByTimeAsync(0);
	await tick();

	expect(screen.queryByTestId('quick-add-panel-preview-loading')).not.toBeInTheDocument();
	expect(title.value).toBe('Fetched article');
});

it('clears the loading indicator and discards late preview replies when hidden', async () => {
	const link = 'https://example.com/article';
	const pending = deferred<Response>();
	const { title } = await setupPreviewPanel({
		linkTitlesEnabled: true,
		onPreview: () => pending.promise
	});
	vi.useFakeTimers();

	await fireEvent.input(title, { target: { value: link } });
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
	await tick();
	expect(screen.getByTestId('quick-add-panel-preview-loading')).toBeInTheDocument();

	await fireEvent.keyDown(window, { key: 'Escape' });
	await tick();
	expect(native.hidePanel).toHaveBeenCalledOnce();
	expect(screen.queryByTestId('quick-add-panel-preview-loading')).not.toBeInTheDocument();

	pending.resolve(
		Response.json({
			url: link,
			title: 'Late title',
			description: 'Late description',
			fallback: false
		})
	);
	await vi.advanceTimersByTimeAsync(0);
	await tick();
	expect(title.value).toBe(link);
});

it('submits immediately while preview is in flight and hides the loading indicator', async () => {
	const link = 'https://example.com/article';
	const pending = deferred<Response>();
	const { title, createdTasks } = await setupPreviewPanel({
		linkTitlesEnabled: true,
		onPreview: () => pending.promise
	});
	vi.useFakeTimers();

	await fireEvent.input(title, { target: { value: link } });
	await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
	await tick();
	expect(screen.getByTestId('quick-add-panel-preview-loading')).toBeInTheDocument();

	await fireEvent.click(screen.getByTestId('quick-add-panel-submit'));
	await vi.advanceTimersByTimeAsync(0);
	await tick();

	expect(screen.queryByTestId('quick-add-panel-preview-loading')).not.toBeInTheDocument();
	expect(createdTasks).toEqual([expect.objectContaining({ title: link })]);
	expect(native.hidePanel).toHaveBeenCalledOnce();

	pending.resolve(
		Response.json({
			url: link,
			title: 'Late title',
			description: 'Late description',
			fallback: false
		})
	);
	await vi.advanceTimersByTimeAsync(0);
	await tick();
	expect(title.value).toBe('');
});
