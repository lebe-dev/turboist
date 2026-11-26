import type { ApiClient } from '../client';
import type { LinkPreviewResponse } from '../types';

/**
 * Read page metadata for one public link without creating a task.
 *
 * The server validates the URL again and answers text only. A `503`
 * (`link_preview_unavailable`) or `504` (`link_preview_timeout`) is an expected
 * outcome: capture saves the link as typed and the post-save link-title worker
 * keeps its fallback.
 */
export const linkPreview = {
	preview(client: ApiClient, url: string): Promise<LinkPreviewResponse> {
		return client.fetch('/api/v1/link-preview', { method: 'POST', body: { url } });
	}
};
