import type { DesktopIpc, DesktopRequest } from './desktopIpc';

/**
 * `fetch` implementation that sends every request through the Tauri transport.
 * The SPA keeps using `ApiClient` unchanged: absolute URLs are split into the
 * pinned origin's path, headers are forwarded from the allowlist, and a real
 * `Response` is rebuilt so status, ETag and JSON parsing behave exactly as on
 * the web. Redirects never reach the webview (the shell refuses to follow
 * them), and no cookie jar exists.
 */
export function createDesktopFetch(ipc: Pick<DesktopIpc, 'request'>): typeof fetch {
	return async function desktopFetch(input, init) {
		const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url);
		if (url.protocol !== 'https:') {
			throw new TypeError('desktop requests require https');
		}
		const method = (init?.method ?? 'GET').toUpperCase();
		const headers: Record<string, string> = {};
		new Headers(init?.headers ?? {}).forEach((value, key) => {
			headers[key] = value;
		});
		const body = decodeBody(init?.body);
		const request: DesktopRequest = {
			method,
			path: `${url.pathname}${url.search}`,
			headers,
			body
		};
		const response = await ipc.request(request);
		return toResponse(response);
	} as typeof fetch;
}

function decodeBody(body: BodyInit | null | undefined): string | null {
	if (body === undefined || body === null) return null;
	if (typeof body === 'string') return body;
	// The desktop session surface only carries textual bodies. Binary endpoints
	// (backup download/restore) need a separate base64 transport and are not
	// routed here.
	throw new TypeError('desktop transport supports textual request bodies only');
}

function toResponse(desktop: {
	status: number;
	headers: Record<string, string>;
	body: string;
}): Response {
	const headers = new Headers();
	for (const [key, value] of Object.entries(desktop.headers)) {
		headers.set(key, value);
	}
	// The Response constructor rejects a body for no-content statuses.
	const nullBody = desktop.status === 204 || desktop.status === 304 || desktop.status === 205;
	return new Response(nullBody ? null : desktop.body, {
		status: desktop.status,
		headers
	});
}
