import { isDesktopPlatform } from '$lib/native/platform';

const STORAGE_KEY = 'turboist:window-titlebar';

function loadInitial(): boolean {
	if (typeof localStorage === 'undefined') return false;
	return localStorage.getItem(STORAGE_KEY) === '1';
}

/**
 * Native window frame of the desktop shell.
 *
 * The main window opens without the macOS title bar; the sidebar exposes a
 * toggle for users who prefer the system frame with its traffic lights.
 */
class WindowChromeStore {
	titlebarVisible = $state<boolean>(loadInitial());

	/** The native window already starts with its title bar hidden. */
	async apply(): Promise<void> {
		if (!isDesktopPlatform() || !this.titlebarVisible) return;
		try {
			await applyNativeTitlebar(true);
		} catch {
			this.titlebarVisible = false;
		}
	}

	async toggle(): Promise<void> {
		await this.set(!this.titlebarVisible);
	}

	async set(visible: boolean): Promise<void> {
		if (!isDesktopPlatform()) return;
		const previous = this.titlebarVisible;
		this.titlebarVisible = visible;
		this.persist();
		try {
			await applyNativeTitlebar(visible);
		} catch {
			this.titlebarVisible = previous;
			this.persist();
		}
	}

	private persist(): void {
		if (typeof localStorage === 'undefined') return;
		localStorage.setItem(STORAGE_KEY, this.titlebarVisible ? '1' : '0');
	}
}

export const windowChromeStore = new WindowChromeStore();
async function applyNativeTitlebar(visible: boolean): Promise<void> {
	const { invoke } = await import('@tauri-apps/api/core');
	await invoke('desktop_set_titlebar_visible', { visible });
}
