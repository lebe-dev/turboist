import { afterEach, describe, expect, it, vi } from 'vitest';
import { AuthStore, type AuthSessionDriver } from './store.svelte';
import { setDesktopSessionSupport } from '$lib/native/connection';
import type { AuthLoginSuccessResponse, User } from '$lib/api/types';

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'Content-Type': 'application/json' }
	});
}

function fakeSession(overrides: Partial<AuthSessionDriver> = {}) {
	let user: User | null = null;
	const driver: AuthSessionDriver = {
		restore: vi.fn(async () => 'anonymous' as const),
		establish: vi.fn(async (result: AuthLoginSuccessResponse) => {
			user = result.user;
		}),
		logout: vi.fn(async () => {
			user = null;
		}),
		user: () => user,
		userId: () => user?.id ?? null,
		subscribe: vi.fn(() => () => {}),
		...overrides
	};
	return driver;
}

afterEach(() => {
	setDesktopSessionSupport(null);
	vi.restoreAllMocks();
});

describe('AuthStore on desktop', () => {
	it('boots an authenticated session from the shell', async () => {
		const session = fakeSession({
			restore: vi.fn(async () => 'authenticated' as const),
			user: () => ({ id: 1, username: 'admin', totpEnabled: false })
		});
		const fetchMock = vi.fn<typeof fetch>();
		const store = new AuthStore({ clientKind: 'desktop', session, fetchImpl: fetchMock });

		const result = await store.bootstrap();

		expect(result).toEqual({ setupRequired: false, authenticated: true });
		expect(store.status).toBe('authenticated');
		expect(store.user?.username).toBe('admin');
		expect(fetchMock).not.toHaveBeenCalled();
	});

	it('renders an offline session with the stored user', async () => {
		const session = fakeSession({
			restore: vi.fn(async () => 'offline' as const),
			user: () => ({ id: 1, username: 'admin', totpEnabled: false })
		});
		const store = new AuthStore({
			clientKind: 'desktop',
			session,
			fetchImpl: vi.fn<typeof fetch>()
		});

		const result = await store.bootstrap();

		expect(result).toEqual({ setupRequired: false, authenticated: false });
		expect(store.offlineSession).toBe(true);
		expect(store.status).toBe('authenticated');
	});

	it('keeps the setup probe when there is no stored session', async () => {
		const session = fakeSession();
		const fetchMock = vi
			.fn<typeof fetch>()
			.mockResolvedValue(
				jsonResponse({ error: { code: 'setup_required', message: 'setup' } }, 503)
			);
		const store = new AuthStore({ clientKind: 'desktop', session, fetchImpl: fetchMock });

		const result = await store.bootstrap();

		expect(result.setupRequired).toBe(true);
		expect(store.status).toBe('guest');
	});

	it('hands a password login to the shell and keeps no access token', async () => {
		const session = fakeSession();
		const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(
			jsonResponse({
				access: 'access-1',
				refresh: 'refresh-1',
				user: { id: 1, username: 'admin', totpEnabled: true }
			})
		);
		const store = new AuthStore({ clientKind: 'desktop', session, fetchImpl: fetchMock });

		await store.login({ username: 'admin', password: 'secret' });

		expect(session.establish).toHaveBeenCalledTimes(1);
		expect(store.accessToken).toBeNull();
		expect(store.user?.id).toBe(1);
		expect(store.status).toBe('authenticated');
	});

	it('refuses login on a server without desktop sessions instead of looping', async () => {
		setDesktopSessionSupport(false);
		const session = fakeSession();
		const fetchMock = vi.fn<typeof fetch>();
		const store = new AuthStore({ clientKind: 'desktop', session, fetchImpl: fetchMock });

		await expect(store.login({ username: 'admin', password: 'secret' })).rejects.toMatchObject({
			code: 'desktop_server_outdated'
		});
		expect(fetchMock).not.toHaveBeenCalled();
	});

	it('logs out single and all sessions through the shell', async () => {
		const session = fakeSession();
		const store = new AuthStore({
			clientKind: 'desktop',
			session,
			fetchImpl: vi.fn<typeof fetch>()
		});

		await store.logout();
		expect(session.logout).toHaveBeenLastCalledWith(false);
		expect(store.status).toBe('guest');

		await store.logoutAll();
		expect(session.logout).toHaveBeenLastCalledWith(true);
	});
});
