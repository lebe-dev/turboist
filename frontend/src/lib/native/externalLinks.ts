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
