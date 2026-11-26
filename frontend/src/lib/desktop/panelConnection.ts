import { ApiClient, type OfflineBridge } from '$lib/api/client';
import { createOfflineBridge } from '$lib/offline';
import { createDesktopFetch } from '$lib/native/desktopFetch';
import type { DesktopIpc, DesktopSessionStatus } from '$lib/native/desktopIpc';
import { normalizeServerUrl } from '$lib/native/serverUrl';

export interface PanelConnection {
	client: ApiClient;
	status: DesktopSessionStatus;
	baseUrl: string;
	userId: number;
}

export interface PanelConnectionOptions {
	ipc: Pick<DesktopIpc, 'sessionStatus' | 'setOrigin' | 'request'>;
	baseUrl: string;
	/** Test seam; production assembles the shared offline bridge. */
	createOffline?: (context: { instance: string; userId: number }) => OfflineBridge;
}

/**
 * Build the panel's API client.
 *
 * The panel is a second window, not a second session owner: it reads the
 * shell-owned status (never `desktop_session_restore`), pins the already stored
 * instance and requests through the native transport. The shell injects the
 * access token, so no token reaches this window, and no refresh rotation or SSE
 * stream is started here.
 */
export async function connectPanel(
	options: PanelConnectionOptions
): Promise<PanelConnection | null> {
	const baseUrl = normalizeServerUrl(options.baseUrl);
	if (!baseUrl) return null;
	const status = await options.ipc.sessionStatus();
	if (status.state === 'anonymous' || !status.user) return null;
	await options.ipc.setOrigin(baseUrl);
	const userId = status.user.id;
	const offline =
		options.createOffline?.({ instance: baseUrl, userId }) ??
		createOfflineBridge({ getContext: () => ({ instance: baseUrl, userId }) });
	const client = new ApiClient({
		baseUrl,
		fetchImpl: createDesktopFetch(options.ipc),
		getAccessToken: () => null,
		setAccessToken: () => {},
		onRefreshFailure: () => {},
		refreshHandledExternally: true,
		offline
	});
	return { client, status, baseUrl, userId };
}
