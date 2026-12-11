<script lang="ts">
	import Icon from './lib/Icon.svelte';
	import { health, plural, runProgress, statusLabel } from './lib/format';
	import { store } from './lib/store.svelte';

	let { page }: { page: string } = $props();

	const o = $derived(store.overview);
	const counts = $derived.by(() => {
		const c = { ok: 0, updates: 0, security: 0, reboot: 0, other: 0, pkgs: 0 };
		for (const n of o?.nodes ?? []) {
			const h = health(n);
			if (h === 'ok') c.ok++;
			else if (h === 'updates') c.updates++;
			else if (h === 'security') c.security++;
			else if (h === 'reboot') c.reboot++;
			else c.other++;
			c.pkgs += n.updates?.packages.length ?? 0;
		}
		return c;
	});
	const total = $derived(o?.nodes.length ?? 0);
	// Ring segments: ok, updates, security, reboot, other.
	const segs = $derived.by(() => {
		const parts = [
			{ n: counts.ok, c: 'var(--good)' },
			{ n: counts.updates, c: 'var(--accent)' },
			{ n: counts.security, c: 'var(--critical)' },
			{ n: counts.reboot, c: 'var(--warning)' },
			{ n: counts.other, c: 'var(--border)' }
		];
		const C = 2 * Math.PI * 15.5;
		let off = 0;
		return parts
			.filter((p) => p.n > 0)
			.map((p) => {
				const len = total ? (p.n / total) * C : 0;
				const s = { c: p.c, dash: `${len} ${C - len}`, off: -off };
				off += len;
				return s;
			});
	});
</script>

<div class="card w">
	<div class="card-header">
		<span class="card-title"><Icon name="shield" size={15} /> Updates</span>
		<button class="btn ghost sm" onclick={() => store.host?.navigate(page)}>Open <Icon name="right" size={13} /></button>
	</div>
	<div class="card-body">
		{#if !o}
			<p class="muted"><Icon name="loader" spin size={14} /> Loading…</p>
		{:else if o.active}
			{@const a = o.active}
			{@const p = runProgress(a)}
			{@const cur = a.nodes.find((n) => !['done', 'skipped'].includes(n.status))}
			<div class="active">
				<div class="row">
					<strong>Maintenance {statusLabel[a.status].toLowerCase()}</strong>
					<span class="muted">{p}%</span>
				</div>
				<div class="prog {a.status}"><div style="width:{p}%"></div></div>
				<span class="muted small">
					{#if cur}{cur.name}: {cur.steps.find((s) => s.status === 'running' || s.status === 'failed')?.title ?? 'waiting'}{/if}
					· {a.nodes.filter((n) => n.status === 'done').length}/{a.nodes.length} nodes done
				</span>
			</div>
		{:else}
			<div class="sum">
				<svg viewBox="0 0 36 36" width="76" height="76" aria-hidden="true">
					<circle cx="18" cy="18" r="15.5" fill="none" stroke="var(--surface-2)" stroke-width="4" />
					{#each segs as s, i (i)}
						<circle cx="18" cy="18" r="15.5" fill="none" stroke={s.c} stroke-width="4" stroke-dasharray={s.dash} stroke-dashoffset={s.off} transform="rotate(-90 18 18)" />
					{/each}
					<text x="18" y="20.5" text-anchor="middle" font-size="8" font-weight="650" fill="var(--text)">{counts.ok}/{total}</text>
				</svg>
				<ul>
					<li><span class="d ok"></span>{plural(counts.ok, 'node')} up to date</li>
					{#if counts.updates}<li><span class="d upd"></span>{plural(counts.updates, 'node')} with updates</li>{/if}
					{#if counts.security}<li><span class="d sec"></span>{plural(counts.security, 'node')} with security fixes</li>{/if}
					{#if counts.reboot}<li><span class="d reb"></span>{plural(counts.reboot, 'node')} need a reboot</li>{/if}
					{#if counts.other}<li><span class="d oth"></span>{counts.other} not checked or offline</li>{/if}
				</ul>
			</div>
		{/if}
	</div>
</div>

<style>
	.w {
		height: 100%;
	}
	.card-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.card-title {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 0.75rem;
	}
	p.muted {
		display: flex;
		gap: 0.4rem;
		align-items: center;
		margin: 0;
	}
	.sum {
		display: flex;
		align-items: center;
		gap: 1rem;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		font-size: 0.8125rem;
	}
	li {
		display: flex;
		align-items: center;
		gap: 0.45rem;
	}
	.d {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
	}
	.d.ok {
		background: var(--good);
	}
	.d.upd {
		background: var(--accent);
	}
	.d.sec {
		background: var(--critical);
	}
	.d.reb {
		background: var(--warning);
	}
	.d.oth {
		background: var(--border);
	}
	.active {
		display: flex;
		flex-direction: column;
		gap: 0.45rem;
	}
	.row {
		display: flex;
		justify-content: space-between;
	}
	.prog {
		height: 6px;
		border-radius: 3px;
		background: var(--surface-2);
		overflow: hidden;
	}
	.prog div {
		height: 100%;
		background: var(--accent);
		transition: width 0.6s;
	}
	.prog.failed div {
		background: var(--critical);
	}
	.prog.paused div {
		background: var(--warning);
	}
</style>
