import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createAuthStore } from '$lib/auth/store.svelte';
import type { Project, ProjectScopeMode, ProjectType } from '$lib/api';
import ApiTokensSection from './ApiTokensSection.svelte';

function makeProject(id: number, title: string, projectType: ProjectType = 'generic'): Project {
	return {
		id,
		contextId: 1,
		title,
		description: '',
		color: 'blue',
		status: 'open',
		projectType,
		isPinned: false,
		pinnedAt: null,
		isPrivate: false,
		labels: [],
		troikiCategory: null,
		createdAt: '2026-01-01T00:00:00.000Z',
		updatedAt: '2026-01-01T00:00:00.000Z'
	};
}

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});
}

function emptyTokensList(): Response {
	return jsonResponse([]);
}

interface CapturedRequest {
	url: string;
	method: string;
	body: unknown;
}

function makeFetchMock(
	tokensListResponse: Response,
	captured: CapturedRequest[],
	projectsList: Project[] = []
): typeof fetch {
	return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
		const url = typeof input === 'string' ? input : input.toString();
		const method = (init?.method ?? 'GET').toUpperCase();
		let body: unknown = undefined;
		if (typeof init?.body === 'string') {
			try {
				body = JSON.parse(init.body);
			} catch {
				body = init.body;
			}
		}
		captured.push({ url, method, body });

		if (url.endsWith('/api/v1/api-tokens') && method === 'GET') {
			return tokensListResponse.clone();
		}
		if (url.includes('/api/v1/projects') && method === 'GET') {
			return jsonResponse({
				items: projectsList,
				total: projectsList.length,
				limit: 1000,
				offset: 0
			});
		}
		if (url.endsWith('/api/v1/api-tokens') && method === 'POST') {
			const requested = body as {
				name: string;
				scopes: string[];
				projectScopeMode?: ProjectScopeMode;
				projectType?: ProjectType | null;
				projectIds?: number[];
			};
			const mode = requested.projectScopeMode ?? 'all';
			return jsonResponse({
				id: 42,
				name: requested.name,
				scopes: requested.scopes,
				projectScopeMode: mode,
				projectType: mode === 'project_type' ? (requested.projectType ?? null) : null,
				projectIds: mode === 'projects' ? (requested.projectIds ?? []) : [],
				createdAt: '2026-01-01T00:00:00.000Z',
				token: 'tok_secret_value'
			});
		}
		const patchMatch = url.match(/\/api\/v1\/api-tokens\/(\d+)$/);
		if (patchMatch && method === 'PATCH') {
			const id = Number(patchMatch[1]);
			const existingList = (await tokensListResponse.clone().json()) as Array<{
				id: number;
				name: string;
				scopes: string[];
				projectScopeMode: ProjectScopeMode;
				projectType: ProjectType | null;
				projectIds: number[];
				createdAt: string;
			}>;
			const existing = existingList.find((tk) => tk.id === id);
			const requested = body as {
				scopes?: string[];
				projectScopeMode?: ProjectScopeMode;
				projectType?: ProjectType | null;
				projectIds?: number[];
			};
			const mode = requested.projectScopeMode ?? existing?.projectScopeMode ?? 'all';
			return jsonResponse({
				id,
				name: existing?.name ?? `token-${id}`,
				scopes: requested.scopes ?? existing?.scopes ?? [],
				projectScopeMode: mode,
				projectType: mode === 'project_type' ? (requested.projectType ?? null) : null,
				projectIds: mode === 'projects' ? (requested.projectIds ?? []) : [],
				createdAt: existing?.createdAt ?? '2026-01-01T00:00:00.000Z'
			});
		}
		return new Response(null, { status: 404 });
	}) as unknown as typeof fetch;
}

function setupAuth(fetchImpl: typeof fetch) {
	const store = createAuthStore({ fetchImpl });
	store.user = { id: 1, username: 'eu', totpEnabled: false };
	store.accessToken = 'A';
	store.status = 'authenticated';
	return store;
}

function getReadCheckbox(resource: string): HTMLElement {
	return screen.getByRole('checkbox', { name: new RegExp(`${resource}.*read`, 'i') });
}

function getWriteCheckbox(resource: string): HTMLElement {
	return screen.getByRole('checkbox', { name: new RegExp(`${resource}.*write`, 'i') });
}

