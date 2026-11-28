<script lang="ts">
	import { handleExternalLinkClick } from '$lib/native/externalLinks';
	import ArrowSquareOutIcon from 'phosphor-svelte/lib/ArrowSquareOut';
	import { t } from '$lib/i18n';
	import type { SoleLink } from '$lib/utils/markdown';

	let { link, compact = false }: { link: SoleLink; compact?: boolean } = $props();
</script>

<!-- eslint-disable svelte/no-navigation-without-resolve -->
<a
	href={link.href}
	draggable={false}
	target="_blank"
	rel="noopener noreferrer"
	title={$t('task.openLink')}
	class="inline-flex max-w-full items-center gap-1.5 rounded-md border border-border/60 bg-muted/40 font-medium text-foreground/80 transition-colors hover:border-border hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
	class:px-1.5={compact}
	class:py-0.5={compact}
	class:text-xs={compact}
	class:px-2.5={!compact}
	class:py-1={!compact}
	class:text-sm={!compact}
	onclick={(e) => {
		e.stopPropagation();
		handleExternalLinkClick(e);
	}}
	onauxclick={handleExternalLinkClick}
>
	<ArrowSquareOutIcon class="size-3.5 shrink-0" />
	<span class="truncate">{link.label}</span>
</a>
