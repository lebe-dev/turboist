import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { toastMock } = vi.hoisted(() => ({
	toastMock: { success: vi.fn(), error: vi.fn(), info: vi.fn() }
}));

vi.mock('svelte-sonner', () => ({ toast: toastMock }));

import { setApiClient, type ApiClient } from '$lib/api/client';
import type { ConfigResponse } from '$lib/api/types';
import { configStore } from '$lib/stores/config.svelte';
import McpSection from './McpSection.svelte';

const INSTANCE = 'https://todo.example.com';
const ENDPOINT = `${INSTANCE}/api/mcp`;

function setConfig(mcpEnabled: boolean): void {
	configStore.value = { mcpEnabled } as unknown as ConfigResponse;
}

function writeTextMock() {
	return vi.mocked(navigator.clipboard.writeText);
}

beforeEach(() => {
	Object.defineProperty(navigator, 'clipboard', {
		configurable: true,
		value: { writeText: vi.fn().mockResolvedValue(undefined) }
	});
	setApiClient({ baseUrl: `${INSTANCE}/` } as unknown as ApiClient);
});

afterEach(() => {
	configStore.clear();
	toastMock.success.mockReset();
	toastMock.error.mockReset();
	toastMock.info.mockReset();
});

describe('McpSection', () => {
	it('shows the enabled status', () => {
		setConfig(true);
		render(McpSection);

		expect(screen.getByText(/^enabled$/i)).toBeTruthy();
		expect(screen.queryByText(/MCP_ENABLED=true/)).toBeNull();
	});

	it('shows the disabled status with the environment hint', () => {
		setConfig(false);
		render(McpSection);

		expect(screen.getByText(/^disabled$/i)).toBeTruthy();
		expect(screen.getByText(/MCP_ENABLED=true/)).toBeTruthy();
	});

	it('resolves the endpoint from the API base URL', () => {
		setConfig(true);
		render(McpSection);

		expect(screen.getByText(ENDPOINT)).toBeTruthy();
	});

	it('renders a Streamable HTTP client configuration with the endpoint and auth header', () => {
		setConfig(true);
		const { container } = render(McpSection);

		const snippet = container.querySelector('pre')?.textContent ?? '';
		const parsed = JSON.parse(snippet);
		expect(parsed).toEqual({
			mcpServers: {
				turboist: {
					type: 'http',
					url: ENDPOINT,
					headers: { Authorization: 'Bearer <YOUR_API_TOKEN>' }
				}
			}
		});
	});

	it('copies the endpoint and the configuration with feedback', async () => {
		setConfig(true);
		render(McpSection);

		const endpointButton = screen.getByRole('button', { name: /copy endpoint url/i });
		await fireEvent.click(endpointButton);

		await waitFor(() => expect(writeTextMock()).toHaveBeenCalledWith(ENDPOINT));
		expect(toastMock.success).toHaveBeenCalledWith('Copied');
		await waitFor(() => expect(endpointButton.textContent).toMatch(/copied/i));

		const configButton = screen.getByRole('button', { name: /copy client configuration/i });
		await fireEvent.click(configButton);

		await waitFor(() => expect(writeTextMock()).toHaveBeenCalledTimes(2));
		const copiedSnippet = writeTextMock().mock.calls[1][0] as string;
		expect(copiedSnippet).toContain(ENDPOINT);
		expect(copiedSnippet).toContain('Bearer <YOUR_API_TOKEN>');
		await waitFor(() => expect(configButton.textContent).toMatch(/copied/i));
	});
});
