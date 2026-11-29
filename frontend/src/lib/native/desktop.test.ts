import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DesktopIpc, DesktopRequest, DesktopSessionStatus } from './desktopIpc';
import type { AuthLoginSuccessResponse } from '$lib/api/types';

const platform = vi.hoisted(() => ({ current: 'desktop' as 'web' | 'ios' | 'desktop' }));

vi.mock('./platform', () => ({
	getPlatform: () => platform.current,
	isDesktopPlatform: () => platform.current === 'desktop',
	isCapacitorPlatform: () => platform.current === 'ios',
	isNativePlatform: () => platform.current !== 'web',
	resolveClientKind: () => (platform.current === 'desktop' ? 'desktop' : platform.current)
}));

vi.mock('./serverUrl', async (importOriginal) => {
	const actual = await importOriginal<typeof import('./serverUrl')>();
	return { ...actual, getServerUrl: () => 'https://todo.example.com' };
});

function fakeIpc() {
	const status: DesktopSessionStatus = {
		state: 'anonymous',
		user: null
	};
	const ipc: DesktopIpc = {
		setOrigin: vi.fn(async (origin: string) => origin),
		request: vi.fn(async (_request: DesktopRequest) => ({
			status: 200,
			headers: { 'content-type': 'application/json' },
			body: '{}'
		})),
		sessionStatus: vi.fn(async () => status),
		sessionRestore: vi.fn(async () => status),
		sessionEstablish: vi.fn(async () => ({
			state: 'authenticated' as const,
			user: { id: 1, username: 'admin' }
		})),
		sessionLogout: vi.fn(async () => {}),
		eventsOwnerStart: vi.fn(async () => ({
			streamId: 1,
			connected: false,
			gapSince: null
		})),
		eventsOwnerResume: vi.fn(async () => ({
			streamId: 1,
			connected: false,
			gapSince: null
		})),
		eventsOwnerStop: vi.fn(async () => ({
			streamId: 1,
			connected: false,
			gapSince: null
		})),
		systemInfo: vi.fn(async () => ({ os: 'macOS', version: '15.0', arch: 'arm64' })),
		listenDesktopEvents: vi.fn(async () => () => {}),
		listenSessionEvents: vi.fn(async () => () => {})
	};
	return ipc;
}

const login: AuthLoginSuccessResponse = {
	access: 'access-1',
	refresh: 'refresh-1',
	user: { id: 1, username: 'admin', totpEnabled: true }
};

function stubLocalStorage(): void {
	const data = new Map<string, string>();
	Object.defineProperty(window, 'localStorage', {
		configurable: true,
		value: {
			getItem: (key: string) => data.get(key) ?? null,
			setItem: (key: string, value: string) => {
				data.set(key, String(value));
			},
			removeItem: (key: string) => {
				data.delete(key);
			},
			clear: () => data.clear(),
			key: (index: number) => [...data.keys()][index] ?? null,
			get length() {
				return data.size;
			}
		}
	});
}

beforeEach(() => {
	platform.current = 'desktop';
	stubLocalStorage();
});

afterEach(() => {
	vi.restoreAllMocks();
});

describe('desktop session driver', () => {
	it('hands the login answer to the shell and keeps no token in web storage', async () => {
		const { createDesktopSessionDriver } = await import('./desktopSession');
		const ipc = fakeIpc();
		const driver = createDesktopSessionDriver(ipc);

		await driver.establish(login);

		expect(ipc.sessionEstablish).toHaveBeenCalledWith('access-1', 'refresh-1', {
			id: 1,
			username: 'admin'
		});
		expect(driver.user()?.username).toBe('admin');
		expect(driver.userId()).toBe(1);
		// Nothing token-shaped landed in localStorage.
		const stored: Record<string, string> = {};
		for (let i = 0; i < window.localStorage.length; i++) {
			const key = window.localStorage.key(i);
			if (key) stored[key] = window.localStorage.getItem(key) ?? '';
		}
		expect(JSON.stringify(stored)).not.toContain('refresh-1');
		expect(JSON.stringify(stored)).not.toContain('access-1');
	});

	it('restores concurrently through a single shell call', async () => {
		const { createDesktopSessionDriver } = await import('./desktopSession');
		const ipc = fakeIpc();
		ipc.sessionRestore = vi.fn(
			async () =>
				({
					state: 'authenticated',
					user: { id: 2, username: 'other' }
				}) as DesktopSessionStatus
		);
		const driver = createDesktopSessionDriver(ipc);

		const [a, b, c] = await Promise.all([driver.restore(), driver.restore(), driver.restore()]);

		expect(a).toBe('authenticated');
		expect(b).toBe('authenticated');
		expect(c).toBe('authenticated');
		expect(ipc.sessionRestore).toHaveBeenCalledTimes(1);
	});

	it('reports an offline restore with the stored user', async () => {
		const { createDesktopSessionDriver } = await import('./desktopSession');
		const ipc = fakeIpc();
		ipc.sessionRestore = vi.fn(
			async () =>
				({
					state: 'offline',
					user: { id: 7, username: 'offline' }
				}) as DesktopSessionStatus
		);
		const driver = createDesktopSessionDriver(ipc);

		expect(await driver.restore()).toBe('offline');
		expect(driver.user()).toEqual({ id: 7, username: 'offline', totpEnabled: false });
	});

	it('clears the user when the shell reports an expiry', async () => {
		const { createDesktopSessionDriver } = await import('./desktopSession');
		const ipc = fakeIpc();
		let emit: (event: { state: string; user: null }) => void = () => {};
		ipc.listenSessionEvents = vi.fn(async (handler) => {
			emit = handler as typeof emit;
			return () => {};
		});
		const driver = createDesktopSessionDriver(ipc);
		const seen = vi.fn();
		driver.subscribe(seen);
		await driver.establish(login);

		emit({ state: 'expired', user: null });
		await Promise.resolve();

		expect(driver.user()).toBeNull();
		expect(seen).toHaveBeenCalledWith({ state: 'expired', user: null });
	});

	it('logs out with the session scope the UI asked for', async () => {
		const { createDesktopSessionDriver } = await import('./desktopSession');
		const ipc = fakeIpc();
		const driver = createDesktopSessionDriver(ipc);
		await driver.establish(login);

		await driver.logout(true);

		expect(ipc.sessionLogout).toHaveBeenCalledWith(true);
		expect(driver.user()).toBeNull();
	});
});

