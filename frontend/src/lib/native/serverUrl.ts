import { Preferences } from '@capacitor/preferences';
import { getPlatform } from './platform';

// The remote API base URL entered by the user on first shell launch. It is
// configuration, not a secret. iOS keeps it in Preferences; the desktop shell
// keeps it in the webview localStorage (a persistent store under the frozen
// bundle identifier). On web this module is inert: the base URL is always ''
// (same-origin) and nothing is persisted.

const KEY = 'serverUrl';
const DESKTOP_KEY = 'turboist.desktop.serverUrl';
let cached = '';

/** Strip a trailing slash so it composes with API paths that start with '/'. */
export function normalizeServerUrl(raw: string): string {
	return raw.trim().replace(/\/+$/, '');
}

function desktopStorage(): Storage | null {
	try {
		return typeof window === 'undefined' ? null : window.localStorage;
	} catch {
		return null;
	}
}

/**
 * Load the persisted server URL into the module cache. Returns '' on web (and
 * when nothing is stored yet). Call once during app bootstrap, before any
 * ApiClient is constructed.
 */
export async function loadServerUrl(): Promise<string> {
	const platform = getPlatform();
	if (platform === 'desktop') {
		cached = desktopStorage()?.getItem(DESKTOP_KEY) ?? '';
		return cached;
	}
	if (platform !== 'ios') {
		cached = '';
		return '';
	}
	const { value } = await Preferences.get({ key: KEY });
	cached = value ?? '';
	return cached;
}

/** Synchronous accessor - valid only after loadServerUrl() has resolved. */
export function getServerUrl(): string {
	return cached;
}

export async function saveServerUrl(url: string): Promise<void> {
	cached = normalizeServerUrl(url);
	if (getPlatform() === 'desktop') {
		desktopStorage()?.setItem(DESKTOP_KEY, cached);
		return;
	}
	await Preferences.set({ key: KEY, value: cached });
}

export async function clearServerUrl(): Promise<void> {
	cached = '';
	if (getPlatform() === 'desktop') {
		desktopStorage()?.removeItem(DESKTOP_KEY);
		return;
	}
	await Preferences.remove({ key: KEY });
}
