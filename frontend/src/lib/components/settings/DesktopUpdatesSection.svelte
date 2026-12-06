<script lang="ts">
	import { onMount } from 'svelte';
	import ArrowsClockwiseIcon from 'phosphor-svelte/lib/ArrowsClockwise';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { Progress } from '$lib/components/ui/progress';
	import { Spinner } from '$lib/components/ui/spinner';
	import { Switch } from '$lib/components/ui/switch';
	import ConfirmDestructiveDialog from '$lib/components/dialog/ConfirmDestructiveDialog.svelte';
	import { t } from '$lib/i18n';
	import { openExternalLink } from '$lib/native/externalLinks';
	import { updaterStore, type UpdaterStore } from '$lib/desktop/updater.svelte';

	let { store = updaterStore }: { store?: UpdaterStore } = $props();

	let switching = $state(false);
	let warningOpen = $state(false);

	const status = $derived(store.status);
	const available = $derived(store.available);
	const phase = $derived(store.state);

	const errorText = $derived.by(() => {
		const raw = status?.error ?? store.lastError ?? '';
		if (!raw) return '';
		if (/rate limit/i.test(raw)) return $t('settings.updates.rateLimited');
		if (/download/i.test(raw)) return $t('settings.updates.downloadFailed');
		if (/install|verify|signature/i.test(raw)) return $t('settings.updates.verifyFailed');
		return raw;
	});

	const showError = $derived(phase === 'error' || !!store.lastError);

	function checkedAt(value: number | null): string {
		if (!value) return '';
		const date = new Date(value);
		return Number.isNaN(date.getTime()) ? '' : date.toLocaleString();
	}

	async function toggle(autoCheck: boolean, betaChannel: boolean): Promise<void> {
		if (switching) return;
		switching = true;
		try {
			await store.setPreferences(autoCheck, betaChannel);
		} finally {
			switching = false;
		}
	}

	function setAutoCheck(value: boolean): void {
		void toggle(value, store.betaChannel);
	}

	function setBetaChannel(value: boolean): void {
		void toggle(store.autoCheck, value);
	}

	function requestInstall(): void {
		const work = store.pendingWork();
		if (work.draft || work.outbox > 0) {
			warningOpen = true;
			return;
		}
		void store.install();
	}

	function confirmInstall(): Promise<void> {
		return store.install();
	}

	onMount(() => {
		void store.load();
	});
</script>

