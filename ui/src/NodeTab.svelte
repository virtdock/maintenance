<script lang="ts">
	import Icon from './lib/Icon.svelte';
	import PackageList from './lib/PackageList.svelte';
	import { ago, health, healthLabel, plural } from './lib/format';
	import { store } from './lib/store.svelte';

	let { nodeId, page }: { nodeId: string; page: string } = $props();

	let checking = $state(false);
	const n = $derived(store.overview?.nodes.find((x) => x.id === nodeId));
	const u = $derived(n?.updates);
	const h = $derived(n ? health(n) : 'unknown');
	const admin = $derived(store.host?.can('admin') ?? false);

	async function check() {
		checking = true;
		try {
			await store.check([nodeId]);
		} catch (e) {
			store.host?.toast('error', (e as Error).message);
		} finally {
			checking = false;
		}
	}
</script>

{#if !n}
	<p class="muted"><Icon name="loader" spin /> Loading…</p>
{:else}
	<div class="tab">
		<div class="card">
			<div class="card-body head {h}">
				<span class="ic">
					<Icon name={h === 'ok' ? 'check' : h === 'security' ? 'shield-alert' : h === 'reboot' ? 'reboot' : h === 'error' ? 'alert' : 'package'} size={22} />
				</span>
				<div class="what">
					<strong>{n.busy ? 'In maintenance' : healthLabel[h]}</strong>
					<span class="muted">
						{#if u?.checked && !u.error}
							{plural(u.packages.length, 'update')}{u.security ? `, ${u.security} for security` : ''}{u.rebootRequired ? ' · reboot needed' : ''}
							· checked {ago(u.checked)}
						{:else if u?.error}{u.error}
						{:else if !n.supported}Needs an SSH or local node
						{:else}Not checked yet{/if}
					</span>
					{#if u?.os || u?.kernel}<span class="muted small">{u.os} · kernel <span class="mono">{u.kernel}</span>{u.manager ? ' · ' + u.manager : ''}</span>{/if}
				</div>
				<div class="btns">
					{#if admin && n.supported && n.status === 'online'}
						<button class="btn" onclick={check} disabled={checking || u?.checking || n.busy}>
							<Icon name="refresh" size={14} spin={checking || u?.checking} /> Check now
						</button>
						<button class="btn primary" disabled={n.busy || !!store.overview?.active} onclick={() => store.host?.navigate(`${page}?nodes=${encodeURIComponent(nodeId)}`)}>
							<Icon name="wrench" size={14} /> Maintain this node
						</button>
					{/if}
				</div>
			</div>
		</div>

		{#if u?.rebootRequired}
			<div class="alert warn"><Icon name="reboot" /> <div><strong>Reboot needed.</strong> {u.rebootReason ?? ''}</div></div>
		{/if}
		{#if u?.hint && !u.simulated}
			<div class="alert info">
				<Icon name="info" />
				<div>
					<strong>{u.canApply ? 'Rebooting needs sudo' : 'Installing updates needs sudo'}</strong>
					<pre>{u.hint}</pre>
				</div>
			</div>
		{/if}

		{#if u?.checked && !u.error}
			<div class="card">
				<div class="card-header"><span class="card-title">Pending updates</span></div>
				<div class="card-body"><PackageList packages={u.packages} /></div>
			</div>
		{/if}
	</div>
{/if}

<style>
	.tab {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 0.75rem;
	}
	.mono {
		font-family: var(--mono);
	}
	.head {
		--c: var(--accent);
		display: flex;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.head.ok {
		--c: var(--good);
	}
	.head.security,
	.head.error {
		--c: var(--critical);
	}
	.head.reboot {
		--c: var(--warning);
	}
	.ic {
		display: grid;
		place-items: center;
		width: 3rem;
		height: 3rem;
		border-radius: 12px;
		color: var(--c);
		background: color-mix(in oklab, var(--c) 14%, transparent);
	}
	.what {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		flex: 1;
		min-width: 12rem;
		font-size: 0.875rem;
	}
	.what strong {
		font-size: 1rem;
	}
	.btns {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	pre {
		white-space: pre-wrap;
		font-size: 0.75rem;
		margin: 0.35rem 0 0;
	}
</style>
