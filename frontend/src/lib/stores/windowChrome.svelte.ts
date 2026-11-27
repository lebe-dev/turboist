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

	/** Applies the stored choice after the window is created. */
	async apply(): Promise<void> {
		await this.set(this.titlebarVisible);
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
			const { getCurrentWindow } = await import('@tauri-apps/api/window');
			await getCurrentWindow().setDecorations(visible);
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
