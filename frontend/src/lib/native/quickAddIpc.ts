// Typed access to the Quick Add panel surface of the desktop shell. Kept apart
// from `DesktopIpc` so the transport and session fakes stay unchanged.

export interface PanelStatus {
	visible: boolean;
	focused: boolean;
	pastePending: boolean;
}

export type ClipboardPayload =
	| { kind: 'text'; text: string }
	| { kind: 'empty' }
	| { kind: 'unsupported' };

export interface ShortcutStatus {
	accelerator: string;
	registered: boolean;
	error: string | null;
}

export interface ShortcutsStatus {
	open: ShortcutStatus;
	openWithPaste: ShortcutStatus;
	configPath: string;
	loadError: string | null;
}

export interface QuickAddIpc {
	/** One explicit clipboard read; never called while opening the panel. */
	readClipboard(): Promise<ClipboardPayload>;
	/** Consume a pending open-with-paste request. */
	takePaste(): Promise<boolean>;
	openPanel(paste: boolean): Promise<PanelStatus>;
	hidePanel(): Promise<PanelStatus>;
	panelStatus(): Promise<PanelStatus>;
	shortcutsStatus(): Promise<ShortcutsStatus>;
	setShortcuts(open: string, openWithPaste: string): Promise<ShortcutsStatus>;
	listenOpen(handler: (paste: boolean) => void): Promise<() => void>;
}

async function tauriInvoke<T>(command: string, args?: Record<string, unknown>): Promise<T> {
	const { invoke } = await import('@tauri-apps/api/core');
	return invoke<T>(command, args);
}

export const tauriQuickAddIpc: QuickAddIpc = {
	readClipboard() {
		return tauriInvoke<ClipboardPayload>('desktop_clipboard_read_text');
	},
	takePaste() {
		return tauriInvoke<boolean>('desktop_quick_add_take_paste');
	},
	openPanel(paste) {
		return tauriInvoke<PanelStatus>('desktop_quick_add_open', { paste });
	},
	hidePanel() {
		return tauriInvoke<PanelStatus>('desktop_quick_add_hide');
	},
	panelStatus() {
		return tauriInvoke<PanelStatus>('desktop_quick_add_status');
	},
	shortcutsStatus() {
		return tauriInvoke<ShortcutsStatus>('desktop_shortcuts_status');
	},
	setShortcuts(open, openWithPaste) {
		return tauriInvoke<ShortcutsStatus>('desktop_shortcuts_set', { open, openWithPaste });
	},
	async listenOpen(handler) {
		const { listen } = await import('@tauri-apps/api/event');
		return listen<{ paste: boolean }>('quick-add-open', (event) => handler(event.payload.paste));
	}
};