describe('desktop fetch adapter', () => {
	it('sends method, path, query and allowlisted headers through the shell', async () => {
		const { createDesktopFetch } = await import('./desktopFetch');
		const ipc = fakeIpc();
		ipc.request = vi.fn(async () => ({
			status: 200,
			headers: { 'content-type': 'application/json', etag: 'W/"1"' },
			body: '{"ok":true}'
		}));
		const fetchImpl = createDesktopFetch(ipc);

		const response = await fetchImpl('https://todo.example.com/api/v1/tasks?limit=5', {
			method: 'POST',
			headers: { 'content-type': 'application/json', 'idempotency-key': 'k1' },
			body: JSON.stringify({ title: 'x' })
		});

		expect(ipc.request).toHaveBeenCalledWith({
			method: 'POST',
			path: '/api/v1/tasks?limit=5',
			headers: {
				'content-type': 'application/json',
				'idempotency-key': 'k1'
			},
			body: '{"title":"x"}'
		});
		expect(response.status).toBe(200);
		expect(response.headers.get('etag')).toBe('W/"1"');
		expect(await response.json()).toEqual({ ok: true });
	});

	it('builds a bodyless Response for 204', async () => {
		const { createDesktopFetch } = await import('./desktopFetch');
		const ipc = fakeIpc();
		ipc.request = vi.fn(async () => ({ status: 204, headers: {}, body: '' }));
		const response = await createDesktopFetch(ipc)('https://todo.example.com/auth/logout', {
			method: 'POST'
		});
		expect(response.status).toBe(204);
		expect(await response.text()).toBe('');
	});

	it('refuses plain http and binary bodies', async () => {
		const { createDesktopFetch } = await import('./desktopFetch');
		const ipc = fakeIpc();
		const fetchImpl = createDesktopFetch(ipc);
		await expect(fetchImpl('http://todo.example.com/api/config')).rejects.toThrow(/https/);
		await expect(
			fetchImpl('https://todo.example.com/api/v1/restore', {
				method: 'POST',
				body: new Blob(['x'])
			})
		).rejects.toThrow(/textual/);
		expect(ipc.request).not.toHaveBeenCalled();
	});
});

describe('server probe', () => {
	it('pins the origin and accepts a server with desktop sessions', async () => {
		const { probeServer, setDesktopSessionSupport } = await import('./connection');
		setDesktopSessionSupport(null);
		const ipc = fakeIpc();
		ipc.request = vi.fn(async () => ({
			status: 200,
			headers: { 'content-type': 'application/json' },
			body: JSON.stringify({ capabilities: { desktopSessions: true, linkPreview: true } })
		}));

		const result = await probeServer('https://todo.example.com/', ipc);

		expect(ipc.setOrigin).toHaveBeenCalledWith('https://todo.example.com');
		expect(result).toEqual({
			ok: true,
			baseUrl: 'https://todo.example.com',
			capabilities: { desktopSessions: true, linkPreview: true }
		});
		expect((await import('./connection')).isDesktopServerOutdated()).toBe(false);
	});

	it('reports an outdated server when the capability is absent', async () => {
		const { probeServer, setDesktopSessionSupport, isDesktopServerOutdated } = await import(
			'./connection'
		);
		setDesktopSessionSupport(null);
		const ipc = fakeIpc();
		ipc.request = vi.fn(async () => ({
			status: 200,
			headers: { 'content-type': 'application/json' },
			body: JSON.stringify({ passkeys: { enabled: false, available: false } })
		}));

		const result = await probeServer('https://todo.example.com', ipc);

		expect(result).toEqual({ ok: false, reason: 'outdated' });
		expect(isDesktopServerOutdated()).toBe(true);
	});

	it('refuses a plain-http or non-bare address before pinning', async () => {
		const { probeServer } = await import('./connection');
		const ipc = fakeIpc();
		expect(await probeServer('http://todo.example.com', ipc)).toEqual({
			ok: false,
			reason: 'insecure'
		});
		expect(await probeServer('https://todo.example.com/app', ipc)).toEqual({
			ok: false,
			reason: 'invalid'
		});
		expect(ipc.setOrigin).not.toHaveBeenCalled();
	});

	it('reports unreachable when the transport call fails', async () => {
		const { probeServer } = await import('./connection');
		const ipc = fakeIpc();
		ipc.request = vi.fn(async () => {
			throw new Error('network error');
		});
		expect(await probeServer('https://todo.example.com', ipc)).toEqual({
			ok: false,
			reason: 'unreachable'
		});
	});
});
