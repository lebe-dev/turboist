import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./platform', () => ({
	getPlatform: () => 'desktop'
}));

const DESKTOP_KEY = 'turboist.desktop.serverUrl';
const IOS_KEY = 'serverUrl';

let storage: Map<string, string>;

function stubLocalStorage(): void {
	storage = new Map();
	Object.defineProperty(window, 'localStorage', {
		configurable: true,
		value: {
			getItem: (key: string) => storage.get(key) ?? null,
			setItem: (key: string, value: string) => {
				storage.set(key, String(value));
			},
			removeItem: (key: string) => {
				storage.delete(key);
			}
		}
	});
}

async function loadServerUrlModule() {
	vi.resetModules();
	return import('./serverUrl');
}

beforeEach(() => {
	stubLocalStorage();
});

describe('desktop server URL store', () => {
	it('persists the normalized origin under the desktop key', async () => {
		const { saveServerUrl } = await loadServerUrlModule();

		await saveServerUrl(' https://todo.example.com/ ');

		expect(storage.get(DESKTOP_KEY)).toBe('https://todo.example.com');
		expect(storage.has(IOS_KEY)).toBe(false);
	});

	it('reads the stored origin back on the next launch', async () => {
		storage.set(DESKTOP_KEY, 'https://todo.example.com');
		const { loadServerUrl, getServerUrl } = await loadServerUrlModule();

		expect(await loadServerUrl()).toBe('https://todo.example.com');
		expect(getServerUrl()).toBe('https://todo.example.com');
	});

	it('starts without an origin when nothing was stored', async () => {
		const { loadServerUrl, getServerUrl } = await loadServerUrlModule();

		expect(await loadServerUrl()).toBe('');
		expect(getServerUrl()).toBe('');
	});

	it('clears the stored origin on logout', async () => {
		storage.set(DESKTOP_KEY, 'https://todo.example.com');
		const { loadServerUrl, clearServerUrl, getServerUrl } = await loadServerUrlModule();
		await loadServerUrl();

		await clearServerUrl();

		expect(storage.has(DESKTOP_KEY)).toBe(false);
		expect(getServerUrl()).toBe('');
	});

	it('strips the trailing slashes an address is composed with', async () => {
		const { normalizeServerUrl } = await loadServerUrlModule();

		expect(normalizeServerUrl('  https://todo.example.com//  ')).toBe('https://todo.example.com');
	});
});
