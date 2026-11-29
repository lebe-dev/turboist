import { describe, expect, it, vi } from 'vitest';
import type { DesktopRequest, DesktopResponse, DesktopSessionStatus } from '$lib/native/desktopIpc';
import type { OfflineBridge } from '$lib/api/client';
import { connectPanel } from './panelConnection';

function fakeOffline(): OfflineBridge {
	return {
		isOffline: () => false,
		cacheGet: async () => null,
		cachePut: async () => {},
		tryEnqueue: async () => null,
		noteRequestOutcome: () => {}
	};
}

function fakeIpc(status: DesktopSessionStatus) {
	const calls: string[] = [];
	const requests: DesktopRequest[] = [];
	const ipc = {
		async sessionStatus(): Promise<DesktopSessionStatus> {
			calls.push('sessionStatus');
			return status;
		},
		async setOrigin(origin: string): Promise<string> {
			calls.push(`setOrigin:${origin}`);
			return origin;
		},
		async request(request: DesktopRequest): Promise<DesktopResponse> {
			requests.push(request);
			return { status: 200, headers: { 'content-type': 'application/json' }, body: '{}' };
		}
	};
	return { ipc, calls, requests };
}

const AUTHENTICATED: DesktopSessionStatus = {
	state: 'authenticated',
	user: { id: 7, username: 'eugene' }
};

describe('connectPanel', () => {
	it('reads the shell-owned status and pins the stored instance', async () => {
		const { ipc, calls } = fakeIpc(AUTHENTICATED);
		const connection = await connectPanel({
			ipc,
			baseUrl: 'https://todo.example.com/',
			createOffline: fakeOffline
		});
		expect(connection?.userId).toBe(7);
		expect(connection?.baseUrl).toBe('https://todo.example.com');
		// Only read-only status and the origin pin: no restore, no refresh, no
		// event owner start, no request.
		expect(calls).toEqual(['sessionStatus', 'setOrigin:https://todo.example.com']);
	});

	it('never starts a session rotation or an event stream', async () => {
		const { ipc } = fakeIpc(AUTHENTICATED);
		const connection = await connectPanel({ ipc, baseUrl: 'https://todo.example.com', createOffline: fakeOffline });
		expect(connection).not.toBeNull();
		const surface = Object.keys(ipc);
		expect(surface).not.toContain('sessionRestore');
		expect(surface).not.toContain('sessionEstablish');
		expect(surface).not.toContain('eventsOwnerStart');
	});

	it('refuses to build a client while the shell is anonymous', async () => {
		const { ipc, calls } = fakeIpc({ state: 'anonymous', user: null });
		const connection = await connectPanel({
			ipc,
			baseUrl: 'https://todo.example.com',
			createOffline: fakeOffline
		});
		expect(connection).toBeNull();
		expect(calls).toEqual(['sessionStatus']);
	});

	it('works from an offline shell session with the stored user', async () => {
		const { ipc } = fakeIpc({ state: 'offline', user: { id: 7, username: 'eugene' } });
		const connection = await connectPanel({
			ipc,
			baseUrl: 'https://todo.example.com',
			createOffline: fakeOffline
		});
		expect(connection?.status.state).toBe('offline');
		expect(connection?.client).toBeDefined();
	});

	it('returns null without a stored instance', async () => {
		const { ipc, calls } = fakeIpc(AUTHENTICATED);
		const connection = await connectPanel({ ipc, baseUrl: '', createOffline: fakeOffline });
		expect(connection).toBeNull();
		expect(calls).toEqual([]);
	});

	it('sends requests without a JavaScript bearer token', async () => {
		const { ipc, requests } = fakeIpc(AUTHENTICATED);
		const connection = await connectPanel({
			ipc,
			baseUrl: 'https://todo.example.com',
			createOffline: fakeOffline
		});
		await connection!.client.fetch('/api/v1/config');
		expect(requests).toHaveLength(1);
		expect(requests[0].path).toBe('/api/v1/config');
		expect(Object.keys(requests[0].headers)).not.toContain('authorization');
	});

	it('keeps the transport through the injected ipc', async () => {
		const { ipc } = fakeIpc(AUTHENTICATED);
		const request = vi.fn(ipc.request);
		const connection = await connectPanel({
			ipc: { ...ipc, request },
			baseUrl: 'https://todo.example.com',
			createOffline: fakeOffline
		});
		await connection!.client.fetch('/api/v1/inbox');
		expect(request).toHaveBeenCalledTimes(1);
	});
});
