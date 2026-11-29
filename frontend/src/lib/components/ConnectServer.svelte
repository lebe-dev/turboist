<script lang="ts">
	import { t } from '$lib/i18n';
	import { probeServer, type ProbeFailure } from '$lib/native/connection';
	import { Button } from '$lib/components/ui/button';
	import { windowChromeStore } from '$lib/stores/windowChrome.svelte';
	import { onMount } from 'svelte';

	let {
		onconnect,
		initialError = ''
	}: { onconnect: (url: string) => void; initialError?: ProbeFailure | '' } = $props();

	let value = $state('');
	let error = $state('');
	let checking = $state(false);

	onMount(() => {
		error = message(initialError);
	});

	function message(reason: ProbeFailure | ''): string {
		switch (reason) {
			case 'outdated':
				return $t('connect.outdated');
			case 'insecure':
				return $t('connect.insecure');
			case 'invalid':
				return $t('connect.invalidUrl');
			case 'unreachable':
				return $t('connect.unreachable');
			default:
				return '';
		}
	}

	async function submit(e: Event) {
		e.preventDefault();
		error = '';
		checking = true;
		try {
			// The probe pins the confirmed HTTPS origin and checks the desktop
			// session capability on the shell; web and iOS keep the reachability
			// check of GET /api/config.
			const result = await probeServer(value);
			if (!result.ok) {
				error = message(result.reason);
				return;
			}
			onconnect(result.baseUrl);
		} finally {
			checking = false;
		}
	}
</script>

<div
	class="flex h-screen items-center justify-center p-6"
	data-tauri-drag-region={windowChromeStore.titlebarVisible ? undefined : 'deep'}
>
	<form onsubmit={submit} class="w-full max-w-sm space-y-4">
		<h1 class="text-lg font-semibold">{$t('connect.title')}</h1>
		<p class="text-sm text-muted-foreground">{$t('connect.subtitle')}</p>
		<input
			bind:value
			type="url"
			inputmode="url"
			autocapitalize="none"
			autocorrect="off"
			placeholder="https://turboist.example.com"
			class="w-full rounded-md border bg-background px-3 py-2 text-sm"
		/>
		{#if error}<p class="text-sm text-destructive">{error}</p>{/if}
		<Button type="submit" class="w-full" disabled={checking}>
			{checking ? $t('connect.checking') : $t('connect.connect')}
		</Button>
	</form>
</div>