{#if store.supported}
	<section class="flex flex-col gap-4 rounded-lg border border-border bg-card p-5 shadow-sm">
		<div class="flex flex-col gap-0.5">
			<h2 class="text-sm font-semibold">{$t('settings.updates.heading')}</h2>
			<p class="text-xs text-muted-foreground">{$t('settings.updates.description')}</p>
		</div>

		{#if store.loading && !status}
			<p role="status" class="text-xs text-muted-foreground">{$t('app.loading')}</p>
		{:else if status}
			<div class="flex flex-col gap-3">
				<p class="font-mono text-xs text-muted-foreground">
					{$t('settings.updates.currentVersion', {
						values: { version: store.currentVersion || '-' }
					})}
				</p>

				{#if status.loadError}
					<p role="alert" class="text-xs break-words text-destructive">
						{$t('settings.updates.checkFailed')}
						{status.loadError}
					</p>
				{/if}

				<div class="flex items-start justify-between gap-3">
					<div class="flex flex-col gap-0.5">
						<span class="text-sm font-medium">{$t('settings.updates.autoCheckLabel')}</span>
						<span class="text-xs text-muted-foreground">
							{$t('settings.updates.autoCheckDescription')}
						</span>
					</div>
					<Switch
						checked={store.autoCheck}
						onCheckedChange={setAutoCheck}
						disabled={switching}
						aria-label={$t('settings.updates.autoCheckLabel')}
					/>
				</div>

				<div class="flex items-start justify-between gap-3">
					<div class="flex flex-col gap-0.5">
						<span class="text-sm font-medium">{$t('settings.updates.betaLabel')}</span>
						<span class="text-xs text-muted-foreground">
							{$t('settings.updates.betaDescription')}
						</span>
					</div>
					<Switch
						checked={store.betaChannel}
						onCheckedChange={setBetaChannel}
						disabled={switching}
						aria-label={$t('settings.updates.betaLabel')}
					/>
				</div>

				<div class="flex flex-wrap items-center justify-between gap-2">
					<p role="status" class="text-xs text-muted-foreground">
						{#if phase === 'checking'}
							{$t('settings.updates.checking')}
						{:else if status.lastCheckedAt}
							{$t('settings.updates.lastChecked', {
								values: { date: checkedAt(status.lastCheckedAt) }
							})}
						{:else}
							{$t('settings.updates.neverChecked')}
						{/if}
					</p>
					<Button
						variant="outline"
						size="sm"
						onclick={() => void store.checkNow()}
						disabled={store.busy}
					>
						{#if phase === 'checking'}
							<Spinner class="size-3.5" />
						{:else}
							<ArrowsClockwiseIcon class="size-3.5" />
						{/if}
						{$t('settings.updates.checkNow')}
					</Button>
				</div>

				{#if showError}
					<div
						role="alert"
						class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2"
					>
						<p class="min-w-0 text-xs break-words text-destructive">
							{errorText || $t('settings.updates.checkFailed')}
						</p>
						<Button
							variant="outline"
							size="sm"
							onclick={() => void store.checkNow()}
							disabled={store.busy}
						>
							{$t('app.retry')}
						</Button>
					</div>
				{:else if phase === 'upToDate'}
					<p role="status" class="text-xs text-muted-foreground">
						{$t('settings.updates.upToDate')}
					</p>
				{:else if available && (phase === 'available' || phase === 'downloading' || phase === 'installing')}
					<div class="flex flex-col gap-2 rounded-md border border-border bg-muted/30 p-3">
						<div class="flex flex-wrap items-center gap-2">
							<span class="text-sm font-medium">
								{$t('settings.updates.available.version', {
									values: { version: available.version }
								})}
							</span>
							{#if available.isPrerelease}
								<Badge variant="secondary">{$t('settings.updates.available.betaBadge')}</Badge>
							{/if}
						</div>

						{#if phase === 'installing'}
							<p role="status" class="text-xs text-muted-foreground">
								{$t('settings.updates.installing')}
							</p>
						{:else if phase === 'downloading'}
							<div class="flex flex-col gap-1">
								<p role="status" class="text-xs text-muted-foreground">
									{$t('settings.updates.downloading', {
										values: { percent: store.progressPercent ?? 0 }
									})}
								</p>
								<Progress value={store.progressPercent ?? 0} />
							</div>
						{/if}

						<div class="flex flex-wrap items-center gap-2">
							{#if available.releaseUrl}
								<Button
									variant="outline"
									size="sm"
									onclick={() => available && openExternalLink(available.releaseUrl ?? '')}
								>
									{$t('settings.updates.available.releaseNotes')}
								</Button>
							{/if}
							<Button size="sm" onclick={requestInstall} disabled={store.busy}>
								{$t('settings.updates.available.installAndRestart')}
							</Button>
						</div>
					</div>
				{/if}
			</div>
		{:else}
			<div class="flex flex-wrap items-center justify-between gap-2">
				<p role="alert" class="text-xs break-words text-destructive">
					{$t('settings.updates.checkFailed')}
					{store.lastError ?? ''}
				</p>
				<Button variant="outline" size="sm" onclick={() => void store.load()}>
					{$t('app.retry')}
				</Button>
			</div>
		{/if}
	</section>
{/if}

<ConfirmDestructiveDialog
	bind:open={warningOpen}
	variant="default"
	title={$t('settings.updates.available.installAndRestart')}
	description={$t('settings.updates.restartWarning')}
	confirmLabel={$t('settings.updates.available.installAndRestart')}
	onConfirm={confirmInstall}
/>
