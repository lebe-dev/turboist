import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import type { Project } from '$lib/api/types';
import { recentItemsStore, recentItemsWorkspaceKey } from '$lib/stores/recentItems.svelte';
import Panel from './+page.svelte';

const native = vi.hoisted(() => ({
	connect: vi.fn(),
	listenOpen: vi.fn(),
	hidePanel: vi.fn()
}));
vi.mock('$lib/desktop/panelConnection', () => ({ connectPanel: native.connect }));
vi.mock('$lib/api/publicConfig', () => ({ loadPublicConfig: async () => null }));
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

function optionLabels(group: HTMLElement) {
	return within(group)
		.getAllByRole('option')
		.map((option) => option.textContent?.trim());
}

afterEach(() => {
	recentItemsStore.clear();
	recentItemsStore.useStorageKey('turboist:recentItems');
	vi.clearAllMocks();
	vi.unstubAllGlobals();
});

it('offers separate recent and Today destinations, refreshes when reopened, and creates a subtask', async () => {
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
				labels: [], settings: { locale: 'en' }, userState: { activeContextId: 8 }
			};
		} else if (pathname === '/api/v1/tasks/today') {
			expect(url.searchParams.get('contextId')).toBe('8');
			const offset = url.searchParams.get('offset');
			body = { today: page([task(90, offset ? 6 : 4)], 2), overdue: page([]), completedToday: page([]) };
		} else if (pathname.endsWith('/subtasks') && init?.method === 'POST') {
			body = task(99, 4);
		} else {
			const id = Number(pathname.split('/').at(-1));
			if (id === 15) return new Response(null, { status: 404 });
			body = id === 14 ? task(id, null, 9) : task(id, 4);
		}
		return Response.json(body);
	});
	const client = new ApiClient({ baseUrl: instance, fetchImpl: requests, getAccessToken: () => null, setAccessToken: () => {}, onRefreshFailure: () => {} });
	native.connect.mockResolvedValue({ client, baseUrl: instance, userId: 7 });
	render(Panel);

	expect(optionLabels(await group('Projects on Today'))).toEqual(['Project 6']);
	expect(optionLabels(await group('Recent projects'))).toEqual(['Project 4 · Today', 'Project 3', 'Project 2']);
	expect(optionLabels(await group('Recent tasks — add as a subtask'))).toEqual(['Task 13', 'Task 12', 'Task 11']);
	expect(optionLabels(await group('Other projects'))).toEqual(['Project 1']);
	const destination = screen.getByRole('combobox', { name: 'Destination' });
	expect(destination).toHaveValue('');

	recentItemsStore.visit({ kind: 'project', id: 1, title: 'Project 1', labels: [] });
	onOpen();
	await vi.waitFor(() =>
		expect(optionLabels(screen.getByRole('group', { name: 'Recent projects' }))).toEqual([
			'Project 1', 'Project 4 · Today', 'Project 3'
		])
	);

	await fireEvent.change(destination, { target: { value: 'task:13' } });
	expect(destination).toHaveValue('task:13');
	await fireEvent.input(screen.getByTestId('quick-add-panel-title'), { target: { value: 'New child' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
	await vi.waitFor(() => expect(native.hidePanel).toHaveBeenCalledOnce());
	expect(requests).toHaveBeenCalledWith(`${instance}/api/v1/tasks/13/subtasks`, expect.objectContaining({ method: 'POST' }));
});
