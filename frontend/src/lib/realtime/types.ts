export type EventScope =
	| 'tasks'
	| 'calendar'
	| 'inbox'
	| 'projects'
	| 'labels'
	| 'contexts'
	| 'sections'
	| 'plan'
	| 'settings';

export type EventHandler = (scope: EventScope) => void;

/**
 * The surface the app shell consumes. The browser and desktop implementations
 * differ only in who owns the connection: the browser client re-handshakes with
 * its own backoff, while the desktop client reflects the single Rust owner.
 */
export interface EventsClient {
	readonly connected: boolean;
	readonly reconnectedAt: number | null;
	start(): void;
	resume(force?: boolean): void;
	stop(): void;
	on(scope: EventScope, handler: EventHandler): () => void;
}
