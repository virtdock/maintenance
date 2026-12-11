<script lang="ts">
	import Dialog from './lib/Dialog.svelte';
	import Icon from './lib/Icon.svelte';
	import NodeCard from './lib/NodeCard.svelte';
	import RunView from './lib/RunView.svelte';
	import Wizard from './lib/Wizard.svelte';
	import { ago, duration, health, plural, statusLabel, until, when } from './lib/format';
	import { store } from './lib/store.svelte';
	import type { NodeView } from './lib/types';

	let { preselect = [] }: { preselect?: string[] } = $props();

	let selected = $state<string[]>([]);
	let filter = $state<'all' | 'attention'>('all');
	let wizard = $state(false);
	let viewRun = $state<string | null>(null);
	let checking = $state(false);

	$effect(() => {
		if (preselect.length) selected = [...preselect];
	});

	const o = $derived(store.overview);
	const admin = $derived(store.host?.can('admin') ?? false);
	const nodes = $derived(o?.nodes ?? []);
	const selectable = (n: NodeView) => n.status === 'online' && n.supported && !n.busy;
	const shown = $derived(
		filter === 'all' ? nodes : nodes.filter((n) => ['updates', 'security', 'reboot', 'error'].includes(health(n)))
	);

	// Drop selections that can't be maintained any more.
	$effect(() => {
		const ok = new Set(nodes.filter(selectable).map((n) => n.id));
		if (selected.some((id) => !ok.has(id))) selected = selected.filter((id) => ok.has(id));
	});

	const stats = $derived.by(() => {
		let upToDate = 0,
			checked = 0,
			pkgs = 0,
			sec = 0,
			secNodes = 0,
			reboot = 0;
		for (const n of nodes) {
			const u = n.updates;
			if (!u?.checked || u.error) continue;
			checked++;
			pkgs += u.packages.length;
			sec += u.security;
			if (u.security) secNodes++;
			if (u.rebootRequired) reboot++;
			if (!u.packages.length && !u.rebootRequired) upToDate++;
		}
		return { upToDate, checked, pkgs, sec, secNodes, reboot };
	});

	function toggle(id: string, on: boolean) {
		selected = on ? [...new Set([...selected, id])] : selected.filter((x) => x !== id);
	}

	const allSelectable = $derived(shown.filter(selectable));
	const allOn = $derived(allSelectable.length > 0 && allSelectable.every((n) => selected.includes(n.id)));
	const someOn = $derived(selected.length > 0 && !allOn);

	function selectAll(on: boolean) {
		selected = on ? allSelectable.map((n) => n.id) : [];
	}

	function selectNeeding() {
		selected = nodes.filter((n) => selectable(n) && ['updates', 'security', 'reboot'].includes(health(n))).map((n) => n.id);
	}

	async function check(ids: string[] = []) {
		checking = true;
		try {
			await store.check(ids);
		} catch (e) {
			store.host?.toast('error', (e as Error).message);
		} finally {
			checking = false;
		}
	}

	const selectedNodes = $derived(selected.map((id) => nodes.find((n) => n.id === id)).filter((n): n is NodeView => !!n));
</script>

