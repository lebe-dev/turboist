import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ShortcutsStatus } from '$lib/native/quickAddIpc';
import DesktopShortcutsSection from './DesktopShortcutsSection.svelte';

const { invoke } = vi.hoisted(() => ({ invoke: vi.fn() }));
vi.mock('@tauri-apps/api/core', () => ({ invoke }));

const status: ShortcutsStatus = {
	open: { accelerator: 'CommandOrControl+Shift+Space', registered: true, error: null },
	openWithPaste: {
		accelerator: 'CommandOrControl+Alt+Shift+Space',
		registered: true,
		error: null
	},
	configPath: '/config/shortcuts.json',
	loadError: null
};
const openField = () => screen.getByRole('textbox', { name: 'Open Quick Add' });
const saveButton = () => screen.getByRole('button', { name: 'Save' });

async function showSettings() {
	render(DesktopShortcutsSection);
	await screen.findByDisplayValue(status.open.accelerator);
}

describe('DesktopShortcutsSection', () => {
	beforeEach(() => {
		invoke.mockReset().mockResolvedValueOnce(status);
	});

	it('loads the saved bindings and saves a trimmed change through Tauri', async () => {
		const accelerator = 'Command+Shift+K';
		invoke.mockResolvedValueOnce({ ...status, open: { ...status.open, accelerator } });
		await showSettings();

		expect(invoke).toHaveBeenCalledWith('desktop_shortcuts_status', undefined);
		expect(screen.getByRole('textbox', { name: 'Open Quick Add and paste' })).toHaveValue(
			status.openWithPaste.accelerator
		);
		expect(saveButton()).toBeDisabled();
		await fireEvent.input(openField(), { target: { value: ` ${accelerator} ` } });
		await fireEvent.click(saveButton());

		await screen.findByText('Shortcuts saved.');
		expect(invoke).toHaveBeenLastCalledWith('desktop_shortcuts_set', {
			open: accelerator,
			openWithPaste: status.openWithPaste.accelerator
		});
		expect(openField()).toHaveValue(accelerator);
		expect(saveButton()).toBeDisabled();
	});

	it('keeps the draft when the native validator rejects it', async () => {
		invoke.mockRejectedValueOnce('the two shortcuts must differ');
		await showSettings();
		await fireEvent.input(openField(), { target: { value: status.openWithPaste.accelerator } });
		await fireEvent.click(saveButton());

		expect(await screen.findByRole('alert')).toHaveTextContent('the two shortcuts must differ');
		expect(openField()).toHaveValue(status.openWithPaste.accelerator);
		expect(saveButton()).toBeEnabled();
	});

	it('reports an OS registration conflict and allows retrying the saved pair', async () => {
		const accelerator = 'Command+Shift+K';
		invoke
			.mockResolvedValueOnce({
				...status,
				open: { accelerator, registered: false, error: 'Already registered' }
			})
			.mockResolvedValueOnce({ ...status, open: { ...status.open, accelerator } });
		await showSettings();
		await fireEvent.input(openField(), { target: { value: accelerator } });
		await fireEvent.click(saveButton());

		await screen.findByText('Already registered');
		expect(screen.queryByText('Shortcuts saved.')).not.toBeInTheDocument();
		await fireEvent.click(saveButton());
		await screen.findByText('Shortcuts saved.');
		expect(invoke).toHaveBeenCalledTimes(3);
	});

	it('offers a retry if it cannot load the native settings', async () => {
		invoke.mockReset().mockRejectedValueOnce('IPC unavailable').mockResolvedValueOnce(status);
		render(DesktopShortcutsSection);

		expect(await screen.findByRole('alert')).toHaveTextContent('IPC unavailable');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await screen.findByDisplayValue(status.open.accelerator);
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('allows saving unchanged bindings to repair an unreadable config', async () => {
		invoke
			.mockReset()
			.mockResolvedValueOnce({ ...status, loadError: 'Invalid JSON' })
			.mockResolvedValueOnce(status);
		await showSettings();

		expect(screen.getByRole('alert')).toHaveTextContent('Invalid JSON');
		await fireEvent.click(saveButton());
		await screen.findByText('Shortcuts saved.');
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});
});
