<script lang="ts">
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import { gib, plural } from './format';
	import { store } from './store.svelte';
	import type { NodeView, Options, PlanRequest, Run, VMAction } from './types';

	let {
		open = $bindable(false),
		nodes,
		all,
		onstarted
	}: { open?: boolean; nodes: NodeView[]; all: NodeView[]; onstarted?: (r: Run) => void } = $props();

	const steps = ['Order & options', 'Virtual machines', 'Review'];
	let step = $state(0);
	let order = $state<string[]>([]);
	let options = $state<Options>({ securityOnly: false, reboot: 'required', returnVMs: true, pauseBetween: false, forceOff: false });
	let choices = $state<Record<string, Record<string, { action: VMAction; target?: string }>>>({});
	let plan = $state<Run | null>(null);
	let planning = $state(false);
	let planError = $state('');
	let starting = $state(false);

	// Reset each time the wizard opens.
	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			step = 0;
			order = nodes.map((n) => n.id);
			choices = {};
			plan = null;
			planError = '';
			// Nodes with more VMs last: fewer migrations onto nodes still to do.
			order.sort((a, b) => (byId(a)?.running ?? 0) - (byId(b)?.running ?? 0));
		}
		wasOpen = open;
	});

	function byId(id: string): NodeView | undefined {
		return all.find((n) => n.id === id);
	}

	function move(i: number, d: number) {
		const j = i + d;
		if (j < 0 || j >= order.length) return;
		const o = [...order];
		[o[i], o[j]] = [o[j], o[i]];
		order = o;
	}

	function request(): PlanRequest {
		return { nodes: order, options, vms: choices };
	}

	async function replan() {
		planning = true;
		planError = '';
		try {
			plan = await store.plan(request());
		} catch (e) {
			planError = (e as Error).message;
			plan = null;
		} finally {
			planning = false;
		}
	}

	function choose(node: string, vm: string, action: VMAction, target?: string) {
		choices = { ...choices, [node]: { ...(choices[node] ?? {}), [vm]: { action, target } } };
		void replan();
	}

	async function next() {
		if (step === 0) {
			step = 1;
			await replan();
		} else if (step === 1) {
			await replan();
			step = 2;
		}
	}

	async function start() {
		starting = true;
		try {
			const r = await store.start(request());
			store.host?.toast('success', 'Maintenance started');
			open = false;
			onstarted?.(r);
		} catch (e) {
			planError = (e as Error).message;
		} finally {
			starting = false;
		}
	}

	const errors = $derived((plan?.issues ?? []).filter((i) => i.level === 'error'));
	const totals = $derived.by(() => {
		let migrate = 0,
			shutdown = 0,
			leave = 0,
			updates = 0;
		for (const n of plan?.nodes ?? []) {
			updates += options.securityOnly ? n.security : n.updates;
			for (const v of n.vms) {
				if (v.action === 'migrate') migrate++;
				else if (v.action === 'shutdown') shutdown++;
				else leave++;
			}
		}
		return { migrate, shutdown, leave, updates };
	});
	const targetsFor = (src: string) => all.filter((n) => n.id !== src && n.status === 'online' && !!n.mock === !!byId(src)?.mock);
	const nameOf = (id?: string) => (id ? (byId(id)?.name ?? id) : '');
</script>