<div class="page">
	<header class="ph">
		<div>
			<h1><Icon name="shield" size={22} /> Updates &amp; maintenance</h1>
			<p class="muted">
				{#if o?.checking}
					<Icon name="loader" size={12} spin /> Checking nodes for updates…
				{:else if o?.lastCheck}
					Checked {ago(o.lastCheck)} · next automatic check {until(o.nextCheck)}
				{:else}
					Find pending updates and patch your nodes one at a time, without stopping your VMs.
				{/if}
			</p>
		</div>
		{#if admin}
			<div class="actions">
				<button class="btn" onclick={() => check()} disabled={checking || o?.checking}>
					<Icon name="refresh" size={14} spin={checking || o?.checking} /> Check now
				</button>
				<button class="btn primary" disabled={selected.length === 0 || !!o?.active} onclick={() => (wizard = true)} title={o?.active ? 'A run is already in progress' : ''}>
					<Icon name="wrench" size={14} /> Maintain {selected.length ? plural(selected.length, 'node') : 'selected'}
				</button>
			</div>
		{/if}
	</header>

	{#if store.error}
		<div class="alert"><Icon name="alert" /> {store.error}</div>
	{/if}

	{#if o?.active}
		<div class="card activecard">
			<div class="card-body"><RunView id={o.active.id} /></div>
		</div>
	{/if}

	{#if !o && !store.error}
		<p class="muted loading"><Icon name="loader" spin /> Loading…</p>
	{:else if o}
		<div class="tiles">
			<div class="tile ok">
				<span class="ic"><Icon name="check" size={18} /></span>
				<div><span class="n">{stats.upToDate}<small>/{nodes.length}</small></span><span class="l">nodes up to date</span></div>
			</div>
			<div class="tile upd">
				<span class="ic"><Icon name="package" size={18} /></span>
				<div><span class="n">{stats.pkgs}</span><span class="l">updates pending</span></div>
			</div>
			<div class="tile sec">
				<span class="ic"><Icon name="shield-alert" size={18} /></span>
				<div>
					<span class="n">{stats.sec}</span>
					<span class="l">security fixes{stats.secNodes ? ` on ${plural(stats.secNodes, 'node')}` : ''}</span>
				</div>
			</div>
			<div class="tile reb">
				<span class="ic"><Icon name="reboot" size={18} /></span>
				<div><span class="n">{stats.reboot}</span><span class="l">{stats.reboot === 1 ? 'node needs' : 'nodes need'} a reboot</span></div>
			</div>
		</div>

		<div class="bar">
			{#if admin}
				<label class="selall">
					<input type="checkbox" checked={allOn} indeterminate={someOn} onchange={(e) => selectAll((e.currentTarget as HTMLInputElement).checked)} disabled={allSelectable.length === 0} />
					{selected.length ? `${selected.length} selected` : 'Select all'}
				</label>
				<button class="btn ghost sm" onclick={selectNeeding}>Select nodes with updates</button>
				{#if selected.length}<button class="btn ghost sm" onclick={() => (selected = [])}>Clear</button>{/if}
			{/if}
			<span class="spacer"></span>
			<div class="seg">
				<button class:on={filter === 'all'} onclick={() => (filter = 'all')}>All nodes</button>
				<button class:on={filter === 'attention'} onclick={() => (filter = 'attention')}>Needs attention</button>
			</div>
		</div>

		{#if shown.length === 0}
			<div class="card"><div class="empty">
				{#if nodes.length === 0}No nodes yet. Add one under Nodes.{:else}<Icon name="check" /> Every node is up to date.{/if}
			</div></div>
		{:else}
			<div class="nodegrid">
				{#each shown as n (n.id)}
					<NodeCard
						node={n}
						selectable={admin}
						bind:selected={() => selected.includes(n.id), (v) => toggle(n.id, v)}
						oncheck={admin ? () => check([n.id]) : undefined}
					/>
				{/each}
			</div>
		{/if}

		{#if o.recent.length}
			<div class="card">
				<div class="card-header"><span class="card-title"><Icon name="history" size={15} /> Recent runs</span></div>
				<div class="card-body flush">
					<ul class="history">
						{#each o.recent as r (r.id)}
							<li>
								<button onclick={() => (viewRun = r.id)}>
									<span class="hs {r.status}"><Icon name={r.status === 'done' ? 'check' : r.status === 'aborted' ? 'stop' : 'alert'} size={13} /></span>
									<span class="hn">{r.nodes.map((n) => n.name).join(', ')}</span>
									<span class="muted small">{statusLabel[r.status]}</span>
									<span class="muted small">{when(r.started ?? r.created)}</span>
									<span class="muted small">{duration(r.started, r.finished)}</span>
									<span class="muted small hide-sm">{r.createdBy ?? ''}</span>
									<Icon name="right" size={14} />
								</button>
							</li>
						{/each}
					</ul>
				</div>
			</div>
		{/if}
	{/if}
</div>

<Wizard bind:open={wizard} nodes={selectedNodes} all={nodes} onstarted={() => (selected = [])} />

<Dialog bind:open={() => !!viewRun, (v) => { if (!v) viewRun = null; }} title="Maintenance run" wide>
	{#if viewRun}<RunView id={viewRun} onclose={() => (viewRun = null)} />{/if}
</Dialog>

<style>
	.page {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
	}
	.ph {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1 {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0;
		font-size: 1.375rem;
	}
	.ph p {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		margin: 0.35rem 0 0;
		font-size: 0.875rem;
	}
	.actions {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 0.75rem;
	}
	.loading {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.activecard {
		border-color: color-mix(in oklab, var(--accent) 45%, var(--border));
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0.75rem;
	}
	@media (max-width: 900px) {
		.tiles {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	.tile {
		--c: var(--accent);
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.9rem 1rem;
		background: var(--surface);
		border: 1px solid var(--border);
		border-radius: var(--radius);
		box-shadow: var(--shadow);
	}
	.tile.ok {
		--c: var(--good);
	}
	.tile.sec {
		--c: var(--critical);
	}
	.tile.reb {
		--c: var(--warning);
	}
	.tile .ic {
		display: grid;
		place-items: center;
		width: 2.4rem;
		height: 2.4rem;
		border-radius: 10px;
		color: var(--c);
		background: color-mix(in oklab, var(--c) 14%, transparent);
		flex-shrink: 0;
	}
	.tile div {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.tile .n {
		font-size: 1.5rem;
		font-weight: 650;
		line-height: 1.1;
		font-variant-numeric: tabular-nums;
	}
	.tile .n small {
		font-size: 0.875rem;
		color: var(--text-muted);
		font-weight: 500;
	}
	.tile .l {
		font-size: 0.75rem;
		color: var(--text-muted);
	}
	.bar {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
		margin-bottom: -0.5rem;
	}
	.selall {
		display: inline-flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.8125rem;
		font-weight: 500;
		cursor: pointer;
		padding-left: 1rem;
	}
	.selall input {
		width: 1rem;
		height: 1rem;
		accent-color: var(--accent);
	}
	.spacer {
		flex: 1;
	}
	.nodegrid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(19rem, 1fr));
		gap: 0.85rem;
		align-items: start;
	}
	.empty {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
	}
	.history {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.history li + li {
		border-top: 1px solid var(--border);
	}
	.history button {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) 7rem 10rem 5rem 7rem auto;
		align-items: center;
		gap: 0.75rem;
		width: 100%;
		padding: 0.65rem 1rem;
		background: none;
		border: 0;
		color: inherit;
		font: inherit;
		text-align: left;
		cursor: pointer;
	}
	.history button:hover {
		background: var(--hover);
	}
	@media (max-width: 760px) {
		.history button {
			grid-template-columns: auto minmax(0, 1fr) auto auto;
		}
		.history .small:nth-of-type(n + 3),
		.hide-sm {
			display: none;
		}
	}
	.hn {
		font-weight: 500;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.hs {
		display: grid;
		place-items: center;
		width: 1.5rem;
		height: 1.5rem;
		border-radius: 50%;
		color: var(--critical-text);
		background: color-mix(in oklab, var(--critical) 14%, transparent);
	}
	.hs.done {
		color: var(--good-text);
		background: color-mix(in oklab, var(--good) 14%, transparent);
	}
	.hs.aborted {
		color: var(--text-muted);
		background: var(--surface-2);
	}
</style>
