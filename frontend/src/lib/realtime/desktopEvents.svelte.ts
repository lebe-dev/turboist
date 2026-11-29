import type { DesktopEventPayload, DesktopIpc, DesktopOwnerStatus } from '$lib/native/desktopIpc';
import type { EventHandler, EventScope, EventsClient } from './types';

/**
 * Desktop realtime client.
 *
 * The Rust owner holds one stream for the whole app, so this client never
 * issues a ticket, never opens a connection and never reconnects on its own: it
 * attaches to the `desktop-events` broadcast, reflects `open`/`end`, and
 * reconnects through the owner when woken. `reconnectedAt` keeps the browser
 * semantics: it advances once per gap, after the stream is back.
 */
export interface DesktopEventsBridge {
	start(): Promise<DesktopOwnerStatus>;
	resume(force: boolean): Promise<DesktopOwnerStatus>;
	listen(handler: (payload: DesktopEventPayload) => void): Promise<() => void>;
}

export function createDesktopEventsBridge(ipc: DesktopIpc): DesktopEventsBridge {
	return {
		start: () => ipc.eventsOwnerStart(),
		resume: (force) => ipc.eventsOwnerResume(force),
		listen: (handler) => ipc.listenDesktopEvents(handler)
	};
}

const HEALTHY_AFTER_MS = 10_000;

const isScope = (value: string, scopes: Map<EventScope, Set<EventHandler>>): value is EventScope =>
	scopes.has(value as EventScope);

export function createDesktopEventsClient(bridge: DesktopEventsBridge): EventsClient {
	let started = false;
	let openedAt: number | null = null;
	let lastDisconnectAt: number | null = null;
	let unlisten: (() => void) | null = null;
	let listening: Promise<void> | null = null;

	let connected = $state(false);
	let reconnectedAt = $state<number | null>(null);

	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	const handlers = new Map<EventScope, Set<EventHandler>>();

	function noteDrop(): void {
		if (openedAt !== null && Date.now() - openedAt >= HEALTHY_AFTER_MS) openedAt = null;
		openedAt = null;
		if (lastDisconnectAt === null) lastDisconnectAt = Date.now();
		connected = false;
	}

	function applyOpen(): void {
		openedAt = Date.now();
		connected = true;
		if (lastDisconnectAt !== null) {
			reconnectedAt = Date.now();
			lastDisconnectAt = null;
		}
	}

	function dispatch(scope: EventScope): void {
		const set = handlers.get(scope);
		if (!set) return;
		for (const handler of set) {
			try {
				handler(scope);
			} catch (err) {
				console.error(`events: handler for ${scope} threw`, err);
			}
		}
	}

	function receive(payload: DesktopEventPayload): void {
		if (!started) return;
		switch (payload.kind) {
			case 'open':
				applyOpen();
				return;
			case 'end':
			case 'error':
				noteDrop();
				return;
			case 'message': {
				const name = payload.event;
				if (!name || name === 'ping') return;
				if (isScope(name, handlers)) dispatch(name);
				return;
			}
			default:
				return;
		}
	}

	async function ensureListener(): Promise<void> {
		if (listening) return listening;
		listening = bridge.listen(receive).then((stop) => {
			if (!started) {
				stop();
				return;
			}
			unlisten = stop;
		});
		return listening;
	}

	function applyStatus(status: DesktopOwnerStatus): void {
		if (!started) return;
		connected = status.connected;
		if (status.connected) {
			openedAt = Date.now();
		} else if (status.gapSince !== null && lastDisconnectAt === null) {
			lastDisconnectAt = status.gapSince;
		}
	}

	return {
		get connected(): boolean {
			return connected;
		},
		get reconnectedAt(): number | null {
			return reconnectedAt;
		},
		start(): void {
			started = true;
			void (async () => {
				await ensureListener();
				if (!started) return;
				try {
					applyStatus(await bridge.start());
				} catch (err) {
					console.warn('events: desktop owner unavailable', err);
				}
			})();
		},
		resume(force = false): void {
			if (!started) return;
			if (!force && connected) return;
			if (force) noteDrop();
			void (async () => {
				try {
					applyStatus(await bridge.resume(force));
				} catch (err) {
					console.warn('events: desktop owner resume failed', err);
				}
			})();
		},
		stop(): void {
			started = false;
			if (unlisten) {
				unlisten();
				unlisten = null;
			}
			listening = null;
			connected = false;
			openedAt = null;
			lastDisconnectAt = null;
		},
		on(scope: EventScope, handler: EventHandler): () => void {
			let set = handlers.get(scope);
			if (!set) {
				// eslint-disable-next-line svelte/prefer-svelte-reactivity
				set = new Set();
				handlers.set(scope, set);
			}
			set.add(handler);
			return () => {
				set.delete(handler);
			};
		}
	};
}
