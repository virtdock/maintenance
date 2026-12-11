<script lang="ts">
	import Icon from './Icon.svelte';
	import type { Package } from './types';

	let { packages, limit = 0 }: { packages: Package[]; limit?: number } = $props();
	let filter = $state('');
	let all = $state(false);

	const shown = $derived.by(() => {
		const f = filter.trim().toLowerCase();
		const list = f ? packages.filter((p) => p.name.toLowerCase().includes(f)) : packages;
		return limit && !all && !f ? list.slice(0, limit) : list;
	});
</script>

{#if packages.length === 0}
	<p class="none"><Icon name="check" /> Nothing to install</p>
{:else}
	{#if packages.length > 8}
		<input class="input filter" type="search" placeholder="Filter {packages.length} packages" bind:value={filter} />
	{/if}
	<div class="wrap">
		<table>
			<thead>
				<tr><th>Package</th><th>Installed</th><th></th><th>New</th></tr>
			</thead>
			<tbody>
				{#each shown as p (p.name)}
					<tr>
						<td class="name">
							{p.name}
							{#if p.security}<span class="sec" title="Security update"><Icon name="shield" size={12} /> security</span>{/if}
						</td>
						<td class="mono muted">{p.from || '—'}</td>
						<td class="arrow"><Icon name="migrate" size={12} /></td>
						<td class="mono">{p.to}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	{#if limit && !all && !filter && packages.length > limit}
		<button class="btn ghost sm more" onclick={() => (all = true)}>Show all {packages.length}</button>
	{/if}
{/if}

<style>
	.wrap {
		overflow-x: auto;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.8125rem;
	}
	th {
		text-align: left;
		font-weight: 500;
		color: var(--text-muted);
		font-size: 0.75rem;
		padding: 0.35rem 0.5rem;
		border-bottom: 1px solid var(--border);
	}
	td {
		padding: 0.35rem 0.5rem;
		border-bottom: 1px solid color-mix(in oklab, var(--border) 60%, transparent);
		vertical-align: middle;
	}
	tr:last-child td {
		border-bottom: 0;
	}
	.name {
		font-weight: 500;
		white-space: nowrap;
	}
	.mono {
		font-family: var(--mono);
		font-size: 0.75rem;
		word-break: break-all;
	}
	.muted {
		color: var(--text-muted);
	}
	.arrow {
		color: var(--text-muted);
		width: 1rem;
	}
	.sec {
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
		margin-left: 0.4rem;
		padding: 0 0.4rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 500;
		color: var(--critical-text);
		background: color-mix(in oklab, var(--critical) 12%, transparent);
	}
	.none {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		color: var(--good-text);
		margin: 0.25rem 0;
	}
	.filter {
		width: 100%;
		margin-bottom: 0.5rem;
	}
	.more {
		margin-top: 0.4rem;
	}
</style>
