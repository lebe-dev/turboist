import type { ClientKind } from '$lib/api/types';

// Typed access to the desktop shell's IPC surface. The Tauri API is imported
// lazily so the browser and iOS bundles never load it. Every call is injected
// through `DesktopIpc`, which keeps the transport, session and event tests
// hermetic.

export interface DesktopUser {
	id: number;
	username: string;
}

export type DesktopSessionState = 'authenticated' | 'offline' | 'anonymous';

export interface DesktopSessionStatus {
	state: DesktopSessionState;
	user: DesktopUser | null;
}

export interface DesktopRequest {
	method: string;
	path: string;
	headers: Record<string, string>;
	body: string | null;
}

export interface DesktopResponse {
	status: number;
	headers: Record<string, string>;
	body: string;
}

export interface DesktopOwnerStatus {
	streamId: number;
	connected: boolean;
	gapSince: number | null;
}

export type DesktopEventKind = 'open' | 'comment' | 'message' | 'error' | 'end';

/** Payload of the `desktop-events` event (frozen by the T01 transport). */
export interface DesktopEventPayload {
	streamId: number;
	kind: DesktopEventKind;
	event?: string | null;
	id?: string | null;
	data?: string | null;
}

export interface DesktopSessionEvent {
	state: 'signed_in' | 'rotated' | 'expired' | 'signed_out';
	user: DesktopUser | null;
}

/** Host OS details reported with desktop telemetry. */
export interface DesktopSystemInfo {
	os: string;
	version: string;
	arch: string;
}

export interface DesktopIpc {
	setOrigin(origin: string): Promise<string>;
	request(request: DesktopRequest): Promise<DesktopResponse>;
	sessionStatus(): Promise<DesktopSessionStatus>;
	sessionRestore(): Promise<DesktopSessionStatus>;
	sessionEstablish(
		access: string,
		refresh: string,
		user: DesktopUser
	): Promise<DesktopSessionStatus>;
	sessionLogout(all: boolean): Promise<void>;
	eventsOwnerStart(): Promise<DesktopOwnerStatus>;
	eventsOwnerResume(force: boolean): Promise<DesktopOwnerStatus>;
	eventsOwnerStop(): Promise<DesktopOwnerStatus>;
	systemInfo(): Promise<DesktopSystemInfo>;
	listenDesktopEvents(handler: (payload: DesktopEventPayload) => void): Promise<() => void>;
	listenSessionEvents(handler: (payload: DesktopSessionEvent) => void): Promise<() => void>;
}

async function tauriInvoke<T>(command: string, args?: Record<string, unknown>): Promise<T> {
	const { invoke } = await import('@tauri-apps/api/core');
	return invoke<T>(command, args);
}

async function tauriListen<T>(event: string, handler: (payload: T) => void): Promise<() => void> {
	const { listen } = await import('@tauri-apps/api/event');
	return listen<T>(event, (message) => handler(message.payload));
}

export const tauriDesktopIpc: DesktopIpc = {
	setOrigin(origin) {
		return tauriInvoke<string>('desktop_set_api_origin', { origin });
	},
	async request(request) {
		const response = await tauriInvoke<DesktopResponse>('desktop_request', { request });
		return response;
	},
	sessionStatus() {
		return tauriInvoke<DesktopSessionStatus>('desktop_session_status');
	},
	sessionRestore() {
		return tauriInvoke<DesktopSessionStatus>('desktop_session_restore');
	},
	sessionEstablish(access, refresh, user) {
		return tauriInvoke<DesktopSessionStatus>('desktop_session_establish', {
			access,
			refresh,
			user
		});
	},
	async sessionLogout(all) {
		await tauriInvoke<void>('desktop_session_logout', { all });
	},
	eventsOwnerStart() {
		return tauriInvoke<DesktopOwnerStatus>('desktop_events_owner_start');
	},
	eventsOwnerResume(force) {
		return tauriInvoke<DesktopOwnerStatus>('desktop_events_owner_resume', { force });
	},
	eventsOwnerStop() {
		return tauriInvoke<DesktopOwnerStatus>('desktop_events_owner_stop');
	},
	systemInfo() {
		return tauriInvoke<DesktopSystemInfo>('desktop_system_info');
	},
	listenDesktopEvents(handler) {
		return tauriListen<DesktopEventPayload>('desktop-events', handler);
	},
	listenSessionEvents(handler) {
		return tauriListen<DesktopSessionEvent>('desktop-session', handler);
	}
};

/** Client kind used on the desktop wire. */
export const DESKTOP_CLIENT_KIND: ClientKind = 'desktop';
