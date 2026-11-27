import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '$lib/api/errors';

const initMock = vi.fn();
const systemInfoMock = vi.hoisted(() => vi.fn());
const platform = vi.hoisted(() => ({ current: 'web' as 'web' | 'ios' | 'desktop' }));
const serverUrl = vi.hoisted(() => ({ current: '' }));

vi.mock('@sentry/sveltekit', () => ({
	init: (...args: unknown[]) => initMock(...args)
}));

vi.mock('$lib/native/platform', () => ({
	isNativePlatform: () => platform.current !== 'web',
	getPlatform: () => platform.current
}));

vi.mock('$lib/native/serverUrl', () => ({
	getServerUrl: () => serverUrl.current
}));

vi.mock('$lib/native/fetch', () => ({
	platformFetch: () => globalThis.fetch
}));

vi.mock('$lib/native/desktopIpc', () => ({
	tauriDesktopIpc: { systemInfo: systemInfoMock }
}));

describe('initSentry beforeSend', () => {
	beforeEach(() => {
		initMock.mockClear();
		vi.stubGlobal('__APP_VERSION__', 'test');
		vi.stubGlobal(
			'fetch',
			vi.fn().mockResolvedValue(
				new Response(JSON.stringify({ sentry: { dsn: 'https://example.test/1' } }), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				})
			)
		);
	});

	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
		platform.current = 'web';
		serverUrl.current = '';
	});

	it('drops offline network_error reports so nothing is sent to Sentry while offline', async () => {
		const { initSentry } = await import('./sentry');
		await initSentry();

		expect(initMock).toHaveBeenCalledOnce();
		const config = initMock.mock.calls[0][0] as {
			beforeSend: (event: object, hint: { originalException?: unknown }) => object | null;
		};

		const event = { message: 'offline' };
		const offlineErr = new ApiError('network_error', 'network error', 0);
		expect(config.beforeSend(event, { originalException: offlineErr })).toBeNull();
	});

	it('still reports unrelated errors', async () => {
		const { initSentry } = await import('./sentry');
		await initSentry();

		const config = initMock.mock.calls[0][0] as {
			beforeSend: (event: object, hint: { originalException?: unknown }) => object | null;
		};

		const event = { message: 'boom' };
		expect(config.beforeSend(event, { originalException: new Error('boom') })).toBe(event);
	});
});

describe('initSentry singleflight', () => {
	beforeEach(() => {
		initMock.mockClear();
		vi.stubGlobal('__APP_VERSION__', 'test');
	});

	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
		platform.current = 'web';
		serverUrl.current = '';
	});

	function stubConfigFetch(body: unknown): ReturnType<typeof vi.fn> {
		const fetchMock = vi.fn().mockResolvedValue(
			new Response(JSON.stringify(body), {
				status: 200,
				headers: { 'Content-Type': 'application/json' }
			})
		);
		vi.stubGlobal('fetch', fetchMock);
		return fetchMock;
	}

	// The real boot does exactly this: hooks.client.ts fires initSentry() without
	// awaiting it, then +layout.svelte awaits it while the first fetch is still in
	// flight. A guard set at the end of the body cannot latch in time.
	it('fetches /api/config once when two callers overlap', async () => {
		const fetchMock = stubConfigFetch({ sentry: { dsn: 'https://example.test/1' } });
		const { initSentry } = await import('./sentry');

		const first = initSentry();
		const second = initSentry();
		await Promise.all([first, second]);

		expect(fetchMock).toHaveBeenCalledTimes(1);
		expect(initMock).toHaveBeenCalledOnce();
	});

	// Regression: `initialized` was only set after a DSN was found, so a deploy
	// with Sentry disabled refetched /api/config on every single call.
	it('does not refetch on a later call when the DSN is blank', async () => {
		const fetchMock = stubConfigFetch({ sentry: { dsn: '' } });
		const { initSentry } = await import('./sentry');

		await initSentry();
		await initSentry();

		expect(fetchMock).toHaveBeenCalledTimes(1);
		expect(initMock).not.toHaveBeenCalled();
	});

	it('resolves rather than rejecting when the config endpoint is unreachable', async () => {
		vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('ECONNREFUSED')));
		const { initSentry } = await import('./sentry');

		await expect(initSentry()).resolves.toBeUndefined();
		await expect(initSentry()).resolves.toBeUndefined();
		expect(initMock).not.toHaveBeenCalled();
	});
});

describe('initSentry desktop scope', () => {
	beforeEach(() => {
		initMock.mockClear();
		systemInfoMock.mockReset();
		platform.current = 'desktop';
		serverUrl.current = 'https://todo.example.com';
		vi.stubGlobal('__APP_VERSION__', 'test');
		vi.stubGlobal(
			'fetch',
			vi.fn().mockResolvedValue(
				new Response(JSON.stringify({ sentry: { dsn: 'https://example.test/1' } }), {
					status: 200,
					headers: { 'Content-Type': 'application/json' }
				})
			)
		);
	});

	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
		platform.current = 'web';
		serverUrl.current = '';
	});

	it('reports the desktop component and host OS', async () => {
		systemInfoMock.mockResolvedValue({ os: 'macOS', version: '15.2', arch: 'arm64' });
		const { initSentry } = await import('./sentry');
		await initSentry();

		expect(initMock).toHaveBeenCalledOnce();
		const config = initMock.mock.calls[0][0] as {
			tunnel: string;
			transport: unknown;
			initialScope: {
				tags: Record<string, string>;
				contexts: Record<string, unknown>;
			};
		};
		expect(config.initialScope.tags).toMatchObject({
			component: 'desktop',
			'os.name': 'macOS',
			'os.version': '15.2',
			'os.arch': 'arm64'
		});
		expect(config.initialScope.contexts.os).toEqual({ name: 'macOS', version: '15.2' });
		expect(config.tunnel).toBe('https://todo.example.com/api/sentry-tunnel');
		expect(typeof config.transport).toBe('function');
	});

	it('still tags the component when host details are unavailable', async () => {
		systemInfoMock.mockRejectedValue(new Error('ipc unavailable'));
		const { initSentry } = await import('./sentry');
		await initSentry();

		const config = initMock.mock.calls[0][0] as {
			initialScope: { tags: Record<string, string>; contexts?: unknown };
		};
		expect(config.initialScope.tags).toEqual({ component: 'desktop' });
		expect(config.initialScope.contexts).toBeUndefined();
	});
});