function isChecked(el: HTMLElement): boolean {
	return el.getAttribute('aria-checked') === 'true' || el.dataset.state === 'checked';
}

function isDisabled(el: HTMLElement): boolean {
	return (
		el.hasAttribute('disabled') ||
		el.getAttribute('aria-disabled') === 'true' ||
		el.dataset.disabled === 'true' ||
		el.dataset.disabled === ''
	);
}

afterEach(async () => {
	vi.restoreAllMocks();
	// bits-ui releases its body scroll lock on a short timer after the dialog unmounts;
	// let it fire while the DOM still exists.
	await new Promise((resolve) => setTimeout(resolve, 40));
});

describe('ApiTokensSection — scopes UI', () => {
	let captured: CapturedRequest[];

	beforeEach(() => {
		captured = [];
	});

	async function renderEmpty() {
		const fetchMock = makeFetchMock(emptyTokensList(), captured);
		setupAuth(fetchMock);
		render(ApiTokensSection);
		// wait for initial GET
		await waitFor(() => expect(captured.some((r) => r.method === 'GET')).toBe(true));
	}

	it('"Read-only" preset checks all read checkboxes and leaves writes unchecked', async () => {
		await renderEmpty();

		await fireEvent.click(screen.getByRole('button', { name: /read-only|только чтение/i }));

		const resources = ['Tasks', 'Projects', 'Contexts', 'Labels', 'Sections', 'Troiki', 'Settings', 'Search', 'Calendars'];
		for (const res of resources) {
			expect(isChecked(getReadCheckbox(res))).toBe(true);
		}
		// writes off
		for (const res of ['Tasks', 'Projects', 'Contexts', 'Labels', 'Sections', 'Troiki', 'Settings']) {
			expect(isChecked(getWriteCheckbox(res))).toBe(false);
		}
	});

	it('"Full access" preset submits scopes ["*"]', async () => {
		await renderEmpty();

		await fireEvent.input(screen.getByPlaceholderText(/token name|имя токена/i), {
			target: { value: 'my-token' }
		});
		await fireEvent.click(screen.getByRole('button', { name: /^full access$|^полный доступ$/i }));
		await fireEvent.click(screen.getByRole('button', { name: /generate token|создать токен/i }));

		await waitFor(() => expect(captured.some((r) => r.method === 'POST')).toBe(true));
		const post = captured.find((r) => r.method === 'POST')!;
		expect(post.body).toEqual({
			name: 'my-token',
			scopes: ['*'],
			projectScopeMode: 'all'
		});
	});

	it('"Tasks (read + write)" preset sets only tasks:read and tasks:write', async () => {
		await renderEmpty();

		await fireEvent.input(screen.getByPlaceholderText(/token name|имя токена/i), {
			target: { value: 'tasks-token' }
		});
		await fireEvent.click(screen.getByRole('button', { name: /tasks \(read \+ write\)|задачи/i }));
		await fireEvent.click(screen.getByRole('button', { name: /generate token|создать токен/i }));

		await waitFor(() => expect(captured.some((r) => r.method === 'POST')).toBe(true));
		const post = captured.find((r) => r.method === 'POST')!;
		expect(post.body).toEqual({
			name: 'tasks-token',
			scopes: ['tasks:read', 'tasks:write'],
			projectScopeMode: 'all'
		});
	});

	it('toggling write auto-checks read and disables it; un-checking read clears write', async () => {
		await renderEmpty();

		const projectsRead = getReadCheckbox('Projects');
		const projectsWrite = getWriteCheckbox('Projects');

		expect(isChecked(projectsRead)).toBe(false);
		expect(isChecked(projectsWrite)).toBe(false);

		await fireEvent.click(projectsWrite);

		expect(isChecked(projectsWrite)).toBe(true);
		expect(isChecked(projectsRead)).toBe(true);
		expect(isDisabled(projectsRead)).toBe(true);

		// Now turn off write; read should remain on but become enabled
		await fireEvent.click(projectsWrite);
		expect(isChecked(projectsWrite)).toBe(false);
		expect(isChecked(projectsRead)).toBe(true);
		expect(isDisabled(projectsRead)).toBe(false);

		// Toggle write on again then un-check read => write should also be off
		await fireEvent.click(projectsWrite);
		expect(isChecked(projectsWrite)).toBe(true);
		// read is disabled while write is on, so first turn write off again to manipulate read
		await fireEvent.click(projectsWrite);
		expect(isDisabled(projectsRead)).toBe(false);
		await fireEvent.click(projectsRead);
		expect(isChecked(projectsRead)).toBe(false);
		expect(isChecked(projectsWrite)).toBe(false);
	});

	it('submits normalized scopes (write implies read, deduplicated)', async () => {
		await renderEmpty();

		await fireEvent.input(screen.getByPlaceholderText(/token name|имя токена/i), {
			target: { value: 'mixed' }
		});

		// Manually select: projects write (=> read auto), labels read, contexts write
		await fireEvent.click(getWriteCheckbox('Projects'));
		await fireEvent.click(getReadCheckbox('Labels'));
		await fireEvent.click(getWriteCheckbox('Contexts'));

		await fireEvent.click(screen.getByRole('button', { name: /generate token|создать токен/i }));

		await waitFor(() => expect(captured.some((r) => r.method === 'POST')).toBe(true));
		const post = captured.find((r) => r.method === 'POST')!;
		const body = post.body as { name: string; scopes: string[] };
		expect(body.name).toBe('mixed');

		// Sorted comparison — order in the array doesn't matter as long as required scopes present
		const got = [...body.scopes].sort();
		expect(got).toEqual(
			['projects:read', 'projects:write', 'labels:read', 'contexts:read', 'contexts:write'].sort()
		);

		// No duplicates
		expect(new Set(got).size).toBe(got.length);
	});
});

