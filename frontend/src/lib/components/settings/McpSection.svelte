<script lang="ts">
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import CheckIcon from 'phosphor-svelte/lib/Check';
	import CopyIcon from 'phosphor-svelte/lib/Copy';
	import { t } from '$lib/i18n';
	import { getApiClient } from '$lib/api/client';
	import { configStore } from '$lib/stores/config.svelte';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';

	type CopyTarget = 'endpoint' | 'config';

	const enabled = $derived(configStore.value?.mcpEnabled ?? false);

	function resolveOrigin(): string {
		let base = '';
		try {
			base = getApiClient().baseUrl;
		} catch {
			base = '';
		}
		if (!base && typeof window !== 'undefined') {
			base = window.location.origin;
		}
		return base.replace(/\/+$/, '');
	}

	const origin = $derived(resolveOrigin());
	const endpoint = $derived(`${origin}/api/mcp`);

	const configSnippet = $derived(
		JSON.stringify(
			{
				mcpServers: {
					turboist: {
						type: 'http',
						url: endpoint,
						headers: {
							Authorization: 'Bearer <YOUR_API_TOKEN>'
						}
					}
				}
			},
			null,
			2
		)
	);

	let copied = $state<CopyTarget | null>(null);
	let resetTimer: ReturnType<typeof setTimeout> | null = null;

	onDestroy(() => {
		if (resetTimer) clearTimeout(resetTimer);
	});

	async function copy(value: string, target: CopyTarget): Promise<void> {
		try {
			await navigator.clipboard.writeText(value);
			copied = target;
			toast.success($t('settings.api.mcp.copied'));
			if (resetTimer) clearTimeout(resetTimer);
			resetTimer = setTimeout(() => {
				copied = null;
				resetTimer = null;
			}, 2000);
		} catch {
			// clipboard may be blocked; the value can still be selected manually
		}
	}
</script>

<section class="flex flex-col gap-4 rounded-lg border border-border bg-card p-5 shadow-sm">
	<div class="flex items-start justify-between gap-3">
		<div class="flex flex-col gap-0.5">
			<h2 class="text-sm font-semibold">{$t('settings.api.mcp.heading')}</h2>
			<p class="text-xs text-muted-foreground">{$t('settings.api.mcp.description')}</p>
		</div>
		<Badge variant={enabled ? 'default' : 'secondary'} class="shrink-0">
			{enabled ? $t('settings.api.mcp.statusEnabled') : $t('settings.api.mcp.statusDisabled')}
		</Badge>
	</div>

	{#if !enabled}
		<p class="text-xs text-muted-foreground">{$t('settings.api.mcp.disabledHint')}</p>
	{/if}

	<div class="flex flex-col gap-1.5">
		<span class="text-xs font-medium text-muted-foreground">
			{$t('settings.api.mcp.endpointLabel')}
		</span>
		<div class="flex items-center gap-2">
			<code
				class="min-w-0 flex-1 rounded-md border border-border bg-muted/40 px-2 py-1.5 font-mono text-xs break-all"
			>
				{endpoint}
			</code>
			<Button
				type="button"
				variant="outline"
				size="sm"
				aria-label={$t('settings.api.mcp.copyEndpointLabel')}
				onclick={() => copy(endpoint, 'endpoint')}
			>
				{#if copied === 'endpoint'}
					<CheckIcon class="size-4" />
				{:else}
					<CopyIcon class="size-4" />
				{/if}
				{$t(copied === 'endpoint' ? 'settings.api.mcp.copied' : 'settings.api.mcp.copy')}
			</Button>
		</div>
		<p class="text-[11px] text-muted-foreground">{$t('settings.api.mcp.endpointHint')}</p>
	</div>

	<div class="flex flex-col gap-1.5">
		<span class="text-xs font-medium text-muted-foreground">
			{$t('settings.api.mcp.authLabel')}
		</span>
		<p class="text-xs text-muted-foreground">{$t('settings.api.mcp.authDescription')}</p>
		<div class="flex flex-wrap gap-2 text-[11px]">
			<code class="rounded-md border border-border bg-muted/40 px-1.5 py-0.5 font-mono">
				POST /api/mcp
			</code>
			<code class="rounded-md border border-border bg-muted/40 px-1.5 py-0.5 font-mono">
				Authorization: Bearer &lt;API token&gt;
			</code>
		</div>
		<p class="text-[11px] text-muted-foreground">{$t('settings.api.mcp.authTokensHint')}</p>
	</div>

	<div class="flex flex-col gap-1.5">
		<div class="flex items-start justify-between gap-3">
			<div class="flex flex-col gap-0.5">
				<span class="text-xs font-medium text-muted-foreground">
					{$t('settings.api.mcp.configLabel')}
				</span>
				<p class="text-[11px] text-muted-foreground">
					{$t('settings.api.mcp.configDescription')}
				</p>
			</div>
			<Button
				type="button"
				variant="outline"
				size="sm"
				class="shrink-0"
				aria-label={$t('settings.api.mcp.copyConfigLabel')}
				onclick={() => copy(configSnippet, 'config')}
			>
				{#if copied === 'config'}
					<CheckIcon class="size-4" />
				{:else}
					<CopyIcon class="size-4" />
				{/if}
				{$t(copied === 'config' ? 'settings.api.mcp.copied' : 'settings.api.mcp.copy')}
			</Button>
		</div>
		<pre
			class="overflow-x-auto rounded-md border border-border bg-muted/40 px-3 py-2 font-mono text-xs"><code
				>{configSnippet}</code
			></pre>
	</div>
</section>
