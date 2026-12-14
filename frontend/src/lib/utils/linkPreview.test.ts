import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient } from '$lib/api/client';
import { ApiError } from '$lib/api/errors';
import { linkPreview } from '$lib/api/endpoints/linkPreview';
import type { LinkPreviewResponse } from '$lib/api/types';
import type { QuickAddMetadata } from '$lib/utils/quickAddDraft';
import {
	PREVIEW_DEBOUNCE_MS,
	createLinkPreviewScheduler,
	isPreviewEligibleUrl,
	requestedPreviewUrl
} from './linkPreview';

const LINK = 'https://example.com/blog/post';
const OTHER = 'https://example.org/another';

function response(url: string, title = `Page ${url}`): LinkPreviewResponse {
	return { url, title, description: `Summary ${url}`, fallback: false };
}

function deferred<T>(): {
	promise: Promise<T>;
	resolve: (value: T) => void;
	reject: (reason?: unknown) => void;
} {
	let resolve!: (value: T) => void;
	let reject!: (reason?: unknown) => void;
	const promise = new Promise<T>((done, fail) => {
		resolve = done;
		reject = fail;
	});
	return { promise, resolve, reject };
}

describe('isPreviewEligibleUrl', () => {
	it('accepts a complete public https link', () => {
		expect(isPreviewEligibleUrl(LINK)).toBe(true);
		expect(isPreviewEligibleUrl('https://example.com/post?id=7#top')).toBe(true);
		expect(isPreviewEligibleUrl('HTTPS://EXAMPLE.COM/post')).toBe(true);
		expect(isPreviewEligibleUrl('  https://example.com/post  ')).toBe(true);
	});

	it('rejects other schemes and plain text', () => {
		expect(isPreviewEligibleUrl('http://example.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('ftp://example.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('example.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('Read https://example.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('')).toBe(false);
	});

	it('rejects whitespace, credentials and unusual ports', () => {
		expect(isPreviewEligibleUrl('https://exa mple.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://user:secret@example.com/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://example.com:8443/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://example.com:443/post')).toBe(true);
	});

	it('rejects local, reserved and non-domain hosts', () => {
		expect(isPreviewEligibleUrl('https://localhost/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://nas.local/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://box.home.arpa/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://intranet/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://127.0.0.1/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://[::1]/post')).toBe(false);
		expect(isPreviewEligibleUrl('https://example.123/post')).toBe(false);
	});

	it('rejects a link longer than the server limit', () => {
		const long = `https://example.com/${'a'.repeat(2048)}`;
		expect(isPreviewEligibleUrl(long)).toBe(false);
	});
});

describe('requestedPreviewUrl', () => {
	it('returns a bare link title and nothing else', () => {
		expect(requestedPreviewUrl({ title: LINK, url: LINK })).toBe(LINK);
		expect(requestedPreviewUrl({ title: ` ${LINK} `, url: null })).toBe(LINK);
		expect(requestedPreviewUrl({ title: `Read ${LINK}`, url: LINK })).toBeNull();
		expect(requestedPreviewUrl({ title: 'Buy milk', url: null })).toBeNull();
		expect(requestedPreviewUrl({ title: 'http://example.com', url: null })).toBeNull();
	});
});

interface Harness {
	state: { url: string | null };
	applied: QuickAddMetadata[];
	loadingEvents: boolean[];
	request: ReturnType<typeof vi.fn>;
	scheduler: ReturnType<typeof createLinkPreviewScheduler>;
}

function harness(
	url: string | null,
	options: { enabled?: () => boolean; resolve?: (url: string) => Promise<LinkPreviewResponse> } = {}
): Harness {
	const state = { url };
	const applied: QuickAddMetadata[] = [];
	const loadingEvents: boolean[] = [];
	const request = vi.fn(
		options.resolve ?? (async (requested: string) => response(requested, `Page ${requested}`))
	);
	const scheduler = createLinkPreviewScheduler({
		getRequestUrl: () => state.url,
		apply: (metadata) => applied.push(metadata),
		request,
		enabled: options.enabled ?? (() => true),
		onLoadingChange: (loading) => loadingEvents.push(loading)
	});
	return { state, applied, loadingEvents, request, scheduler };
}

async function flush(): Promise<void> {
	await Promise.resolve();
	await Promise.resolve();
	await Promise.resolve();
}

describe('createLinkPreviewScheduler', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('debounces rapid link changes into one request for the final link', async () => {
		vi.useFakeTimers();
		const { state, request, scheduler } = harness(LINK);
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 100);
		expect(request).not.toHaveBeenCalled();

		state.url = OTHER;
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(request).toHaveBeenCalledTimes(1);
		expect(request).toHaveBeenCalledWith(OTHER);
	});

	it('applies metadata while the draft still shows the requested link', async () => {
		vi.useFakeTimers();
		const { applied, scheduler } = harness(LINK);
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flush();
		expect(applied).toEqual([{ title: `Page ${LINK}`, description: `Summary ${LINK}` }]);
	});

	it('discards a reply whose link is no longer in the draft', async () => {
		vi.useFakeTimers();
		const pending = deferred<LinkPreviewResponse>();
		const { state, applied, scheduler } = harness(LINK, { resolve: () => pending.promise });
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);

		state.url = OTHER;
		scheduler.sync();
		pending.resolve(response(LINK));
		await flush();
		expect(applied).toEqual([]);
	});

	it('discards a reply that echoes a different link', async () => {
		vi.useFakeTimers();
		const { applied, scheduler } = harness(LINK, {
			resolve: async () => response(OTHER)
		});
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flush();
		expect(applied).toEqual([]);
	});

	it('discards everything after cancel, which is what submit does', async () => {
		vi.useFakeTimers();
		const pending = deferred<LinkPreviewResponse>();
		const { applied, request, scheduler } = harness(LINK, { resolve: () => pending.promise });
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		scheduler.cancel();
		pending.resolve(response(LINK));
		await flush();
		expect(applied).toEqual([]);

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 2);
		expect(request).toHaveBeenCalledTimes(2);
	});

	it('makes no request while the capability gate is closed', async () => {
		vi.useFakeTimers();
		let enabled = false;
		const { applied, request, scheduler } = harness(LINK, { enabled: () => enabled });
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 2);
		expect(request).not.toHaveBeenCalled();
		expect(applied).toEqual([]);

		enabled = true;
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flush();
		expect(request).toHaveBeenCalledTimes(1);
		expect(applied).toHaveLength(1);
	});

	it('does not repeat a request for the same link and reapplies a settled answer', async () => {
		vi.useFakeTimers();
		const { state, applied, request, scheduler } = harness(LINK);
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flush();
		expect(applied).toHaveLength(1);

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(request).toHaveBeenCalledTimes(1);
		expect(applied).toHaveLength(1);

		state.url = null;
		scheduler.sync();
		state.url = LINK;
		scheduler.sync();
		await flush();
		expect(request).toHaveBeenCalledTimes(1);
		expect(applied).toHaveLength(2);
	});

	it('stays silent and does not retry after a failed request', async () => {
		vi.useFakeTimers();
		const { applied, request, scheduler } = harness(LINK, {
			resolve: async () => {
				throw new ApiError('link_preview_timeout', 'timed out', 504);
			}
		});
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		await flush();
		expect(applied).toEqual([]);

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS * 2);
		expect(request).toHaveBeenCalledTimes(1);
	});

	it('is not loading during debounce, enters loading when request starts, and clears on response', async () => {
		vi.useFakeTimers();
		const pending = deferred<LinkPreviewResponse>();
		const { loadingEvents, scheduler } = harness(LINK, { resolve: () => pending.promise });

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([]);

		await vi.advanceTimersByTimeAsync(1);
		expect(scheduler.isLoading()).toBe(true);
		expect(loadingEvents).toEqual([true]);

		// Repeated syncs while in flight do not emit duplicate loading events.
		scheduler.sync();
		expect(loadingEvents).toEqual([true]);

		pending.resolve(response(LINK));
		await flush();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);
	});

	it('clears loading when the request fails', async () => {
		vi.useFakeTimers();
		const pending = deferred<LinkPreviewResponse>();
		const { loadingEvents, scheduler } = harness(LINK, { resolve: () => pending.promise });

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		pending.reject(new ApiError('link_preview_timeout', 'timed out', 504));
		await flush();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);
	});

	it('clears loading when input changes to non-URL text or another URL', async () => {
		vi.useFakeTimers();
		const first = deferred<LinkPreviewResponse>();
		const { state, loadingEvents, scheduler } = harness(LINK, { resolve: () => first.promise });

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		state.url = null;
		scheduler.sync();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);

		// Redundant sync with null does not emit another false.
		scheduler.sync();
		expect(loadingEvents).toEqual([true, false]);

		// Changing to another URL stays not-loading during debounce.
		state.url = OTHER;
		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS - 1);
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);
	});

	it('clears loading on cancel and does not emit when already idle', async () => {
		vi.useFakeTimers();
		const pending = deferred<LinkPreviewResponse>();
		const { loadingEvents, scheduler } = harness(LINK, { resolve: () => pending.promise });

		scheduler.cancel();
		expect(loadingEvents).toEqual([]);

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		scheduler.cancel();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);

		pending.resolve(response(LINK));
		await flush();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false]);
	});

	it('does not let a stale request clear loading of a newer in-flight request', async () => {
		vi.useFakeTimers();
		const first = deferred<LinkPreviewResponse>();
		const second = deferred<LinkPreviewResponse>();
		let calls = 0;
		const { state, applied, loadingEvents, scheduler } = harness(LINK, {
			resolve: () => {
				calls += 1;
				return calls === 1 ? first.promise : second.promise;
			}
		});

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		state.url = OTHER;
		scheduler.sync();
		expect(scheduler.isLoading()).toBe(false);

		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);
		expect(loadingEvents).toEqual([true, false, true]);

		// Stale first request resolves while second is still in flight.
		first.resolve(response(LINK));
		await flush();
		expect(scheduler.isLoading()).toBe(true);
		expect(loadingEvents).toEqual([true, false, true]);
		expect(applied).toEqual([]);

		// Second request resolves and clears loading.
		second.resolve(response(OTHER));
		await flush();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false, true, false]);
		expect(applied).toEqual([{ title: `Page ${OTHER}`, description: `Summary ${OTHER}` }]);
	});

	it('does not let a stale same-URL request after cancel clear loading of a reissued request', async () => {
		vi.useFakeTimers();
		const first = deferred<LinkPreviewResponse>();
		const second = deferred<LinkPreviewResponse>();
		let calls = 0;
		const { loadingEvents, scheduler } = harness(LINK, {
			resolve: () => {
				calls += 1;
				return calls === 1 ? first.promise : second.promise;
			}
		});

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		scheduler.cancel();
		expect(scheduler.isLoading()).toBe(false);

		scheduler.sync();
		await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
		expect(scheduler.isLoading()).toBe(true);

		// First request fails after the second same-URL request is already in flight.
		first.reject(new ApiError('link_preview_timeout', 'timed out', 504));
		await flush();
		expect(scheduler.isLoading()).toBe(true);
		expect(loadingEvents).toEqual([true, false, true]);

		second.resolve(response(LINK));
		await flush();
		expect(scheduler.isLoading()).toBe(false);
		expect(loadingEvents).toEqual([true, false, true, false]);
	});
});

