<script lang="ts">
	import { handleExternalLinkClick } from '$lib/native/externalLinks';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import TrashIcon from 'phosphor-svelte/lib/Trash';
	import PencilSimpleIcon from 'phosphor-svelte/lib/PencilSimple';
	import CopyIcon from 'phosphor-svelte/lib/Copy';
	import PlusIcon from 'phosphor-svelte/lib/Plus';
	import ArrowSquareOutIcon from 'phosphor-svelte/lib/ArrowSquareOut';
	import { t } from '$lib/i18n';
	import {
		getApiClient,
		apiTokens,
		projects,
		SCOPE_RESOURCES,
		type APIToken,
		type APITokenWithSecret,
		type Project,
		type ProjectScopeMode,
		type ProjectType,
		type UpdateAPITokenRequest
	} from '$lib/api';
	import type { CreateAPITokenOptions } from '$lib/api/endpoints/api-tokens';
	import { describeError } from '$lib/utils/taskActions';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Checkbox } from '$lib/components/ui/checkbox';
	import { Badge } from '$lib/components/ui/badge';
	import * as AlertDialog from '$lib/components/ui/alert-dialog';

	type ResourceKey = (typeof SCOPE_RESOURCES)[number]['resource'];
	type ScopeState = Record<ResourceKey, { read: boolean; write: boolean }>;

	interface PermissionsFormState {
		fullAccess: boolean;
		scopesState: ScopeState;
		projectScopeMode: ProjectScopeMode;
		selectedProjectType: ProjectType | null;
		selectedProjectIds: number[];
		projectSearch: string;
	}

	function makeEmptyScopes(): ScopeState {
		const result = {} as ScopeState;
		for (const r of SCOPE_RESOURCES) {
			result[r.resource] = { read: false, write: false };
		}
		return result;
	}

	function parseScopesToState(scopes: string[]): { fullAccess: boolean; scopesState: ScopeState } {
		if (scopes.includes('*')) {
			return { fullAccess: true, scopesState: makeEmptyScopes() };
		}
		const next = makeEmptyScopes();
		for (const scope of scopes) {
			const [resource, action] = scope.split(':');
			if (!(resource in next)) continue;
			const key = resource as ResourceKey;
			if (action === 'write') {
				next[key].read = true;
				next[key].write = true;
			} else if (action === 'read') {
				next[key].read = true;
			}
		}
		return { fullAccess: false, scopesState: next };
	}

	function makePermissionsFormState(token?: APIToken): PermissionsFormState {
		if (!token) {
			return {
				fullAccess: false,
				scopesState: makeEmptyScopes(),
				projectScopeMode: 'all',
				selectedProjectType: null,
				selectedProjectIds: [],
				projectSearch: ''
			};
		}
		const { fullAccess, scopesState } = parseScopesToState(token.scopes ?? []);
		const mode = token.projectScopeMode ?? 'all';
		return {
			fullAccess,
			scopesState,
			projectScopeMode: mode,
			selectedProjectType: mode === 'project_type' ? (token.projectType ?? null) : null,
			selectedProjectIds: mode === 'projects' ? [...(token.projectIds ?? [])] : [],
			projectSearch: ''
		};
	}

	let tokens = $state<APIToken[]>([]);
	let loading = $state(true);
	let creating = $state(false);
	let newName = $state('');
	let createdToken = $state<APITokenWithSecret | null>(null);
	let pendingDeleteId = $state<number | null>(null);
	let deleteOpen = $state(false);

	let availableProjects = $state<Project[]>([]);
	let createForm = $state<PermissionsFormState>(makePermissionsFormState());

	let editingToken = $state<APIToken | null>(null);
	let editForm = $state<PermissionsFormState>(makePermissionsFormState());
	let savingEdit = $state(false);

	const projectsById = $derived(new Map(availableProjects.map((p) => [p.id, p])));

	function filteredProjectsFor(search: string): Project[] {
		const q = search.trim().toLowerCase();
		if (!q) return availableProjects;
		return availableProjects.filter((p) => p.title.toLowerCase().includes(q));
	}

	function hasAnyScope(form: PermissionsFormState): boolean {
		return (
			form.fullAccess ||
			SCOPE_RESOURCES.some(
				(r) => form.scopesState[r.resource].read || form.scopesState[r.resource].write
			)
		);
	}

	function isProjectScopeValid(form: PermissionsFormState): boolean {
		return (
			form.projectScopeMode === 'all' ||
			(form.projectScopeMode === 'project_type' && form.selectedProjectType !== null) ||
			(form.projectScopeMode === 'projects' && form.selectedProjectIds.length > 0)
		);
	}

	function isPermissionsValid(form: PermissionsFormState): boolean {
		return hasAnyScope(form) && isProjectScopeValid(form);
	}

	function normalizeScopes(form: PermissionsFormState): string[] {
		if (form.fullAccess) return ['*'];
		const result: string[] = [];
		for (const r of SCOPE_RESOURCES) {
			const s = form.scopesState[r.resource];
			if (s.write && r.hasWrite) {
				result.push(`${r.resource}:read`, `${r.resource}:write`);
			} else if (s.read) {
				result.push(`${r.resource}:read`);
			}
		}
		return Array.from(new Set(result));
	}

	function buildProjectScopeOptions(form: PermissionsFormState): CreateAPITokenOptions {
		if (form.projectScopeMode === 'project_type') {
			return { projectScopeMode: 'project_type', projectType: form.selectedProjectType };
		}
		if (form.projectScopeMode === 'projects') {
			return { projectScopeMode: 'projects', projectIds: [...form.selectedProjectIds] };
		}
		return { projectScopeMode: 'all' };
	}

	function validatePermissionsForm(form: PermissionsFormState): string[] | null {
		const scopes = normalizeScopes(form);
		if (scopes.length === 0) {
			toast.error($t('settings.api.scopes.emptyError'));
			return null;
		}
		if (form.projectScopeMode === 'project_type' && !form.selectedProjectType) {
			toast.error($t('settings.api.projectScope.typeRequired'));
			return null;
		}
		if (form.projectScopeMode === 'projects' && form.selectedProjectIds.length === 0) {
			toast.error($t('settings.api.projectScope.projectsRequired'));
			return null;
		}
		return scopes;
	}

	function applyPresetFull(form: PermissionsFormState) {
		form.fullAccess = true;
	}

	function applyPresetReadonly(form: PermissionsFormState) {
		form.fullAccess = false;
		const next = makeEmptyScopes();
		for (const r of SCOPE_RESOURCES) {
			next[r.resource].read = true;
		}
		form.scopesState = next;
	}

	function applyPresetTasksFull(form: PermissionsFormState) {
		form.fullAccess = false;
		const next = makeEmptyScopes();
		next.tasks.read = true;
		next.tasks.write = true;
		form.scopesState = next;
	}

	function onReadToggle(form: PermissionsFormState, resource: ResourceKey, checked: boolean) {
		form.fullAccess = false;
		form.scopesState[resource].read = checked;
		if (!checked) {
			form.scopesState[resource].write = false;
		}
	}

	function onWriteToggle(form: PermissionsFormState, resource: ResourceKey, checked: boolean) {
		form.fullAccess = false;
		form.scopesState[resource].write = checked;
		if (checked) {
			form.scopesState[resource].read = true;
		}
	}

	function setProjectScopeMode(form: PermissionsFormState, mode: ProjectScopeMode) {
		form.projectScopeMode = mode;
	}

	function toggleProject(form: PermissionsFormState, id: number, checked: boolean) {
		if (checked) {
			if (!form.selectedProjectIds.includes(id)) {
				form.selectedProjectIds = [...form.selectedProjectIds, id];
			}
		} else {
			form.selectedProjectIds = form.selectedProjectIds.filter((pid) => pid !== id);
		}
	}

	function resetCreateForm() {
		newName = '';
		createForm = makePermissionsFormState();
	}

	onMount(async () => {
		await load();
	});

	async function load() {
		const client = getApiClient();
		if (!client) return;
		loading = true;
		await Promise.all([
			(async () => {
				try {
					tokens = await apiTokens.list(client);
				} catch (err) {
					toast.error(describeError(err, $t('settings.api.loadFailed')));
				} finally {
					loading = false;
				}
			})(),
			(async () => {
				try {
					const page = await projects.list(client, { limit: 1000 });
					availableProjects = page.items;
				} catch {
					// Projects list is optional for displaying tokens; missing names fall back to IDs
				}
			})()
		]);
	}

	async function onGenerate() {
		const name = newName.trim();
		if (!name || creating) return;
		const scopes = validatePermissionsForm(createForm);
		if (!scopes) return;
		const client = getApiClient();
		if (!client) return;
		const options = buildProjectScopeOptions(createForm);
		creating = true;
		try {
			const created = await apiTokens.create(client, name, scopes, options);
			createdToken = created;
			tokens = [
				{
					id: created.id,
					name: created.name,
					scopes: created.scopes,
					projectScopeMode: created.projectScopeMode,
					projectType: created.projectType,
					projectIds: created.projectIds,
					createdAt: created.createdAt
				},
				...tokens
			];
			resetCreateForm();
		} catch (err) {
			toast.error(describeError(err, $t('settings.api.createFailed')));
		} finally {
			creating = false;
		}
	}

	function openEdit(tk: APIToken) {
		editingToken = tk;
		editForm = makePermissionsFormState(tk);
	}

	function closeEdit() {
		if (savingEdit) return;
		editingToken = null;
	}

	async function onSaveEdit() {
		if (!editingToken || savingEdit) return;
		const scopes = validatePermissionsForm(editForm);
		if (!scopes) return;
		const client = getApiClient();
		if (!client) return;
		const payload: UpdateAPITokenRequest = {
			scopes,
			...buildProjectScopeOptions(editForm)
		};
		const id = editingToken.id;
		savingEdit = true;
		try {
			const updated = await apiTokens.update(client, id, payload);
			tokens = tokens.map((tk) => (tk.id === updated.id ? updated : tk));
			toast.success($t('settings.api.updateSuccess'));
			editingToken = null;
		} catch (err) {
			toast.error(describeError(err, $t('settings.api.updateFailed')));
		} finally {
			savingEdit = false;
		}
	}

	function askDelete(id: number) {
		pendingDeleteId = id;
		deleteOpen = true;
	}

	async function onConfirmDelete() {
		if (pendingDeleteId == null) return;
		const client = getApiClient();
		if (!client) return;
		const id = pendingDeleteId;
		try {
			await apiTokens.delete(client, id);
			tokens = tokens.filter((tk) => tk.id !== id);
		} catch (err) {
			toast.error(describeError(err, $t('settings.api.deleteFailed')));
		} finally {
			pendingDeleteId = null;
			deleteOpen = false;
		}
	}

	async function copyToken() {
		if (!createdToken) return;
		try {
			await navigator.clipboard.writeText(createdToken.token);
			toast.success($t('settings.api.copied'));
		} catch {
			// clipboard may be blocked; user can still select manually
		}
	}

	function closeCreatedModal() {
		createdToken = null;
	}

	function formatDate(iso: string): string {
		try {
			return new Date(iso).toLocaleString();
		} catch {
			return iso;
		}
	}

	function scopeBadgeLabel(scope: string): string {
		if (scope === '*') return $t('settings.api.scopes.fullBadge');
		const [resource, action] = scope.split(':');
		const resourceLabel = $t(`settings.api.scopes.resources.${resource}`);
		const actionLabel = action === 'write' ? $t('settings.api.scopes.write') : $t('settings.api.scopes.read');
		return `${resourceLabel}: ${actionLabel}`;
	}

	function projectScopeBadgeLabel(tk: APIToken): string {
		if (tk.projectScopeMode === 'project_type') {
			return tk.projectType === 'software'
				? $t('settings.api.projectScope.badges.software')
				: $t('settings.api.projectScope.badges.generic');
		}
		if (tk.projectScopeMode === 'projects') {
			const ids = tk.projectIds ?? [];
			if (ids.length === 0) {
				return $t('settings.api.projectScope.badges.emptyProjects');
			}
			const resolved = ids.map((id) => {
				const proj = projectsById.get(id);
				return proj
					? proj.title
					: $t('settings.api.projectScope.badges.unknownProject', { values: { id } });
			});
			if (resolved.length <= 3) {
				return resolved.join(', ');
			}
			return $t('settings.api.projectScope.badges.moreProjects', {
				values: {
					names: resolved.slice(0, 2).join(', '),
					count: resolved.length - 2
				}
			});
		}
		return $t('settings.api.projectScope.badges.all');
	}