describe('ApiTokensSection — token list badges', () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('shows "Full access" badge for tokens with ["*"]', async () => {
		const captured: CapturedRequest[] = [];
		const tokens = [
			{
				id: 1,
				name: 'full-token',
				scopes: ['*'],
				projectScopeMode: 'all',
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const item = await screen.findByText('full-token');
		const li = item.closest('li')!;
		const badge = within(li).getByText(/full access|полный доступ/i);
		expect(badge).toBeTruthy();
	});

	it('shows individual scope badges for tokens with specific scopes', async () => {
		const captured: CapturedRequest[] = [];
		const tokens = [
			{
				id: 2,
				name: 'limited',
				scopes: ['tasks:read', 'tasks:write', 'projects:read'],
				projectScopeMode: 'all',
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const item = await screen.findByText('limited');
		const li = item.closest('li')!;
		// "Full access" badge must NOT appear
		expect(within(li).queryByText(/^full access$|^полный доступ$/i)).toBeNull();

		// Each scope rendered as a badge using the human-readable format "Resource: action"
		expect(within(li).getByText(/tasks.*read|задачи.*чтение/i)).toBeTruthy();
		expect(within(li).getByText(/tasks.*write|задачи.*запись/i)).toBeTruthy();
		expect(within(li).getByText(/projects.*read|проекты.*чтение/i)).toBeTruthy();
	});

	it('renders project scope badges for all, project_type, and projects modes including fallbacks', async () => {
		const captured: CapturedRequest[] = [];
		const projectsList = [makeProject(10, 'Alpha', 'software'), makeProject(20, 'Beta', 'generic')];
		const tokens = [
			{
				id: 1,
				name: 'tok-all',
				scopes: ['tasks:read'],
				projectScopeMode: 'all',
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			},
			{
				id: 2,
				name: 'tok-sw',
				scopes: ['tasks:read'],
				projectScopeMode: 'project_type',
				projectType: 'software',
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			},
			{
				id: 3,
				name: 'tok-gen',
				scopes: ['tasks:read'],
				projectScopeMode: 'project_type',
				projectType: 'generic',
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			},
			{
				id: 4,
				name: 'tok-proj',
				scopes: ['tasks:read'],
				projectScopeMode: 'projects',
				projectType: null,
				projectIds: [10, 20],
				createdAt: '2026-01-01T00:00:00.000Z'
			},
			{
				id: 5,
				name: 'tok-deleted',
				scopes: ['tasks:read'],
				projectScopeMode: 'projects',
				projectType: null,
				projectIds: [999],
				createdAt: '2026-01-01T00:00:00.000Z'
			},
			{
				id: 6,
				name: 'tok-empty',
				scopes: ['tasks:read'],
				projectScopeMode: 'projects',
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured, projectsList);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const tokAll = (await screen.findByText('tok-all')).closest('li')!;
		expect(within(tokAll).getByText(/all projects|все проекты/i)).toBeTruthy();

		const tokSw = screen.getByText('tok-sw').closest('li')!;
		expect(within(tokSw).getByText(/software projects|проекты разработки/i)).toBeTruthy();

		const tokGen = screen.getByText('tok-gen').closest('li')!;
		expect(within(tokGen).getByText(/generic projects|общие проекты/i)).toBeTruthy();

		const tokProj = screen.getByText('tok-proj').closest('li')!;
		await waitFor(() => expect(within(tokProj).getByText('Alpha, Beta')).toBeTruthy());

		const tokDeleted = screen.getByText('tok-deleted').closest('li')!;
		expect(within(tokDeleted).getByText(/Project #999|Проект #999/i)).toBeTruthy();

		const tokEmpty = screen.getByText('tok-empty').closest('li')!;
		expect(within(tokEmpty).getByText(/0 projects \(no access\)|0 проектов \(нет доступа\)/i)).toBeTruthy();
	});
});

describe('ApiTokensSection - project scope selector', () => {
	let captured: CapturedRequest[];
	const sampleProjects = [
		makeProject(10, 'Alpha', 'software'),
		makeProject(20, 'Beta', 'generic'),
		makeProject(30, 'Gamma', 'software')
	];

	beforeEach(() => {
		captured = [];
	});

	async function renderWithProjects() {
		const fetchMock = makeFetchMock(emptyTokensList(), captured, sampleProjects);
		setupAuth(fetchMock);
		render(ApiTokensSection);
		await waitFor(() =>
			expect(captured.some((r) => r.method === 'GET' && r.url.includes('/api/v1/projects'))).toBe(true)
		);
	}

	it('validates project_type selection and submits projectScopeMode + projectType', async () => {
		await renderWithProjects();

		await fireEvent.input(screen.getByPlaceholderText(/token name|имя токена/i), {
			target: { value: 'sw-token' }
		});
		await fireEvent.click(screen.getByRole('button', { name: /tasks \(read \+ write\)|задачи/i }));

		const submitBtn = screen.getByRole('button', { name: /generate token|создать токен/i });
		expect(isDisabled(submitBtn)).toBe(false);

		await fireEvent.click(screen.getByRole('radio', { name: /by project type|по типу проекта/i }));
		expect(isDisabled(submitBtn)).toBe(true);

		await fireEvent.click(screen.getByRole('radio', { name: /^software$|^разработка$/i }));
		expect(isDisabled(submitBtn)).toBe(false);

		await fireEvent.click(submitBtn);

		await waitFor(() => expect(captured.some((r) => r.method === 'POST')).toBe(true));
		const post = captured.find((r) => r.method === 'POST')!;
		expect(post.body).toEqual({
			name: 'sw-token',
			scopes: ['tasks:read', 'tasks:write'],
			projectScopeMode: 'project_type',
			projectType: 'software'
		});

		const matches = await screen.findAllByText('sw-token');
		const createdLi = matches
			.map((el) => el.closest('li'))
			.find((li): li is HTMLLIElement => li !== null)!;
		expect(within(createdLi).getByText(/software projects|проекты разработки/i)).toBeTruthy();
	});

	it('validates specific projects selection, supports search, and submits projectIds', async () => {
		await renderWithProjects();

		await fireEvent.input(screen.getByPlaceholderText(/token name|имя токена/i), {
			target: { value: 'proj-token' }
		});
		await fireEvent.click(screen.getByRole('button', { name: /tasks \(read \+ write\)|задачи/i }));

		const submitBtn = screen.getByRole('button', { name: /generate token|создать токен/i });
		await fireEvent.click(screen.getByRole('radio', { name: /specific projects|выбранные проекты/i }));
		expect(isDisabled(submitBtn)).toBe(true);

		const searchInput = screen.getByPlaceholderText(/search projects|поиск проектов/i);
		await fireEvent.input(searchInput, { target: { value: 'alp' } });
		expect(screen.queryByRole('checkbox', { name: 'Beta' })).toBeNull();

		await fireEvent.click(screen.getByRole('checkbox', { name: 'Alpha' }));
		expect(isDisabled(submitBtn)).toBe(false);

		await fireEvent.input(searchInput, { target: { value: '' } });
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Gamma' }));

		await fireEvent.click(submitBtn);

		await waitFor(() => expect(captured.some((r) => r.method === 'POST')).toBe(true));
		const post = captured.find((r) => r.method === 'POST')!;
		expect(post.body).toEqual({
			name: 'proj-token',
			scopes: ['tasks:read', 'tasks:write'],
			projectScopeMode: 'projects',
			projectIds: [10, 30]
		});

		const matches = await screen.findAllByText('proj-token');
		const createdLi = matches
			.map((el) => el.closest('li'))
			.find((li): li is HTMLLIElement => li !== null)!;
		expect(within(createdLi).getByText('Alpha, Gamma')).toBeTruthy();
	});
});

describe('ApiTokensSection - edit token permissions', () => {
	let captured: CapturedRequest[];
	const sampleProjects = [
		makeProject(10, 'Alpha', 'software'),
		makeProject(20, 'Beta', 'generic'),
		makeProject(30, 'Gamma', 'software')
	];

	beforeEach(() => {
		captured = [];
	});

	it('opens edit dialog pre-populated with current scopes and project_type scope', async () => {
		const tokens = [
			{
				id: 5,
				name: 'sw-bot',
				scopes: ['tasks:read', 'tasks:write', 'projects:read'],
				projectScopeMode: 'project_type' as ProjectScopeMode,
				projectType: 'software' as ProjectType,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured, sampleProjects);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const row = (await screen.findByText('sw-bot')).closest('li')!;
		await fireEvent.click(within(row).getByRole('button', { name: /edit permissions|редактировать права/i }));

		const dialog = await screen.findByRole('alertdialog');
		expect(within(dialog).getByText(/sw-bot/)).toBeTruthy();

		const tasksRead = within(dialog).getByRole('checkbox', { name: /tasks.*read|задачи.*чтение/i });
		const tasksWrite = within(dialog).getByRole('checkbox', { name: /tasks.*write|задачи.*запись/i });
		const projectsRead = within(dialog).getByRole('checkbox', { name: /projects.*read|проекты.*чтение/i });
		const projectsWrite = within(dialog).getByRole('checkbox', { name: /projects.*write|проекты.*запись/i });

		expect(isChecked(tasksRead)).toBe(true);
		expect(isDisabled(tasksRead)).toBe(true);
		expect(isChecked(tasksWrite)).toBe(true);
		expect(isChecked(projectsRead)).toBe(true);
		expect(isDisabled(projectsRead)).toBe(false);
		expect(isChecked(projectsWrite)).toBe(false);

		expect(
			isChecked(within(dialog).getByRole('radio', { name: /by project type|по типу проекта/i }))
		).toBe(true);
		expect(
			isChecked(within(dialog).getByRole('radio', { name: /^software$|^разработка$/i }))
		).toBe(true);
	});

	it('pre-populates full access and specific projects in edit dialog', async () => {
		const tokens = [
			{
				id: 6,
				name: 'multi-proj',
				scopes: ['*'],
				projectScopeMode: 'projects' as ProjectScopeMode,
				projectType: null,
				projectIds: [10, 30],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured, sampleProjects);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const row = (await screen.findByText('multi-proj')).closest('li')!;
		await fireEvent.click(within(row).getByRole('button', { name: /edit permissions|редактировать права/i }));

		const dialog = await screen.findByRole('alertdialog');
		expect(
			isChecked(within(dialog).getByRole('checkbox', { name: /tasks.*write|задачи.*запись/i }))
		).toBe(true);
		expect(
			isDisabled(within(dialog).getByRole('checkbox', { name: /tasks.*write|задачи.*запись/i }))
		).toBe(true);

		expect(
			isChecked(within(dialog).getByRole('radio', { name: /specific projects|выбранные проекты/i }))
		).toBe(true);
		expect(isChecked(within(dialog).getByRole('checkbox', { name: 'Alpha' }))).toBe(true);
		expect(isChecked(within(dialog).getByRole('checkbox', { name: 'Beta' }))).toBe(false);
		expect(isChecked(within(dialog).getByRole('checkbox', { name: 'Gamma' }))).toBe(true);
	});

	it('validates scopes and project scope in edit dialog before allowing save', async () => {
		const tokens = [
			{
				id: 7,
				name: 'val-bot',
				scopes: ['tasks:read'],
				projectScopeMode: 'all' as ProjectScopeMode,
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured, sampleProjects);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const row = (await screen.findByText('val-bot')).closest('li')!;
		await fireEvent.click(within(row).getByRole('button', { name: /edit permissions|редактировать права/i }));

		const dialog = await screen.findByRole('alertdialog');
		const saveBtn = within(dialog).getByRole('button', { name: /^save$|^сохранить$/i });
		expect(isDisabled(saveBtn)).toBe(false);

		await fireEvent.click(within(dialog).getByRole('checkbox', { name: /tasks.*read|задачи.*чтение/i }));
		expect(isDisabled(saveBtn)).toBe(true);

		await fireEvent.click(within(dialog).getByRole('checkbox', { name: /labels.*read|метки.*чтение/i }));
		expect(isDisabled(saveBtn)).toBe(false);

		await fireEvent.click(within(dialog).getByRole('radio', { name: /by project type|по типу проекта/i }));
		expect(isDisabled(saveBtn)).toBe(true);

		await fireEvent.click(within(dialog).getByRole('radio', { name: /^generic$|^общие$/i }));
		expect(isDisabled(saveBtn)).toBe(false);

		await fireEvent.click(within(dialog).getByRole('radio', { name: /specific projects|выбранные проекты/i }));
		expect(isDisabled(saveBtn)).toBe(true);

		await fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Beta' }));
		expect(isDisabled(saveBtn)).toBe(false);
		expect(captured.some((r) => r.method === 'PATCH')).toBe(false);
	});

	it('submits PATCH /api/v1/api-tokens/:id and updates the displayed token row', async () => {
		const tokens = [
			{
				id: 8,
				name: 'ci-bot',
				scopes: ['tasks:read'],
				projectScopeMode: 'all' as ProjectScopeMode,
				projectType: null,
				projectIds: [],
				createdAt: '2026-01-01T00:00:00.000Z'
			}
		];
		const fetchMock = makeFetchMock(jsonResponse(tokens), captured, sampleProjects);
		setupAuth(fetchMock);
		render(ApiTokensSection);

		const row = (await screen.findByText('ci-bot')).closest('li')!;
		expect(within(row).getByText(/all projects|все проекты/i)).toBeTruthy();

		await fireEvent.click(within(row).getByRole('button', { name: /edit permissions|редактировать права/i }));

		const dialog = await screen.findByRole('alertdialog');
		await fireEvent.click(within(dialog).getByRole('button', { name: /tasks \(read \+ write\)|задачи/i }));
		await fireEvent.click(within(dialog).getByRole('radio', { name: /specific projects|выбранные проекты/i }));
		await fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Alpha' }));
		await fireEvent.click(within(dialog).getByRole('checkbox', { name: 'Gamma' }));

		await fireEvent.click(within(dialog).getByRole('button', { name: /^save$|^сохранить$/i }));

		await waitFor(() => expect(captured.some((r) => r.method === 'PATCH')).toBe(true));
		const patch = captured.find((r) => r.method === 'PATCH')!;
		expect(patch.url).toMatch(/\/api\/v1\/api-tokens\/8$/);
		expect(patch.body).toEqual({
			scopes: ['tasks:read', 'tasks:write'],
			projectScopeMode: 'projects',
			projectIds: [10, 30]
		});

		await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());

		const updatedRow = screen.getByText('ci-bot').closest('li')!;
		expect(within(updatedRow).getByText(/tasks.*read|задачи.*чтение/i)).toBeTruthy();
		expect(within(updatedRow).getByText(/tasks.*write|задачи.*запись/i)).toBeTruthy();
		expect(within(updatedRow).getByText('Alpha, Gamma')).toBeTruthy();
		expect(within(updatedRow).queryByText(/all projects|все проекты/i)).toBeNull();
	});
});
