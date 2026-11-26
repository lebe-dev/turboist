import { describe, expect, it, vi } from 'vitest';
import {
	createDesktopEventsBridge,
	createDesktopEventsClient,
	type DesktopEventsBridge
} from './desktopEvents.svelte';
import type { DesktopEventPayload, DesktopOwnerStatus } from '$lib/native/desktopIpc';

function status(overrides: Partial<DesktopOwnerStatus> = {}): DesktopOwnerStatus {
	return { streamId: 9, connected: false, gapSince: null, ...overrides };
}

function fakeBridge() {
	let emit: (payload: DesktopEventPayload) => void = () => {};
	const bridge: DesktopEventsBridge = {
		start: vi.fn(async () => status()),
		resume: vi.fn(async () => status()),
		listen: vi.fn(async (handler) => {
			emit = handler;
			return () => {};
		})
	};
	return { bridge, emit: (payload: DesktopEventPayload) => emit(payload) };
}

const settle = () => new Promise<void>((resolve) => setTimeout(resolve, 0));

describe('desktop events client', () => {
	it('attaches to the shell owner and dispatches scoped events', async () => {
		const { bridge, emit } = fakeBridge();
		const client = createDesktopEventsClient(bridge);
		const onTasks = vi.fn();
		client.on('tasks', onTasks);

		client.start();
		await settle();
		expect(bridge.listen).toHaveBeenCalledTimes(1);
		expect(bridge.start).toHaveBeenCalledTimes(1);
		expect(client.connected).toBe(false);

		emit({ streamId: 9, kind: 'open' });
		expect(client.connected).toBe(true);

		emit({ streamId: 9, kind: 'message', event: 'tasks', data: '{}' });
		expect(onTasks).toHaveBeenCalledWith('tasks');

		emit({ streamId: 9, kind: 'message', event: 'ping', data: '{}' });
		expect(onTasks).toHaveBeenCalledTimes(1);
	});

	it('reports one reconnect per gap and never opens a second stream itself', async () => {
		const { bridge, emit } = fakeBridge();
		const client = createDesktopEventsClient(bridge);
		client.start();
		await settle();
		emit({ streamId: 9, kind: 'open' });
		expect(client.reconnectedAt).toBeNull();

		emit({ streamId: 9, kind: 'end' });
		expect(client.connected).toBe(false);
		emit({ streamId: 9, kind: 'open' });
		expect(client.reconnectedAt).not.toBeNull();
		const firstReconnect = client.reconnectedAt;

		emit({ streamId: 9, kind: 'message', event: 'tasks' });
		expect(client.reconnectedAt).toBe(firstReconnect);
		// A second start() is an idempotent shell call; this client still owns no
		// connection of its own.
		client.start();
		await settle();
		expect(bridge.start).toHaveBeenCalledTimes(2);
	});

	it('resumes through the shell when woken, and only detaches on stop', async () => {
		const { bridge } = fakeBridge();
		const client = createDesktopEventsClient(bridge);
		client.start();
		await settle();
		expect(bridge.resume).not.toHaveBeenCalled();

		client.resume(true);
		await settle();
		expect(bridge.resume).toHaveBeenCalledWith(true);

		client.stop();
		expect(bridge.start).toHaveBeenCalledTimes(1);
	});

	it('reflects an already connected owner on start', async () => {
		const { bridge } = fakeBridge();
		bridge.start = vi.fn(async () => status({ connected: true }));
		const client = createDesktopEventsClient(bridge);
		client.start();
		await settle();
		expect(client.connected).toBe(true);
	});
});

describe('desktop events bridge', () => {
	it('maps the IPC surface one to one', async () => {
		const ipc = {
			eventsOwnerStart: vi.fn(async () => status({ connected: true })),
			eventsOwnerResume: vi.fn(async () => status()),
			listenDesktopEvents: vi.fn(async () => () => {})
		};
		const bridge = createDesktopEventsBridge(ipc as never);
		expect((await bridge.start()).connected).toBe(true);
		await bridge.resume(false);
		expect(ipc.eventsOwnerResume).toHaveBeenCalledWith(false);
	});
});
