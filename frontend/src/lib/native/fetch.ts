import { isDesktopPlatform } from './platform';
import { tauriDesktopIpc } from './desktopIpc';
import { createDesktopFetch } from './desktopFetch';

/**
 * The `fetch` a non-ApiClient caller should use. Desktop routes REST through the
 * native transport (pinned origin, allowlisted headers, no cookies); web and iOS
 * keep the platform fetch.
 */
export function platformFetch(): typeof fetch {
	if (isDesktopPlatform()) return createDesktopFetch(tauriDesktopIpc);
	return globalThis.fetch.bind(globalThis);
}
