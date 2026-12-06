import { invoke } from '@tauri-apps/api/core';
import { waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { openAuthUrl } from './externalLinks';

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn().mockResolvedValue(undefined) }));

afterEach(() => {
	vi.unstubAllGlobals();
	vi.clearAllMocks();
});

describe('openAuthUrl', () => {
	it('opens the default external browser on desktop and returns true', async () => {
		vi.stubGlobal('__TAURI_INTERNALS__', {});
		const url = 'https://accounts.google.com/o/oauth2/v2/auth?client_id=abc';

		expect(openAuthUrl(url)).toBe(true);
		await waitFor(
			() =>
				expect(invoke).toHaveBeenCalledExactlyOnceWith('desktop_open_external_url', { url }),
			{ timeout: 3000 }
		);
	});

	it('navigates the current window on non-desktop and returns false', () => {
		const locationMock = { href: 'http://localhost/' };
		vi.stubGlobal('location', locationMock);
		const url = 'https://accounts.google.com/o/oauth2/v2/auth?client_id=abc';

		expect(openAuthUrl(url)).toBe(false);
		expect(locationMock.href).toBe(url);
		expect(invoke).not.toHaveBeenCalled();
	});
});
