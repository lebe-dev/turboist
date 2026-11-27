import { beforeEach, describe, expect, it, vi } from 'vitest';

const platform = vi.hoisted(() => ({ desktop: true }));
const invoke = vi.hoisted(() => vi.fn(async (_command: string, _args: { visible: boolean }) => {}));

vi.mock('$lib/native/platform', () => ({
	isDesktopPlatform: () => platform.desktop
}));

vi.mock('@tauri-apps/api/core', () => ({ invoke }));

const STORAGE_KEY = 'turboist:window-titlebar';

function stubLocalStorage(): void {
	const data = new Map<string, string>();
	Object.defineProperty(window, 'localStorage', {
		configurable: true,
		value: {
			getItem: (key: string) => data.get(key) ?? null,
			setItem: (key: string, value: string) => {
				data.set(key, String(value));
			},
			removeItem: (key: string) => {
				data.delete(key);
			},
			clear: () => data.clear(),
			key: (index: number) => [...data.keys()][index] ?? null,
			get length() {
				return data.size;
			}
		}
	});
}

async function loadStore() {
	vi.resetModules();
	const { windowChromeStore } = await import('./windowChrome.svelte');
	return windowChromeStore;
}

beforeEach(() => {
	platform.desktop = true;
	invoke.mockReset();
	invoke.mockResolvedValue(undefined);
	stubLocalStorage();
});

describe('windowChromeStore', () => {
	it('opens without the native title bar by default', async () => {
		const store = await loadStore();
		await store.apply();
		expect(store.titlebarVisible).toBe(false);
		expect(invoke).not.toHaveBeenCalled();
	});

	it('applies the saved choice at startup', async () => {
		localStorage.setItem(STORAGE_KEY, '1');
		const store = await loadStore();

		expect(store.titlebarVisible).toBe(true);
		await store.apply();
		expect(invoke).toHaveBeenCalledWith('desktop_set_titlebar_visible', { visible: true });
	});

	it('toggles the frame and persists the choice', async () => {
		const store = await loadStore();

		await store.toggle();
		expect(store.titlebarVisible).toBe(true);
		expect(invoke).toHaveBeenLastCalledWith('desktop_set_titlebar_visible', { visible: true });
		expect(localStorage.getItem(STORAGE_KEY)).toBe('1');

		await store.toggle();
		expect(store.titlebarVisible).toBe(false);
		expect(invoke).toHaveBeenLastCalledWith('desktop_set_titlebar_visible', { visible: false });
		expect(localStorage.getItem(STORAGE_KEY)).toBe('0');
	});

	it('reverts the choice when the shell refuses to change the frame', async () => {
		const store = await loadStore();
		invoke.mockRejectedValueOnce(new Error('not allowed'));

		await store.toggle();
		expect(store.titlebarVisible).toBe(false);
		expect(localStorage.getItem(STORAGE_KEY)).toBe('0');
	});

	it('does nothing outside the desktop shell', async () => {
		platform.desktop = false;
		const store = await loadStore();

		await store.apply();
		await store.toggle();
		expect(store.titlebarVisible).toBe(false);
		expect(invoke).not.toHaveBeenCalled();
	});
});