</script>

{#snippet permissionsFields(form: PermissionsFormState, disabled: boolean)}
	{@const filtered = filteredProjectsFor(form.projectSearch)}
	<div class="flex flex-col gap-2">
		<div class="flex flex-wrap items-center gap-2">
			<span class="text-xs font-medium text-muted-foreground">
				{$t('settings.api.scopes.presetsLabel')}
			</span>
			<Button
				type="button"
				variant={form.fullAccess ? 'default' : 'outline'}
				size="sm"
				onclick={() => applyPresetFull(form)}
				{disabled}
			>
				{$t('settings.api.scopes.presets.full')}
			</Button>
			<Button
				type="button"
				variant="outline"
				size="sm"
				onclick={() => applyPresetReadonly(form)}
				{disabled}
			>
				{$t('settings.api.scopes.presets.readonly')}
			</Button>
			<Button
				type="button"
				variant="outline"
				size="sm"
				onclick={() => applyPresetTasksFull(form)}
				{disabled}
			>
				{$t('settings.api.scopes.presets.tasksFull')}
			</Button>
		</div>

		<div class="overflow-hidden rounded-md border border-border">
			<table class="w-full text-sm">
				<thead class="bg-muted/40 text-xs text-muted-foreground">
					<tr>
						<th class="px-3 py-1.5 text-left font-medium">
							{$t('settings.api.scopes.headers.resource')}
						</th>
						<th class="w-20 px-3 py-1.5 text-center font-medium">
							{$t('settings.api.scopes.headers.read')}
						</th>
						<th class="w-20 px-3 py-1.5 text-center font-medium">
							{$t('settings.api.scopes.headers.write')}
						</th>
					</tr>
				</thead>
				<tbody>
					{#each SCOPE_RESOURCES as r (r.resource)}
						{@const state = form.scopesState[r.resource]}
						{@const readChecked = form.fullAccess || state.read}
						{@const writeChecked = r.hasWrite && (form.fullAccess || state.write)}
						{@const readDisabled =
							disabled || form.fullAccess || (r.hasWrite && state.write)}
						{@const writeDisabled = disabled || form.fullAccess}
						<tr class="border-t border-border">
							<td class="px-3 py-1.5">
								{$t(`settings.api.scopes.resources.${r.resource}`)}
							</td>
							<td class="px-3 py-1.5 text-center">
								<div class="flex justify-center">
									<Checkbox
										checked={readChecked}
										disabled={readDisabled}
										aria-label={$t(`settings.api.scopes.resources.${r.resource}`) +
											' — ' +
											$t('settings.api.scopes.headers.read')}
										onCheckedChange={(v) => onReadToggle(form, r.resource, v === true)}
									/>
								</div>
							</td>
							<td class="px-3 py-1.5 text-center">
								{#if r.hasWrite}
									<div class="flex justify-center">
										<Checkbox
											checked={writeChecked}
											disabled={writeDisabled}
											aria-label={$t(`settings.api.scopes.resources.${r.resource}`) +
												' — ' +
												$t('settings.api.scopes.headers.write')}
											onCheckedChange={(v) => onWriteToggle(form, r.resource, v === true)}
										/>
									</div>
								{:else}
									<span class="text-muted-foreground">—</span>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</div>

	<div class="flex flex-col gap-2">
		<span class="text-xs font-medium text-muted-foreground">
			{$t('settings.api.projectScope.title')}
		</span>
		<div
			class="flex flex-wrap gap-2"
			role="radiogroup"
			aria-label={$t('settings.api.projectScope.title')}
		>
			<Button
				type="button"
				role="radio"
				aria-checked={form.projectScopeMode === 'all'}
				variant={form.projectScopeMode === 'all' ? 'default' : 'outline'}
				size="sm"
				onclick={() => setProjectScopeMode(form, 'all')}
				{disabled}
			>
				{$t('settings.api.projectScope.modes.all')}
			</Button>
			<Button
				type="button"
				role="radio"
				aria-checked={form.projectScopeMode === 'project_type'}
				variant={form.projectScopeMode === 'project_type' ? 'default' : 'outline'}
				size="sm"
				onclick={() => setProjectScopeMode(form, 'project_type')}
				{disabled}
			>
				{$t('settings.api.projectScope.modes.projectType')}
			</Button>
			<Button
				type="button"
				role="radio"
				aria-checked={form.projectScopeMode === 'projects'}
				variant={form.projectScopeMode === 'projects' ? 'default' : 'outline'}
				size="sm"
				onclick={() => setProjectScopeMode(form, 'projects')}
				{disabled}
			>
				{$t('settings.api.projectScope.modes.projects')}
			</Button>
		</div>

		{#if form.projectScopeMode === 'project_type'}
			<div class="flex flex-col gap-1.5 rounded-md border border-border bg-muted/20 p-3">
				<span class="text-xs font-medium text-muted-foreground">
					{$t('settings.api.projectScope.typeLabel')}
				</span>
				<div
					class="flex flex-wrap gap-2"
					role="radiogroup"
					aria-label={$t('settings.api.projectScope.typeLabel')}
				>
					<Button
						type="button"
						role="radio"
						aria-checked={form.selectedProjectType === 'generic'}
						variant={form.selectedProjectType === 'generic' ? 'default' : 'outline'}
						size="sm"
						onclick={() => (form.selectedProjectType = 'generic')}
						{disabled}
					>
						{$t('settings.api.projectScope.types.generic')}
					</Button>
					<Button
						type="button"
						role="radio"
						aria-checked={form.selectedProjectType === 'software'}
						variant={form.selectedProjectType === 'software' ? 'default' : 'outline'}
						size="sm"
						onclick={() => (form.selectedProjectType = 'software')}
						{disabled}
					>
						{$t('settings.api.projectScope.types.software')}
					</Button>
				</div>
				{#if form.selectedProjectType === null}
					<p class="text-xs text-muted-foreground">
						{$t('settings.api.projectScope.typeRequired')}
					</p>
				{/if}
			</div>
		{:else if form.projectScopeMode === 'projects'}
			<div class="flex flex-col gap-2 rounded-md border border-border bg-muted/20 p-3">
				<Input
					type="text"
					placeholder={$t('settings.api.projectScope.searchPlaceholder')}
					bind:value={form.projectSearch}
					{disabled}
					class="sm:max-w-xs"
				/>
				{#if availableProjects.length === 0}
					<p class="text-xs text-muted-foreground">
						{$t('settings.api.projectScope.noProjects')}
					</p>
				{:else if filtered.length === 0}
					<p class="text-xs text-muted-foreground">
						{$t('settings.api.projectScope.noMatchingProjects')}
					</p>
				{:else}
					<ul class="flex max-h-44 flex-col gap-1 overflow-y-auto rounded-md border border-border bg-background p-2">
						{#each filtered as proj (proj.id)}
							<li>
								<label class="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 hover:bg-muted/40">
									<Checkbox
										checked={form.selectedProjectIds.includes(proj.id)}
										{disabled}
										aria-label={proj.title}
										onCheckedChange={(v) => toggleProject(form, proj.id, v === true)}
									/>
									<span class="truncate text-sm">{proj.title}</span>
								</label>
							</li>
						{/each}
					</ul>
				{/if}
				{#if form.selectedProjectIds.length === 0}
					<p class="text-xs text-muted-foreground">
						{$t('settings.api.projectScope.projectsRequired')}
					</p>
				{/if}
			</div>
		{/if}
	</div>
{/snippet}

<section class="flex flex-col gap-4 rounded-lg border border-border bg-card p-5 shadow-sm">
	<div class="flex items-start justify-between gap-3">
		<div class="flex flex-col gap-0.5">
			<h2 class="text-sm font-semibold">{$t('settings.api.heading')}</h2>
			<p class="text-xs text-muted-foreground">{$t('settings.api.description')}</p>
		</div>
		<a
			href="https://github.com/lebe-dev/turboist/blob/main/API.md"
			onclick={handleExternalLinkClick}
			onauxclick={handleExternalLinkClick}
			target="_blank"
			rel="noopener noreferrer"
			class="flex shrink-0 items-center gap-1 text-xs text-muted-foreground underline underline-offset-2 transition-colors hover:text-foreground"
		>
			{$t('settings.api.docsLink')}
			<ArrowSquareOutIcon class="size-3.5 shrink-0" />
		</a>
	</div>

	<form
		class="flex flex-col gap-3"
		onsubmit={(e) => {
			e.preventDefault();
			onGenerate();
		}}
	>
		<Input
			type="text"
			placeholder={$t('settings.api.namePlaceholder')}
			bind:value={newName}
			disabled={creating}
			maxlength={64}
			class="sm:max-w-xs"
		/>

		{@render permissionsFields(createForm, creating)}

		<div>
			<Button
				type="submit"
				variant="secondary"
				disabled={creating || newName.trim() === '' || !isPermissionsValid(createForm)}
			>
				<PlusIcon class="size-4" />
				{creating ? $t('settings.api.generating') : $t('settings.api.generate')}
			</Button>
		</div>
	</form>

	{#if loading}
		<div class="text-xs text-muted-foreground">…</div>
	{:else if tokens.length === 0}
		<p class="text-xs text-muted-foreground">{$t('settings.api.empty')}</p>
	{:else}
		<ul class="flex flex-col gap-2">
			{#each tokens as tk (tk.id)}
				<li
					class="flex items-center justify-between gap-3 rounded-md border border-border bg-background px-3 py-2"
				>
					<div class="flex min-w-0 flex-col gap-1">
						<span class="text-sm font-medium">{tk.name}</span>
						<span class="text-xs text-muted-foreground">
							{$t('settings.api.created')}: {formatDate(tk.createdAt)}
						</span>
						<div class="flex flex-wrap gap-1">
							{#if tk.scopes && tk.scopes.length > 0}
								{#if tk.scopes.includes('*')}
									<Badge variant="default">{$t('settings.api.scopes.fullBadge')}</Badge>
								{:else}
									{#each tk.scopes as scope (scope)}
										<Badge variant="secondary">{scopeBadgeLabel(scope)}</Badge>
									{/each}
								{/if}
							{/if}
							<Badge variant="outline">{projectScopeBadgeLabel(tk)}</Badge>
						</div>
					</div>
					<div class="flex shrink-0 items-center gap-1">
						<button
							type="button"
							class="rounded-md p-2 text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
							aria-label={$t('settings.api.edit')}
							title={$t('settings.api.edit')}
							onclick={() => openEdit(tk)}
						>
							<PencilSimpleIcon class="size-4" />
						</button>
						<button
							type="button"
							class="rounded-md p-2 text-muted-foreground transition-colors hover:bg-muted/50 hover:text-destructive"
							aria-label={$t('settings.api.delete')}
							title={$t('settings.api.delete')}
							onclick={() => askDelete(tk.id)}
						>
							<TrashIcon class="size-4" />
						</button>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</section>

<AlertDialog.Root
	open={editingToken !== null}
	onOpenChange={(open) => {
		if (!open) closeEdit();
	}}
>
	<AlertDialog.Content size="lg" class="max-h-[90vh] overflow-y-auto">
		<AlertDialog.Header>
			<AlertDialog.Title>
				{$t('settings.api.editTitle', { values: { name: editingToken?.name ?? '' } })}
			</AlertDialog.Title>
			<AlertDialog.Description>{$t('settings.api.editDescription')}</AlertDialog.Description>
		</AlertDialog.Header>
		<form
			class="flex flex-col gap-4"
			onsubmit={(e) => {
				e.preventDefault();
				onSaveEdit();
			}}
		>
			{@render permissionsFields(editForm, savingEdit)}

			<AlertDialog.Footer>
				<Button type="button" variant="outline" onclick={closeEdit} disabled={savingEdit}>
					{$t('common.cancel')}
				</Button>
				<Button type="submit" disabled={savingEdit || !isPermissionsValid(editForm)}>
					{savingEdit ? $t('settings.api.saving') : $t('common.save')}
				</Button>
			</AlertDialog.Footer>
		</form>
	</AlertDialog.Content>
</AlertDialog.Root>

<AlertDialog.Root bind:open={deleteOpen}>
	<AlertDialog.Content>
		<AlertDialog.Header>
			<AlertDialog.Title>{$t('settings.api.confirmDeleteTitle')}</AlertDialog.Title>
			<AlertDialog.Description>
				{$t('settings.api.confirmDeleteDescription')}
			</AlertDialog.Description>
		</AlertDialog.Header>
		<AlertDialog.Footer>
			<AlertDialog.Cancel>{$t('common.cancel')}</AlertDialog.Cancel>
			<AlertDialog.Action onclick={onConfirmDelete}>
				{$t('settings.api.confirmDeleteAction')}
			</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>

<AlertDialog.Root
	open={createdToken !== null}
	onOpenChange={(open) => {
		if (!open) closeCreatedModal();
	}}
>
	<AlertDialog.Content size="lg">
		<AlertDialog.Header>
			<AlertDialog.Title>{createdToken?.name ?? ''}</AlertDialog.Title>
			<AlertDialog.Description>{$t('settings.api.warningOnce')}</AlertDialog.Description>
		</AlertDialog.Header>
		<div class="flex items-center gap-2">
			<code
				class="flex-1 break-all rounded-md border border-border bg-muted/40 px-2 py-1.5 font-mono text-xs"
				>{createdToken?.token ?? ''}</code
			>
			<Button type="button" variant="outline" size="sm" onclick={copyToken}>
				<CopyIcon class="size-4" />
				{$t('settings.api.copy')}
			</Button>
		</div>
		<AlertDialog.Footer>
			<AlertDialog.Action onclick={closeCreatedModal}>
				{$t('settings.api.close')}
			</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
