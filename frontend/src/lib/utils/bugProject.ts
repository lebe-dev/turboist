/** The project a bug is filed into: bugs are about this product. */
export const BUG_PROJECT_TITLE = 'Turboist';

/**
 * The id of [BUG_PROJECT_TITLE] among [projects], or `null` when the workspace
 * has no such project.
 */
export function findBugProjectId(projects: Array<{ id: number; title: string }>): number | null {
	const wanted = BUG_PROJECT_TITLE.trim().toLowerCase();
	const project = projects.find((p) => p.title.trim().toLowerCase() === wanted);
	return project?.id ?? null;
}
