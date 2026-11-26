import { Capacitor } from '@capacitor/core';
import type { ClientKind } from '$lib/api/types';

// Runtime platform detection for the three shells that share this SPA:
//
//   web      - the Go-embedded browser build (same-origin API, HttpOnly cookie)
//   ios      - the Capacitor shell (remote origin, Keychain, native HTTP)
//   desktop  - the Tauri shell (tauri://localhost, native transport, Keychain)
//
// `isNativePlatform()` answers "not a browser" and is only used by decisions
// that are the same for both shells (show Connect, skip the service worker).
// Anything Capacitor-specific must ask `isCapacitorPlatform()` so the desktop
// shell never takes an iOS branch. Nothing may call these at module top level
// except `eventsClient`, which resolves its transport once.

export type AppPlatform = 'web' | 'ios' | 'desktop';

/**
 * Tauri 2 injects `__TAURI_INTERNALS__` into every webview it creates, including
 * packaged builds without `withGlobalTauri`. Capacitor never defines it, so this
 * probe is unambiguous and needs no import.
 */
export function getPlatform(): AppPlatform {
	if (typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window) return 'desktop';
	return Capacitor.isNativePlatform() ? 'ios' : 'web';
}

export function isDesktopPlatform(): boolean {
	return getPlatform() === 'desktop';
}

/** The Capacitor iOS shell only. */
export function isCapacitorPlatform(): boolean {
	return getPlatform() === 'ios';
}

/** Any bundled shell that must connect to a remote server (iOS or desktop). */
export function isNativePlatform(): boolean {
	return getPlatform() !== 'web';
}

/**
 * Backup download and restore exchange binary bodies. The desktop transport is
 * textual only, so the controls are unavailable there until it grows a binary
 * path; web and the iOS shell keep both actions.
 */
export function isBackupAvailable(): boolean {
	return getPlatform() !== 'desktop';
}

export function resolveClientKind(): ClientKind {
	const platform = getPlatform();
	if (platform === 'desktop') return 'desktop';
	if (platform === 'ios') return 'ios';
	return 'web';
}
