import type { ApiClient } from '../client';
import type {
	ListQuery,
	Page,
	Project,
	ProjectBundle,
	ProjectInput,
	ProjectSection,
	ProjectStatsResponse,
	ProjectsQuery,
	SectionInput,
	Task,
	TaskInput,
	TasksQuery,
	TroikiCategory
} from '../types';

export const projects = {
	list(client: ApiClient, query: ProjectsQuery = {}): Promise<Page<Project>> {
		return client.fetch('/api/v1/projects', { query });
	},

	// stats returns per-project completion counters for all three rolling windows
	// in one round-trip; the radar switches periods without refetching.
	stats(client: ApiClient): Promise<ProjectStatsResponse> {
		return client.fetch('/api/v1/projects/stats');
	},

	// bundle returns the project, its sections and all its tasks in one request.
	// The project page uses it instead of the three separate get/listSections/
	// listTasks round-trips.
	bundle(client: ApiClient, id: number): Promise<ProjectBundle> {
		return client.fetch(`/api/v1/projects/${id}/bundle`);
	},

	update(client: ApiClient, id: number, input: ProjectInput): Promise<Project> {
		return client.fetch(`/api/v1/projects/${id}`, { method: 'PATCH', body: input });
	},

	remove(client: ApiClient, id: number): Promise<void> {
		return client.fetch(`/api/v1/projects/${id}`, { method: 'DELETE' });
	},

	complete: (client: ApiClient, id: number) => action(client, id, 'complete'),
	uncomplete: (client: ApiClient, id: number) => action(client, id, 'uncomplete'),
	cancel: (client: ApiClient, id: number) => action(client, id, 'cancel'),
	archive: (client: ApiClient, id: number) => action(client, id, 'archive'),
	unarchive: (client: ApiClient, id: number) => action(client, id, 'unarchive'),
	pin: (client: ApiClient, id: number) => action(client, id, 'pin'),
	unpin: (client: ApiClient, id: number) => action(client, id, 'unpin'),

	listSections(
		client: ApiClient,
		id: number,
		query: ListQuery = {}
	): Promise<Page<ProjectSection>> {
		return client.fetch(`/api/v1/projects/${id}/sections`, { query });
	},

	createSection(client: ApiClient, id: number, input: SectionInput): Promise<ProjectSection> {
		return client.fetch(`/api/v1/projects/${id}/sections`, { method: 'POST', body: input });
	},

	listTasks(client: ApiClient, id: number, query: TasksQuery = {}): Promise<Page<Task>> {
		return client.fetch(`/api/v1/projects/${id}/tasks`, { query });
	},

	createTask(client: ApiClient, id: number, input: TaskInput): Promise<Task> {
		return client.fetch(`/api/v1/projects/${id}/tasks`, { method: 'POST', body: input });
	},

	setTroikiCategory(
		client: ApiClient,
		id: number,
		category: TroikiCategory | null
	): Promise<Project> {
		return client.fetch(`/api/v1/projects/${id}/troiki`, {
			method: 'POST',
			body: { category }
		});
	},

	lock(client: ApiClient, id: number, until: string): Promise<Project> {
		return client.fetch(`/api/v1/projects/${id}/lock`, {
			method: 'POST',
			body: { until }
		});
	}
};

function action(client: ApiClient, id: number, name: string): Promise<Project> {
	return client.fetch(`/api/v1/projects/${id}/${name}`, { method: 'POST' });
}
