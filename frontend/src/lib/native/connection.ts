import { normalizeServerUrl } from './serverUrl';
import { getPlatform } from './platform';
import { tauriDesktopIpc, type DesktopIpc } from './desktopIpc';

/**
 * Public server capabilities that decide whether a shell can sign in. The flag
 * is authoritative; a server version string is never consulted.
 */
export interface ServerCapabilities {
	desktopSessions: boolean;
	linkPreview?: boolean;
}

export type ProbeFailure = 'invalid' | 'insecure' | 'unreachable' | 'outdated';

export type ProbeResult =
	| { ok: true; baseUrl: string; capabilities: ServerCapabilities }
	| { ok: false; reason: ProbeFailure };

// Unknown until a desktop probe answers. The login guard treats "unknown" as
// allowed so an unreachable server can still reach the offline session path.
let desktopSessionSupport: boolean | null = null;

export function setDesktopSessionSupport(supported: boolean | null): void {
	desktopSessionSupport = supported;
}

export function isDesktopServerOutdated(): boolean {
	return desktopSessionSupport === false;
}

export function hasConfirmedDesktopSupport(): boolean {
	return desktopSessionSupport !== false;
}

interface PublicConfigPayload {
	capabilities?: { desktopSessions?: boolean; linkPreview?: boolean };
}

/**
 * Resolve and confirm a server. On the desktop shell this pins the origin in
 * the native transport and requires `capabilities.desktopSessions`; the web and
 * iOS clients keep their existing reachability probe and do not depend on the
 * capability.
 */
export async function probeServer(
	rawUrl: string,
	ipc: DesktopIpc = tauriDesktopIpc
): Promise<ProbeResult> {
	const baseUrl = normalizeServerUrl(rawUrl);
	const platform = getPlatform();
	if (platform === 'desktop') {
		if (/^http:\/\//i.test(baseUrl)) return { ok: false, reason: 'insecure' };
		const parsed = parseHttpsOrigin(baseUrl);
		if (!parsed) return { ok: false, reason: 'invalid' };
		let response;
		try {
			const pinned = await ipc.setOrigin(parsed);
			response = await ipc.request({
				method: 'GET',
				path: '/api/config',
				headers: { accept: 'application/json' },
				body: null
			});
			return finishDesktopProbe(pinned, response);
		} catch {
			return { ok: false, reason: 'unreachable' };
		}
	}

	try {
		const res = await fetch(`${baseUrl}/api/config`, {
			headers: { accept: 'application/json' }
		});
		if (!res.ok) return { ok: false, reason: 'unreachable' };
		const config = (await res.json()) as PublicConfigPayload;
		return {
			ok: true,
			baseUrl,
			capabilities: {
				desktopSessions: config.capabilities?.desktopSessions === true,
				linkPreview: config.capabilities?.linkPreview === true
			}
		};
	} catch {
		return { ok: false, reason: 'unreachable' };
	}
}

function finishDesktopProbe(
	pinned: string,
	response: { status: number; body: string }
): ProbeResult {
	if (response.status !== 200) return { ok: false, reason: 'unreachable' };
	let config: PublicConfigPayload;
	try {
		config = JSON.parse(response.body) as PublicConfigPayload;
	} catch {
		return { ok: false, reason: 'unreachable' };
	}
	const supported = config.capabilities?.desktopSessions === true;
	setDesktopSessionSupport(supported);
	if (!supported) return { ok: false, reason: 'outdated' };
	return {
		ok: true,
		baseUrl: pinned,
		capabilities: {
			desktopSessions: true,
			linkPreview: config.capabilities?.linkPreview === true
		}
	};
}

/** A bare `https://host[:port]` origin, or null. */
export function parseHttpsOrigin(value: string): string | null {
	try {
		const url = new URL(value);
		if (url.protocol !== 'https:') return null;
		if (!url.hostname) return null;
		if (url.username || url.password) return null;
		if (url.pathname !== '/' || url.search || url.hash) return null;
		return url.origin;
	} catch {
		return null;
	}
}
