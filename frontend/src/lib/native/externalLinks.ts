import { isDesktopPlatform } from './platform';

function openInDefaultBrowser(url: string): void {
	void import('@tauri-apps/api/core')
		.then(({ invoke }) => invoke('desktop_open_external_url', { url }))
		.catch((error: unknown) => console.error('Could not open external link', error));
}

export function handleExternalLinkClick(event: MouseEvent): void {
	if (event.defaultPrevented || (event.button !== 0 && event.button !== 1)) return;
	if (!isDesktopPlatform() || !(event.currentTarget instanceof HTMLAnchorElement)) return;

	const link = event.currentTarget;
	if ((link.protocol !== 'https:' && link.protocol !== 'http:') || link.origin === location.origin)
		return;

	event.preventDefault();
	openInDefaultBrowser(link.href);
}

export function openExternalLink(href: string): void {
	if (typeof window === 'undefined') return;
	if (isDesktopPlatform()) {
		openInDefaultBrowser(href);
	} else {
		window.open(href, '_blank', 'noopener,noreferrer');
	}
}

/**
 * Open an OAuth URL. On desktop, hand off to the default browser so the app
 * window stays open; returns true when handled externally.
 */
export function openAuthUrl(url: string): boolean {
	if (typeof window === 'undefined') return false;
	if (isDesktopPlatform()) {
		openInDefaultBrowser(url);
		return true;
	}
	window.location.href = url;
	return false;
}
