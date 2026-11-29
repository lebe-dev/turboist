import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const capacitor = vi.hoisted(() => ({ native: false }));

vi.mock('@capacitor/core', () => ({
	Capacitor: {
		isNativePlatform: () => capacitor.native,
		getPlatform: () => (capacitor.native ? 'ios' : 'web')
	}
}));

async function loadPlatform() {
	vi.resetModules();
	return import('./platform');
}

function markDesktop(): void {
	(window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ = {};
}

function unmarkDesktop(): void {
	delete (window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__;
}

beforeEach(() => {
	capacitor.native = false;
	unmarkDesktop();
});

afterEach(() => {
	unmarkDesktop();
});

describe('platform detection', () => {
	it('reports the browser build as web', async () => {
		const platform = await loadPlatform();
		expect(platform.getPlatform()).toBe('web');
		expect(platform.isNativePlatform()).toBe(false);
		expect(platform.isCapacitorPlatform()).toBe(false);
		expect(platform.isDesktopPlatform()).toBe(false);
		expect(platform.resolveClientKind()).toBe('web');
		expect(platform.isBackupAvailable()).toBe(true);
	});

	it('reports the Capacitor shell as ios and not desktop', async () => {
		capacitor.native = true;
		const platform = await loadPlatform();
		expect(platform.getPlatform()).toBe('ios');
		expect(platform.isNativePlatform()).toBe(true);
		expect(platform.isCapacitorPlatform()).toBe(true);
		expect(platform.isDesktopPlatform()).toBe(false);
		expect(platform.resolveClientKind()).toBe('ios');
		expect(platform.isBackupAvailable()).toBe(true);
	});

	it('reports the Tauri shell as desktop, never ios', async () => {
		markDesktop();
		const platform = await loadPlatform();
		expect(platform.getPlatform()).toBe('desktop');
		expect(platform.isDesktopPlatform()).toBe(true);
		expect(platform.isNativePlatform()).toBe(true);
		expect(platform.isCapacitorPlatform()).toBe(false);
		expect(platform.resolveClientKind()).toBe('desktop');
		expect(platform.isBackupAvailable()).toBe(false);
	});

	it('keeps desktop ahead of a stray Capacitor native answer', async () => {
		markDesktop();
		capacitor.native = true;
		const platform = await loadPlatform();
		expect(platform.getPlatform()).toBe('desktop');
		expect(platform.isCapacitorPlatform()).toBe(false);
		expect(platform.resolveClientKind()).toBe('desktop');
	});
});
