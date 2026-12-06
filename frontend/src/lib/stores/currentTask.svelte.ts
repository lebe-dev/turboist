function createCurrentTaskStore() {
	let taskId = $state<number | null>(null);
	let projectId = $state<number | null>(null);
	let labelIds = $state<number[]>([]);
	let title = $state('');
	let canHostSubtasks = $state(false);

	return {
		get taskId(): number | null {
			return taskId;
		},
		get projectId(): number | null {
			return projectId;
		},
		get labelIds(): number[] {
			return labelIds;
		},
		get title(): string {
			return title;
		},
		get canHostSubtasks(): boolean {
			return canHostSubtasks;
		},
		set(task: {
			id: number;
			projectId: number | null;
			labelIds: number[];
			title: string;
			canHostSubtasks: boolean;
		}): void {
			taskId = task.id;
			projectId = task.projectId;
			labelIds = task.labelIds;
			title = task.title;
			canHostSubtasks = task.canHostSubtasks;
		},
		clear(): void {
			taskId = null;
			projectId = null;
			labelIds = [];
			title = '';
			canHostSubtasks = false;
		}
	};
}

export const currentTaskStore = createCurrentTaskStore();