<Dialog bind:open title="Maintain {plural(order.length, 'node')}" wide>
	<ol class="stepper">
		{#each steps as s, i (s)}
			<li class:on={i === step} class:done={i < step}>
				<span class="num">{#if i < step}<Icon name="check" size={12} />{:else}{i + 1}{/if}</span>
				{s}
			</li>
		{/each}
	</ol>

	{#if step === 0}
		<section>
			<h3>Order</h3>
			<p class="muted">Nodes are maintained one at a time, top to bottom. Their VMs move to the other nodes meanwhile.</p>
			<ul class="order">
				{#each order as id, i (id)}
					{@const n = byId(id)}
					<li>
						<span class="idx">{i + 1}</span>
						<span class="nm"><Icon name="server" size={14} /> {n?.name ?? id}</span>
						<span class="muted small">
							{plural(n?.running ?? 0, 'VM')} running
							{#if n?.updates?.checked}· {plural(n.updates.packages.length, 'update')}{/if}
							{#if n?.updates?.rebootRequired}· reboot needed{/if}
						</span>
						<span class="arrows">
							<button class="btn icon sm ghost" aria-label="Move up" disabled={i === 0} onclick={() => move(i, -1)}><Icon name="up" size={14} /></button>
							<button class="btn icon sm ghost" aria-label="Move down" disabled={i === order.length - 1} onclick={() => move(i, 1)}><Icon name="down" size={14} /></button>
						</span>
					</li>
				{/each}
			</ul>

			<h3>Options</h3>
			<div class="opts">
				<div class="opt">
					<div>
						<strong>What to install</strong>
						<p class="muted small">Security-only keeps changes small.</p>
					</div>
					<div class="seg">
						<button class:on={!options.securityOnly} onclick={() => (options.securityOnly = false)}>All updates</button>
						<button class:on={options.securityOnly} onclick={() => (options.securityOnly = true)}>Security only</button>
					</div>
				</div>
				<div class="opt">
					<div>
						<strong>Reboot</strong>
						<p class="muted small">“When needed” reboots after kernel and core library updates.</p>
					</div>
					<div class="seg">
						<button class:on={options.reboot === 'required'} onclick={() => (options.reboot = 'required')}>When needed</button>
						<button class:on={options.reboot === 'always'} onclick={() => (options.reboot = 'always')}>Always</button>
						<button class:on={options.reboot === 'never'} onclick={() => (options.reboot = 'never')}>Never</button>
					</div>
				</div>
				<label class="opt toggle">
					<div>
						<strong>Bring VMs back</strong>
						<p class="muted small">Migrate VMs back to their node once it's done.</p>
					</div>
					<input type="checkbox" class="switch" bind:checked={options.returnVMs} />
				</label>
				<label class="opt toggle">
					<div>
						<strong>Pause between nodes</strong>
						<p class="muted small">Wait for you to press Continue after each node.</p>
					</div>
					<input type="checkbox" class="switch" bind:checked={options.pauseBetween} />
				</label>
				<label class="opt toggle">
					<div>
						<strong>Force off stuck VMs</strong>
						<p class="muted small">Turn off VMs that don't shut down within 3 minutes.</p>
					</div>
					<input type="checkbox" class="switch" bind:checked={options.forceOff} />
				</label>
			</div>
		</section>
	{:else if step === 1}
		<section>
			<p class="muted">
				Running VMs are live-migrated to the node with the most free memory. Pick another node, or shut a VM down
				instead (it's started again afterwards).
			</p>
			{#if planning && !plan}
				<p class="loading"><Icon name="loader" spin /> Working out a plan…</p>
			{/if}
			{#each plan?.nodes ?? [] as n (n.node)}
				<div class="vmnode">
					<h4>
						<Icon name="server" size={14} />
						{n.name}
						<span class="muted small">{plural(n.vms.length, 'running VM')}</span>
					</h4>
					{#each n.issues ?? [] as is (is.msg)}
						<p class="issue {is.level}"><Icon name={is.level === 'error' ? 'alert' : 'info'} size={13} /> {is.msg}</p>
					{/each}
					{#if n.vms.length === 0}
						<p class="muted small">No running VMs, nothing to move.</p>
					{/if}
					{#each n.vms as v (v.name)}
						<div class="vm" class:blocked={v.action === 'migrate' && v.blocked}>
							<span class="vmname"><Icon name="vm" size={14} /> {v.name}</span>
							<span class="muted small">{gib(v.memoryBytes)} · {v.vcpus} vCPU</span>
							<select
								class="input"
								value={v.action === 'migrate' ? 'm:' + (v.target ?? '') : v.action}
								onchange={(e) => {
									const val = (e.currentTarget as HTMLSelectElement).value;
									if (val.startsWith('m:')) choose(n.node, v.name, 'migrate', val.slice(2) || undefined);
									else choose(n.node, v.name, val as VMAction);
								}}
							>
								{#each targetsFor(n.node) as t (t.id)}
									<option value={'m:' + t.id}>Migrate to {t.name}</option>
								{/each}
								<option value="shutdown">Shut down, start again after</option>
								<option value="leave">Leave it (goes down with the reboot)</option>
							</select>
							{#if v.action === 'migrate' && (v.copyStorage || v.issues?.length)}
								<span class="vmnote small" class:bad={v.blocked}>
									{#if v.copyStorage}<Icon name="download" size={12} /> copies its disks ({v.copyStorage === 'inc' ? 'incremental' : 'full'}){/if}
									{#each v.issues ?? [] as is (is)}<span>{is}</span>{/each}
								</span>
							{/if}
						</div>
					{/each}
				</div>
			{/each}
		</section>
	{:else}
		<section>
			<div class="summary">
				<div><span class="n">{order.length}</span><span class="l">{order.length === 1 ? 'node' : 'nodes'}</span></div>
				<div><span class="n">{totals.migrate}</span><span class="l">{totals.migrate === 1 ? 'migration' : 'migrations'}</span></div>
				<div><span class="n">{totals.shutdown}</span><span class="l">shut down</span></div>
				<div><span class="n">{totals.updates}</span><span class="l">{options.securityOnly ? 'security updates' : 'updates'}</span></div>
			</div>
			<ol class="flow">
				{#each plan?.nodes ?? [] as n, i (n.node)}
					{@const mig = n.vms.filter((v) => v.action === 'migrate')}
					{@const off = n.vms.filter((v) => v.action === 'shutdown')}
					<li>
						<span class="idx">{i + 1}</span>
						<div>
							<strong>{n.name}</strong>
							<div class="chain small">
								{#if mig.length}<span><Icon name="migrate" size={12} /> move {plural(mig.length, 'VM')} to {[...new Set(mig.map((v) => nameOf(v.target)))].join(', ')}</span>{/if}
								{#if off.length}<span><Icon name="power" size={12} /> shut down {plural(off.length, 'VM')}</span>{/if}
								<span><Icon name="download" size={12} /> install {(options.securityOnly ? n.security : n.updates) || 'any'} updates</span>
								{#if options.reboot === 'always' || (options.reboot === 'required' && n.rebootRequired)}
									<span><Icon name="reboot" size={12} /> reboot</span>
								{:else if options.reboot === 'required'}
									<span><Icon name="reboot" size={12} /> reboot if needed</span>
								{/if}
								{#if off.length || (mig.length && options.returnVMs)}<span><Icon name="back" size={12} /> bring VMs back</span>{/if}
							</div>
						</div>
					</li>
				{/each}
			</ol>
			{#if options.pauseBetween}
				<p class="muted small"><Icon name="pause" size={12} /> Pauses after each node for you to check.</p>
			{/if}
		</section>
	{/if}

	{#if errors.length}
		<div class="alert">
			<Icon name="alert" />
			<div>
				<strong>Can't start yet</strong>
				<ul>{#each errors as e (e.msg)}<li>{e.msg}</li>{/each}</ul>
			</div>
		</div>
	{/if}
	{#if planError}
		<div class="alert"><Icon name="alert" /> {planError}</div>
	{/if}

	{#snippet footer()}
		{#if planning}<span class="muted small"><Icon name="loader" size={12} spin /> Updating plan…</span>{/if}
		<span style="flex:1"></span>
		{#if step > 0}<button class="btn" onclick={() => step--}>Back</button>{:else}<button class="btn" onclick={() => (open = false)}>Cancel</button>{/if}
		{#if step < 2}
			<button class="btn primary" onclick={next} disabled={order.length === 0 || planning}>Next <Icon name="right" size={14} /></button>
		{:else}
			<button class="btn primary" onclick={start} disabled={starting || planning || errors.length > 0 || !plan}>
				<Icon name={starting ? 'loader' : 'play'} spin={starting} size={14} /> Start maintenance
			</button>
		{/if}
	{/snippet}
</Dialog>

<style>
	.stepper {
		display: flex;
		gap: 0.5rem;
		list-style: none;
		padding: 0;
		margin: 0 0 1.25rem;
		font-size: 0.8125rem;
		color: var(--text-muted);
		flex-wrap: wrap;
	}
	.stepper li {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		flex: 1;
		min-width: 9rem;
		padding-bottom: 0.5rem;
		border-bottom: 2px solid var(--border);
	}
	.stepper li.on {
		color: var(--text);
		font-weight: 500;
		border-color: var(--accent);
	}
	.stepper li.done {
		border-color: color-mix(in oklab, var(--accent) 45%, var(--border));
	}
	.num {
		display: inline-grid;
		place-items: center;
		width: 1.35rem;
		height: 1.35rem;
		border-radius: 50%;
		background: var(--surface-2);
		border: 1px solid var(--border);
		font-size: 0.75rem;
	}
	.on .num,
	.done .num {
		background: var(--accent);
		border-color: var(--accent);
		color: var(--accent-fg);
	}
	h3 {
		font-size: 0.875rem;
		margin: 0 0 0.35rem;
	}
	h3:not(:first-child) {
		margin-top: 1.25rem;
	}
	h4 {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin: 0 0 0.5rem;
		font-size: 0.875rem;
	}
	.muted {
		color: var(--text-muted);
	}
	p.muted {
		margin: 0 0 0.75rem;
		font-size: 0.8125rem;
	}
	.small {
		font-size: 0.75rem;
	}
	.order,
	.flow {
		list-style: none;
		padding: 0;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}
	.order li {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.5rem 0.75rem;
		background: var(--surface-2);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
	}
	.idx {
		display: inline-grid;
		place-items: center;
		width: 1.5rem;
		height: 1.5rem;
		border-radius: 50%;
		background: var(--accent-soft);
		color: var(--text);
		font-size: 0.75rem;
		font-weight: 600;
		flex-shrink: 0;
	}
	.nm {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-weight: 500;
	}
	.order .small {
		flex: 1;
	}
	.arrows {
		display: flex;
	}
	.opts {
		display: flex;
		flex-direction: column;
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
	}
	.opt {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 0.65rem 0.85rem;
		flex-wrap: wrap;
	}
	.opt + .opt {
		border-top: 1px solid var(--border);
	}
	.opt p {
		margin: 0.1rem 0 0;
	}
	.toggle {
		cursor: pointer;
	}
	.switch {
		appearance: none;
		width: 2.2rem;
		height: 1.25rem;
		border-radius: 999px;
		background: var(--surface-2);
		border: 1px solid var(--border);
		position: relative;
		cursor: pointer;
		transition: background 0.15s;
		flex-shrink: 0;
	}
	.switch::after {
		content: '';
		position: absolute;
		top: 2px;
		left: 2px;
		width: 0.85rem;
		height: 0.85rem;
		border-radius: 50%;
		background: var(--text-muted);
		transition: transform 0.15s;
	}
	.switch:checked {
		background: var(--accent);
		border-color: var(--accent);
	}
	.switch:checked::after {
		transform: translateX(0.95rem);
		background: var(--accent-fg);
	}
	.loading {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--text-muted);
	}
	.vmnode {
		padding: 0.75rem 0;
		border-top: 1px solid var(--border);
	}
	.vm {
		display: grid;
		grid-template-columns: minmax(8rem, 1fr) auto minmax(14rem, 1.4fr);
		align-items: center;
		gap: 0.4rem 0.75rem;
		padding: 0.35rem 0;
	}
	.vm.blocked select {
		border-color: var(--critical);
	}
	.vmname {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-weight: 500;
		min-width: 0;
	}
	.vmnote {
		grid-column: 1 / -1;
		display: flex;
		flex-wrap: wrap;
		gap: 0.25rem 0.75rem;
		color: var(--text-muted);
		padding-left: 1.4rem;
	}
	.vmnote.bad {
		color: var(--critical-text);
	}
	@media (max-width: 640px) {
		.vm {
			grid-template-columns: 1fr auto;
		}
		.vm select {
			grid-column: 1 / -1;
		}
	}
	.issue {
		display: flex;
		align-items: flex-start;
		gap: 0.35rem;
		font-size: 0.8125rem;
		margin: 0 0 0.4rem;
		color: var(--text-muted);
	}
	.issue.error {
		color: var(--critical-text);
	}
	.summary {
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		gap: 0.5rem;
		margin-bottom: 1rem;
	}
	.summary div {
		display: flex;
		flex-direction: column;
		align-items: center;
		padding: 0.75rem 0.5rem;
		background: var(--surface-2);
		border-radius: var(--radius-sm);
	}
	.summary .n {
		font-size: 1.5rem;
		font-weight: 650;
	}
	.summary .l {
		font-size: 0.75rem;
		color: var(--text-muted);
	}
	.flow li {
		display: flex;
		gap: 0.75rem;
		align-items: flex-start;
		padding: 0.6rem 0;
	}
	.flow li + li {
		border-top: 1px dashed var(--border);
	}
	.chain {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
		margin-top: 0.3rem;
	}
	.chain span {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.1rem 0.5rem;
		border-radius: 999px;
		background: var(--surface-2);
		border: 1px solid var(--border);
		color: var(--text-muted);
	}
	.alert {
		margin-top: 1rem;
		align-items: flex-start;
	}
	.alert ul {
		margin: 0.3rem 0 0;
		padding-left: 1.1rem;
		font-size: 0.8125rem;
	}
</style>