describe('linkPreview endpoint', () => {
	function recordingClient(
		status: number,
		body: unknown
	): { client: ApiClient; calls: RequestInit[] } {
		const calls: RequestInit[] = [];
		const client = new ApiClient({
			baseUrl: 'https://todo.example.com',
			fetchImpl: async (_input, init) => {
				calls.push(init ?? {});
				return new Response(JSON.stringify(body), {
					status,
					headers: { 'content-type': 'application/json' }
				});
			},
			getAccessToken: () => null,
			setAccessToken: () => {},
			onRefreshFailure: () => {}
		});
		return { client, calls };
	}

	it('posts only the link and returns the metadata fields', async () => {
		const seen: string[] = [];
		const client = new ApiClient({
			baseUrl: 'https://todo.example.com',
			fetchImpl: async (input) => {
				seen.push(String(input));
				return new Response(JSON.stringify(response(LINK, 'Article "Post"')), {
					status: 200,
					headers: { 'content-type': 'application/json' }
				});
			},
			getAccessToken: () => null,
			setAccessToken: () => {},
			onRefreshFailure: () => {}
		});
		const result = await linkPreview.preview(client, LINK);
		expect(seen).toEqual(['https://todo.example.com/api/v1/link-preview']);
		expect(result).toEqual({
			url: LINK,
			title: 'Article "Post"',
			description: `Summary ${LINK}`,
			fallback: false
		});
	});

	it('sends the url body and nothing else', async () => {
		const { client, calls } = recordingClient(200, response(LINK));
		await linkPreview.preview(client, LINK);
		expect(calls[0].method).toBe('POST');
		expect(JSON.parse(String(calls[0].body))).toEqual({ url: LINK });
	});

	it('surfaces a preview timeout as an ApiError', async () => {
		const { client } = recordingClient(504, {
			error: { code: 'link_preview_timeout', message: 'deadline exceeded' }
		});
		await expect(linkPreview.preview(client, LINK)).rejects.toMatchObject({
			code: 'link_preview_timeout',
			status: 504
		});
	});
});
