import { invoke } from '@tauri-apps/api/core';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import ExternalLinkButton from './ExternalLinkButton.svelte';

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn().mockResolvedValue(undefined) }));

afterEach(() => {
	vi.unstubAllGlobals();
	vi.clearAllMocks();
});

describe('ExternalLinkButton', () => {
	it('keeps native browser navigation on the web', async () => {
		const href = 'https://example.com/docs';
		render(ExternalLinkButton, { link: { href, text: 'Docs', label: 'Docs' } });

		const link = screen.getByRole('link', { name: 'Docs' });
		expect(link).toHaveAttribute('href', href);
		expect(link).toHaveAttribute('target', '_blank');
		expect(link).toHaveAttribute('rel', 'noopener noreferrer');
		expect(await fireEvent.click(link)).toBe(true);
		expect(invoke).not.toHaveBeenCalled();
	});

	it.each(['click', 'auxclick'])(
		'opens an external task link through macOS on %s',
		async (type) => {
			vi.stubGlobal('__TAURI_INTERNALS__', {});
			const href = 'https://example.com/docs';
			render(ExternalLinkButton, { link: { href, text: 'Docs', label: 'Docs' } });

			const link = screen.getByRole('link', { name: 'Docs' });
			const event = new MouseEvent(type, {
				bubbles: true,
				cancelable: true,
				button: type === 'click' ? 0 : 1
			});
			expect(await fireEvent(link, event)).toBe(false);
			await waitFor(() =>
				expect(invoke).toHaveBeenCalledExactlyOnceWith('desktop_open_external_url', { url: href })
			);
		}
	);

	it('leaves same-origin links alone on desktop', async () => {
		vi.stubGlobal('__TAURI_INTERNALS__', {});
		const href = new URL('#docs', location.href).href;
		render(ExternalLinkButton, { link: { href, text: 'Docs', label: 'Docs' } });

		expect(await fireEvent.click(screen.getByRole('link', { name: 'Docs' }))).toBe(true);
		expect(invoke).not.toHaveBeenCalled();
	});
});
