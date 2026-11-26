import type { TaskInput } from '../../api/types';
import { insertTaskIntoProjectCache } from './patch';
import { defaultNow, taskFromInput } from './synthesize';
import { type OfflineOp, type OpRequest } from './types';

const PROJECT_TASKS_PATH = /^\/api\/v1\/projects\/(\d+)\/tasks$/;
const SECTION_TASKS_PATH = /^\/api\/v1\/sections\/(\d+)\/tasks$/;

interface CreateProjectPayload {
	input: TaskInput;
	projectId: number | null;
	sectionId: number | null;
	tmpId: number;
}

/**
 * `task.createProject` — POST /api/v1/projects/:id/tasks or
 * POST /api/v1/sections/:id/tasks. Payload
 * `{ input, projectId, sectionId, tmpId }`.
 *
 * The destination is part of the payload, not the path alone: a section request
 * knows only its section id, and replay must reproduce the same endpoint. Inbox
 * creation is still `task.createInbox`; an undetermined destination falls back to
 * it upstream.
 */
export const taskCreateProject: OfflineOp = {
	type: 'task.createProject',
	createsTask: true,
	match(path, method, body) {
		if (method.toUpperCase() !== 'POST') return null;
		const clean = path.split('?', 1)[0];
		const input = body && typeof body === 'object' ? (body as TaskInput) : {};
		const project = PROJECT_TASKS_PATH.exec(clean);
		if (project) {
			return { input, projectId: Number(project[1]), sectionId: null };
		}
		const section = SECTION_TASKS_PATH.exec(clean);
		if (section) {
			return { input, projectId: null, sectionId: Number(section[1]) };
		}
		return null;
	},
	buildRequest(payload): OpRequest {
		const projectId = payload.projectId as number | null;
		const sectionId = payload.sectionId as number | null;
		const path =
			sectionId !== null
				? `/api/v1/sections/${sectionId}/tasks`
				: `/api/v1/projects/${projectId}/tasks`;
		return { path, method: 'POST', body: payload.input };
	},
	async synthesizeResponse(payload, cache, now = defaultNow) {
		const { input, projectId, sectionId, tmpId } = payload as unknown as CreateProjectPayload;
		let contextId: number | null = null;
		if (projectId !== null) {
			// A cached project bundle names the context the server will place the task
			// in; without it the synthesized stand-in carries a null context.
			const hit = await cache.get(`/api/v1/projects/${projectId}/bundle`);
			const value = (hit?.payload as { project?: { contextId?: unknown } } | null)?.project
				?.contextId;
			if (typeof value === 'number') contextId = value;
		}
		return taskFromInput(input, tmpId, now(), { projectId, sectionId, contextId });
	},
	async applyToCache(payload, cache, now = defaultNow) {
		const { input, projectId, sectionId, tmpId } = payload as unknown as CreateProjectPayload;
		const task = taskFromInput(input, tmpId, now(), { projectId, sectionId });
		await insertTaskIntoProjectCache(cache, task, projectId, sectionId);
	}
};
