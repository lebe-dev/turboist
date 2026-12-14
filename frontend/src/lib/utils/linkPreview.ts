import type { LinkPreviewResponse } from '$lib/api/types';
import type { QuickAddDraft, QuickAddMetadata } from '$lib/utils/quickAddDraft';

/** How long input has to pause before one preview request is sent. */
export const PREVIEW_DEBOUNCE_MS = 600;

const MAX_URL_BYTES = 2048;

// Names that never denote a public site. Mirrors the server's link-title
// validation, so an ineligible link is never sent to the preview endpoint at
// all; the server validates again.
const RESERVED_SUFFIXES = [
	'localhost',
	'local',
	'internal',
	'lan',
	'home',
	'home.arpa',
	'corp',
	'intranet',
	'private',
	'test',
	'invalid',
	'example',
	'onion',
	'localdomain'
];

/**
 * True when a value is exactly one complete public https link, the only input
 * the preview endpoint accepts. The link must be the whole input: text around
 * it is a draft, not a link to inspect.
 */
export function isPreviewEligibleUrl(value: string): boolean {
	const candidate = value.trim();
	if (!candidate || new TextEncoder().encode(candidate).length > MAX_URL_BYTES) return false;
	if (/\s/.test(candidate)) return false;
	if (!/^https:\/\//i.test(candidate)) return false;
	let url: URL;
	try {
		url = new URL(candidate);
	} catch {
		return false;
	}
	if (url.protocol !== 'https:') return false;
	if (url.username || url.password) return false;
	if (url.port !== '' && url.port !== '443') return false;
	return isPublicHostname(url.hostname);
}

/** A public DNS name, never an IP literal or a reserved local suffix. */
function isPublicHostname(raw: string): boolean {
	const host = raw.toLowerCase().replace(/\.$/, '');
	if (!host || host.length > 253) return false;
	const labels = host.split('.');
	if (labels.length < 2) return false;
	if (!labels.every(isValidLabel)) return false;
	const tld = labels[labels.length - 1];
	if (/^[0-9]+$/.test(tld) || tld.startsWith('0x')) return false;
	return !RESERVED_SUFFIXES.some((suffix) => host === suffix || host.endsWith(`.${suffix}`));
}

function isValidLabel(label: string): boolean {
	// `URL` already converts internationalised names to punycode.
	return label.length <= 63 && /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(label);
}

/**
 * The URL the current draft would preview: the title exactly as a person
 * pasted, dropped or typed it, and nothing else. Null when the title carries
 * prose or is not an eligible public link.
 */
export function requestedPreviewUrl(draft: Pick<QuickAddDraft, 'title' | 'url'>): string | null {
	const title = draft.title.trim();
	return isPreviewEligibleUrl(title) ? title : null;
}

export interface LinkPreviewSchedulerOptions {
	/** The eligible URL of the draft right now, or null. */
	getRequestUrl: () => string | null;
	/** Apply accepted metadata to the draft. */
	apply: (metadata: QuickAddMetadata) => void;
	request: (url: string) => Promise<LinkPreviewResponse>;
	/** Capability and feature gate, checked before a request is scheduled. */
	enabled: () => boolean;
	/** Called when the in-flight request loading state changes. */
	onLoadingChange?: (loading: boolean) => void;
	debounceMs?: number;
}

export interface LinkPreviewScheduler {
	/**
	 * Reconcile with the current draft. Safe to call on every input event: it
	 * only schedules one debounced request per URL, and it never blocks a save.
	 */
	sync(): void;
	/** Drop the pending debounce and ignore any in-flight answer. */
	cancel(): void;
	/** Whether a preview network request is currently in flight for the active draft. */
	isLoading(): boolean;
}

/**
 * Debounced, discardable preview requests for the Quick Add draft.
 *
 * Response handling follows two rules: a reply only applies while the draft
 * still shows the requested URL, and a reply is never applied twice for the
 * same link. A failure stays silent because the draft is saved with the link
 * as typed.
 */
export function createLinkPreviewScheduler(
	options: LinkPreviewSchedulerOptions
): LinkPreviewScheduler {
	const debounceMs = options.debounceMs ?? PREVIEW_DEBOUNCE_MS;
	let timer: ReturnType<typeof setTimeout> | null = null;
	let current: string | null = null;
	let inFlight: string | null = null;
	let inFlightId: number | null = null;
	let requestSeq = 0;
	let loading = false;
	let attempted: string | null = null;
	let applied: string | null = null;
	let settled: { url: string; metadata: QuickAddMetadata } | null = null;
	let epoch = 0;

	function setLoading(next: boolean): void {
		if (loading === next) return;
		loading = next;
		options.onLoadingChange?.(next);
	}

	function finishRequest(requestId: number): void {
		if (inFlightId !== requestId) return;
		inFlight = null;
		inFlightId = null;
		setLoading(false);
	}

	function clearTimer(): void {
		if (timer === null) return;
		clearTimeout(timer);
		timer = null;
	}

	function applyMetadata(url: string, metadata: QuickAddMetadata): void {
		if (options.getRequestUrl() !== url) return;
		applied = url;
		options.apply(metadata);
	}

	function issue(url: string, issuedEpoch: number): void {
		requestSeq += 1;
		const requestId = requestSeq;
		attempted = url;
		inFlight = url;
		inFlightId = requestId;
		setLoading(true);
		void Promise.resolve()
			.then(() => options.request(url))
			.then((response) => {
				finishRequest(requestId);
				if (issuedEpoch !== epoch) return;
				if (response.url !== url) return;
				if (options.getRequestUrl() !== url) return;
				settled = {
					url,
					metadata: { title: response.title, description: response.description }
				};
				applyMetadata(url, settled.metadata);
			})
			.catch(() => {
				// 503, 504, offline and an old server are expected states, not
				// errors: the link is saved as typed.
			})
			.finally(() => {
				finishRequest(requestId);
			});
	}

	function sync(): void {
		const url = options.getRequestUrl();
		if (url !== current) {
			current = url;
			clearTimer();
			inFlight = null;
			inFlightId = null;
			setLoading(false);
			// A different link is a different draft state; the same link can
			// still be filled again after the user replaced the draft.
			applied = null;
		}
		if (!url) return;
		if (settled?.url === url) {
			if (applied !== url) applyMetadata(url, settled.metadata);
			return;
		}
		if (!options.enabled()) return;
		if (inFlight === url || attempted === url) return;
		if (timer !== null) return;
		const issuedEpoch = epoch;
		timer = setTimeout(() => {
			timer = null;
			if (!options.enabled()) return;
			issue(url, issuedEpoch);
		}, debounceMs);
	}

	function cancel(): void {
		epoch += 1;
		clearTimer();
		current = null;
		inFlight = null;
		inFlightId = null;
		attempted = null;
		applied = null;
		settled = null;
		setLoading(false);
	}

	function isLoading(): boolean {
		return loading;
	}

	return { sync, cancel, isLoading };
}
