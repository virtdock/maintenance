<script lang="ts">
	import Icon from './Icon.svelte';
	import PackageList from './PackageList.svelte';
	import { ago, gib, health, healthLabel, plural } from './format';
	import type { NodeView } from './types';

	let {
		node,
		selected = $bindable(false),
		selectable = true,
		oncheck
	}: { node: NodeView; selected?: boolean; selectable?: boolean; oncheck?: () => void } = $props();

	let open = $state(false);
	const h = $derived(health(node));
	const u = $derived(node.updates);
	const memPct = $derived(node.memTotal ? Math.min(100, Math.round((node.memAssigned * 100) / node.memTotal)) : 0);
	const canSelect = $derived(selectable && node.status === 'online' && node.supported && !node.busy);
</script>

<article class="node {h}" class:selected>
	<div class="top">
		{#if selectable}
			<label class="pick" title={canSelect ? 'Select for maintenance' : 'Not available'}>
				<input type="checkbox" bind:checked={selected} disabled={!canSelect} aria-label="Select {node.name}" />
			</label>
		{/if}
		<div class="title">
			<span class="dot"></span>
			<strong>{node.name}</strong>
			{#if node.mock}<span class="badge">demo</span>{/if}
		</div>
		<span class="state">
			{#if h === 'checking'}<Icon name="loader" size={13} spin />{/if}
			{node.busy ? 'In maintenance' : healthLabel[h]}
		</span>
	</div>

	<div class="sub">
		{#if u?.os}{u.os}{/if}
		{#if u?.kernel}<span class="sep">·</span><span class="mono">{u.kernel}</span>{/if}
		{#if !u?.os && !u?.kernel}{node.status === 'online' ? 'Not checked yet' : node.status}{/if}
	</div>

	<div class="figures">
		{#if u && u.checked && !u.error}
			<div class="big" class:zero={u.packages.length === 0}>
				<span class="n">{u.packages.length}</span>
				<span class="l">{u.packages.length === 1 ? 'update' : 'updates'}</span>
			</div>
			<div class="tags">
				{#if u.security > 0}
					<span class="tag sec"><Icon name="shield-alert" size={13} /> {plural(u.security, 'security fix', 'security fixes')}</span>
				{/if}
				{#if u.rebootRequired}
					<span class="tag reboot" title={u.rebootReason}><Icon name="reboot" size={13} /> Reboot needed</span>
				{/if}
				{#if u.packages.length === 0 && !u.rebootRequired}
					<span class="tag ok"><Icon name="check" size={13} /> All good</span>
				{/if}
			</div>
		{:else if u?.error}
			<p class="err"><Icon name="alert" size={14} /> {u.error}</p>
		{:else if !node.supported}
			<p class="muted">Updates need an SSH or local node.</p>
		{:else}
			<p class="muted">Press “Check now” to look for updates.</p>
		{/if}
	</div>

	<div class="mem" title="Memory assigned to VMs: {gib(node.memAssigned)} of {gib(node.memTotal)}">
		<div class="memline">
			<span><Icon name="vm" size={13} /> {plural(node.running, 'VM')} running</span>
			<span class="muted">{memPct}% memory</span>
		</div>
		<div class="bar"><div style="width:{memPct}%"></div></div>
	</div>

	{#if u?.hint && !u.simulated}
		<details class="hint">
			<summary><Icon name="info" size={13} /> {u.canApply ? 'Reboots need sudo' : 'Installing needs sudo'}</summary>
			<pre>{u.hint}</pre>
		</details>
	{/if}

	<footer>
		{#if u && u.packages.length > 0}
			<button class="btn ghost sm" onclick={() => (open = !open)} aria-expanded={open}>
				<Icon name={open ? 'up' : 'down'} size={14} />
				{open ? 'Hide' : 'Show'} packages
			</button>
		{:else}
			<span></span>
		{/if}
		<span class="muted small">
			{#if u?.stale}<span title="The package lists couldn't be refreshed (no sudo)">may be stale · </span>{/if}
			{u?.checked ? 'Checked ' + ago(u.checked) : ''}
		</span>
		{#if oncheck && node.status === 'online' && node.supported}
			<button class="btn ghost sm icon" title="Check {node.name} now" aria-label="Check {node.name} now" onclick={oncheck} disabled={u?.checking || node.busy}>
				<Icon name="refresh" size={14} spin={u?.checking} />
			</button>
		{/if}
	</footer>

	{#if open && u}
		<div class="pkgs"><PackageList packages={u.packages} limit={12} /></div>
	{/if}
</article>

<style>
	.node {
		--c: var(--text-muted);
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		padding: 1rem 1rem 0.75rem;
		background: var(--surface);
		border: 1px solid var(--border);
		border-radius: var(--radius);
		box-shadow: var(--shadow);
		overflow: hidden;
		transition:
			border-color 0.15s,
			box-shadow 0.15s;
	}
	.node::before {
		content: '';
		position: absolute;
		inset: 0 auto 0 0;
		width: 3px;
		background: var(--c);
	}
	.node.ok {
		--c: var(--good);
	}
	.node.updates {
		--c: var(--accent);
	}
	.node.security,
	.node.error {
		--c: var(--critical);
	}
	.node.reboot {
		--c: var(--warning);
	}
	.node.checking {
		--c: var(--accent);
	}
	.node.selected {
		border-color: var(--accent);
		box-shadow: 0 0 0 1px var(--accent), var(--shadow);
	}
	.top {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.pick {
		display: flex;
		cursor: pointer;
	}
	.pick input {
		width: 1rem;
		height: 1rem;
		accent-color: var(--accent);
		cursor: pointer;
	}
	.title {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		min-width: 0;
		flex: 1;
	}
	.title strong {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.dot {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
		background: var(--c);
		box-shadow: 0 0 0 3px color-mix(in oklab, var(--c) 22%, transparent);
		flex-shrink: 0;
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--c);
		white-space: nowrap;
	}
	.node.ok .state {
		color: var(--good-text);
	}
	.node.security .state,
	.node.error .state {
		color: var(--critical-text);
	}
	.sub {
		font-size: 0.8125rem;
		color: var(--text-muted);
		margin-top: -0.35rem;
		min-height: 1.2em;
	}
	.sep {
		margin: 0 0.35rem;
	}
	.mono {
		font-family: var(--mono);
		font-size: 0.75rem;
	}
	.figures {
		display: flex;
		align-items: center;
		gap: 1rem;
		min-height: 3rem;
	}
	.big {
		display: flex;
		align-items: baseline;
		gap: 0.35rem;
	}
	.big .n {
		font-size: 2rem;
		font-weight: 650;
		line-height: 1;
		font-variant-numeric: tabular-nums;
	}
	.big.zero .n {
		color: var(--text-muted);
	}
	.big .l {
		color: var(--text-muted);
		font-size: 0.8125rem;
	}
	.tags {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		align-items: flex-start;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.75rem;
		font-weight: 500;
		padding: 0.1rem 0.5rem;
		border-radius: 999px;
	}
	.tag.sec {
		color: var(--critical-text);
		background: color-mix(in oklab, var(--critical) 12%, transparent);
	}
	.tag.reboot {
		color: var(--text);
		background: color-mix(in oklab, var(--warning) 18%, transparent);
	}
	.tag.ok {
		color: var(--good-text);
		background: color-mix(in oklab, var(--good) 12%, transparent);
	}
	.err {
		display: flex;
		gap: 0.4rem;
		align-items: flex-start;
		color: var(--critical-text);
		font-size: 0.8125rem;
		margin: 0;
		overflow-wrap: anywhere;
	}
	.muted {
		color: var(--text-muted);
	}
	p.muted {
		margin: 0;
		font-size: 0.8125rem;
	}
	.small {
		font-size: 0.75rem;
	}
	.mem {
		font-size: 0.75rem;
	}
	.memline {
		display: flex;
		justify-content: space-between;
		margin-bottom: 0.3rem;
	}
	.memline span:first-child {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
	}
	.bar {
		height: 4px;
		border-radius: 2px;
		background: var(--surface-2);
		overflow: hidden;
	}
	.bar div {
		height: 100%;
		background: var(--series-1);
		border-radius: 2px;
	}
	.hint summary {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.75rem;
		color: var(--text-muted);
		cursor: pointer;
	}
	.hint pre {
		white-space: pre-wrap;
		font-size: 0.6875rem;
		background: var(--surface-2);
		padding: 0.5rem;
		border-radius: var(--radius-sm);
		margin: 0.4rem 0 0;
	}
	footer {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		border-top: 1px solid var(--border);
		padding-top: 0.55rem;
		margin-top: auto;
	}
	footer .small {
		flex: 1;
		text-align: right;
	}
	.pkgs {
		border-top: 1px solid var(--border);
		padding-top: 0.5rem;
	}
</style>
