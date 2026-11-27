import * as Sentry from '@sentry/sveltekit';
import { getPlatform, isNativePlatform } from '$lib/native/platform';
import { getServerUrl } from '$lib/native/serverUrl';
import { platformFetch } from '$lib/native/fetch';
import { tauriDesktopIpc, type DesktopSystemInfo } from '$lib/native/desktopIpc';
import { ApiError } from '$lib/api/errors';

interface RuntimeConfig {
	sentry?: {
		dsn?: string;
		environment?: string;
	};
}

let initPromise: Promise<void> | null = null;

/**
 * Initialise Sentry from runtime configuration served by the backend.
 *
 * The DSN is intentionally NOT baked into the static bundle: we fetch it from
 * the public `GET /api/config` endpoint at startup so the same build works
 * across deploys (and so Sentry can be toggled without rebuilding the SPA). A
 * blank DSN — or an unreachable config endpoint — leaves Sentry disabled; that
 * is non-fatal, telemetry is best-effort and must never block the app.
 *
 * Singleflight, not a boolean guard: `hooks.client.ts` fires this without
 * awaiting it and the root `+layout.svelte` awaits it moments later, so a flag
 * set at the *end* of the body cannot latch in time — both callers would fetch
 * `/api/config`. Sharing the in-flight promise collapses them into one request,
 * and keeping it after it settles means a blank DSN (which returns before
 * `Sentry.init`) never refetches on a later call either.
 */
export function initSentry(): Promise<void> {
	// Native: nothing to fetch until the server URL is entered on first launch.
	// +layout.svelte re-calls initSentry() once the URL is known, so this path
	// must NOT latch the promise. Web keeps the same-origin path ('' + '/api/config').
	if (isNativePlatform() && !getServerUrl()) return Promise.resolve();

	// The cached promise must never reject: a rejection would be replayed to
	// every later caller (notably the native retry after onConnect) and, since
	// +layout.svelte awaits this during boot, would take the app down over
	// best-effort telemetry.
	initPromise ??= doInit().catch((err) => {
		console.warn('Sentry initialisation failed; running without error reporting', err);
	});
	return initPromise;
}

async function doInit(): Promise<void> {
	let config: RuntimeConfig;
	try {
		const res = await platformFetch()(`${getServerUrl()}/api/config`, {
			headers: { accept: 'application/json' }
		});
		if (!res.ok) {
			console.warn(`Sentry config unavailable: /api/config returned ${res.status}`);
			return;
		}
		config = (await res.json()) as RuntimeConfig;
	} catch (err) {
		console.warn('Sentry config fetch failed; running without error reporting', err);
		return;
	}

	const dsn = config.sentry?.dsn;
	if (!dsn) return;

	const desktop = getPlatform() === 'desktop';
	const systemInfo = desktop ? await readDesktopSystemInfo() : null;

	Sentry.init({
		dsn,
		environment: config.sentry?.environment || undefined,
		release: __APP_VERSION__,
		// Errors only — no performance tracing.
		tracesSampleRate: 0,
		// The desktop webview cannot post to Sentry directly: its content
		// security policy allows network access only to the shell's local
		// origin. The envelope goes through the same-origin tunnel instead,
		// and a custom transport sends it over the native IPC link.
		...(desktop
			? {
					tunnel: `${getServerUrl()}/api/sentry-tunnel`,
					transport: createDesktopTransport
				}
			: {}),
		...(desktop ? { initialScope: desktopScope(systemInfo) } : {}),
		// Stale-chunk errors after a deploy: the client still references old
		// hashed asset URLs that no longer exist on the server. Not actionable —
		// the preloadError handler in +layout.svelte reloads the page to recover.
		ignoreErrors: [
			/Failed to fetch dynamically imported module/i,
			/Importing a module script failed/i,
			/error loading dynamically imported module/i
		],
		// Offline degradation (lib/offline/) is expected behavior, not a bug to
		// track — and attempting the report would itself just fail the same way
		// (ERR_INTERNET_DISCONNECTED), adding noise for nothing. ApiClient wraps
		// every failed fetch as ApiError('network_error', …, 0), so drop those
		// here rather than at each call site.
		beforeSend(event, hint) {
			const err = hint?.originalException;
			if (err instanceof ApiError && err.code === 'network_error') return null;
			return event;
		}
	});
}

async function readDesktopSystemInfo(): Promise<DesktopSystemInfo | null> {
	try {
		return await tauriDesktopIpc.systemInfo();
	} catch (err) {
		console.warn('desktop system info unavailable', err);
		return null;
	}
}

/** Tags every desktop event with the shell component and the host OS. */
function desktopScope(info: DesktopSystemInfo | null) {
	const tags: Record<string, string> = { component: 'desktop' };
	if (info) {
		tags['os.name'] = info.os;
		if (info.version) tags['os.version'] = info.version;
		if (info.arch) tags['os.arch'] = info.arch;
	}
	return {
		tags,
		...(info
			? { contexts: { os: { name: info.os, version: info.version } } }
			: {})
	};
}

/**
 * Sends envelopes over the desktop IPC link instead of the webview's fetch.
 * The request goes to the pinned server origin, which forwards it to Sentry.
 */
function createDesktopTransport(
	options: Parameters<
		NonNullable<Parameters<typeof Sentry.init>[0]['transport']>
	>[0]
) {
	return Sentry.createTransport(options, async (request) => {
		const body =
			typeof request.body === 'string'
				? request.body
				: new TextDecoder().decode(request.body);
		const res = await platformFetch()(options.url, {
			method: 'POST',
			body,
			headers: { 'content-type': 'application/x-sentry-envelope' }
		});
		return {
			statusCode: res.status,
			headers: {
				'x-sentry-rate-limits': res.headers.get('x-sentry-rate-limits'),
				'retry-after': res.headers.get('retry-after')
			}
		};
	});
}
