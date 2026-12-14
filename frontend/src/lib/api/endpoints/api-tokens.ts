import type { ApiClient } from '../client';
import type {
	APIToken,
	APITokenWithSecret,
	ProjectScopeMode,
	ProjectType,
	UpdateAPITokenRequest
} from '../types';

export interface CreateAPITokenOptions {
	projectScopeMode?: ProjectScopeMode;
	projectType?: ProjectType | null;
	projectIds?: number[];
}

export const apiTokens = {
	list(client: ApiClient): Promise<APIToken[]> {
		return client.fetch('/api/v1/api-tokens');
	},

	create(
		client: ApiClient,
		name: string,
		scopes: string[],
		options?: CreateAPITokenOptions
	): Promise<APITokenWithSecret> {
		return client.fetch('/api/v1/api-tokens', {
			method: 'POST',
			body: { name, scopes, ...options }
		});
	},

	update(client: ApiClient, id: number, payload: UpdateAPITokenRequest): Promise<APIToken> {
		return client.fetch(`/api/v1/api-tokens/${id}`, {
			method: 'PATCH',
			body: payload
		});
	},

	delete(client: ApiClient, id: number): Promise<void> {
		return client.fetch(`/api/v1/api-tokens/${id}`, { method: 'DELETE' });
	}
};
