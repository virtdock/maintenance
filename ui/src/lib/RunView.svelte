<script lang="ts">
	import Icon from './Icon.svelte';
	import { duration, gib, plural, runProgress, statusLabel, when } from './format';
	import { store } from './store.svelte';
	import type { NodeRun, Run, Step } from './types';

	let { id, onclose }: { id: string; onclose?: () => void } = $props();

	let run = $state<Run | null>(null);
	let error = $state('');
	let expanded = $state<string | null>(null);
	let logStep = $state<string | null>(null);
	let acting = $state('');
	let tick = $state(0); // re-render durations

	const admin = $derived(store.host?.can('admin') ?? false);
	const active = $derived(!!run && ['pending', 'running', 'paused', 'failed'].includes(run.status));

	$effect(() => {
		let stop = false;
		let t: ReturnType<typeof setTimeout>;
		const load = async () => {
			try {
				run = await store.getRun(id);
				error = '';
			} catch (e) {
				error = (e as Error).message;
			}
			if (!stop) t = setTimeout(load, run && ['done', 'aborted'].includes(run.status) ? 15000 : 1500);
		};
		void load();
		const clock = setInterval(() => tick++, 1000);
		return () => {
			stop = true;
			clearTimeout(t);
			clearInterval(clock);
		};
	});

	// Follow the node being worked on, unless the user opened another.
	let follow = $state(true);
	$effect(() => {
		if (!run || !follow) return;
		const cur = run.nodes.find((n) => !['done', 'skipped'].includes(n.status)) ?? run.nodes[run.nodes.length - 1];
		expanded = cur?.node ?? null;
	});

	async function act(action: string, confirmText?: string) {
		if (confirmText && !confirm(confirmText)) return;
		acting = action;
		try {
			run = await store.action(id, action);
		} catch (e) {
			store.host?.toast('error', (e as Error).message);
		} finally {
			acting = '';
		}
	}

	function stepIcon(s: Step): string {
		switch (s.status) {
			case 'done':
				return 'check';
			case 'failed':
			case 'aborted':
				return 'x';
			case 'skipped':
				return 'skip';
			case 'running':
				return 'loader';
		}
		return { drain: 'migrate', update: 'download', reboot: 'reboot', wait: 'clock', restore: 'back' }[s.kind];
	}

	function nodeIcon(n: NodeRun): string {
		return n.status === 'done' ? 'check' : n.status === 'failed' ? 'alert' : n.status === 'skipped' ? 'skip' : 'server';
	}

	const nodeName = (id?: string) =>
		(id && (run?.nodes.find((x) => x.node === id)?.name ?? store.overview?.nodes.find((x) => x.id === id)?.name)) || id || '';

	const progress = $derived(run ? runProgress(run) : 0);
	// tick is passed so durations re-render every second.
	const dur = (from: string | undefined, to: string | undefined, t: number) => (t >= 0 ? duration(from, to) : '');
	const elapsed = $derived(run ? dur(run.started ?? run.created, run.finished, tick) : '');
	const failedStep = $derived(run?.nodes.flatMap((n) => n.steps).find((s) => s.status === 'failed'));
</script>

{#if error && !run}
	<div class="alert"><Icon name="alert" /> {error}</div>
{:else if !run}
	<p class="muted"><Icon name="loader" spin /> Loading…</p>
{:else}
	<div class="run {run.status}">
		<header>
			<div class="head">
				<span class="status"><span class="pulse"></span>{statusLabel[run.status]}</span>
				<h2>Maintenance of {run.nodes.map((n) => n.name).join(', ')}</h2>
				<p class="muted small">
					Started {when(run.started ?? run.created)}{run.createdBy ? ' by ' + run.createdBy : ''} · {elapsed}
					· {run.options.securityOnly ? 'security updates only' : 'all updates'}
					· reboot {run.options.reboot === 'required' ? 'when needed' : run.options.reboot}
				</p>
			</div>
			<div class="controls">
				{#if admin && active}
					{#if run.status === 'running'}
						<button class="btn" onclick={() => act('pause')} disabled={!!acting}><Icon name="pause" size={14} /> Pause</button>
					{/if}
					{#if run.status === 'paused'}
						<button class="btn primary" onclick={() => act('continue')} disabled={!!acting}><Icon name="play" size={14} /> Continue</button>
						<button class="btn" onclick={() => act('skip-node', 'Skip the rest of this node and go on with the next one?')} disabled={!!acting}>
							<Icon name="skip" size={14} /> Skip node
						</button>
					{/if}
					{#if run.status === 'failed'}
						<button class="btn primary" onclick={() => act('retry')} disabled={!!acting}><Icon name="refresh" size={14} /> Retry</button>
						<button class="btn" onclick={() => act('skip', 'Skip the failed step and carry on? Only do this if you fixed it by hand.')} disabled={!!acting}>
							<Icon name="skip" size={14} /> Skip step
						</button>
					{/if}
					<button class="btn danger" onclick={() => act('abort', 'Abort the run? VMs stay where they are now; nothing is rolled back.')} disabled={!!acting}>
						<Icon name="stop" size={14} /> Abort
					</button>
				{/if}
				{#if onclose}<button class="btn ghost" onclick={onclose}>Close</button>{/if}
			</div>
		</header>

		<div class="progress" role="progressbar" aria-valuenow={progress} aria-valuemin={0} aria-valuemax={100}>
			<div style="width:{progress}%"></div>
		</div>

		{#if run.note}<div class="alert info"><Icon name="info" /> {run.note}</div>{/if}
		{#if run.status === 'failed' && failedStep}
			<div class="alert">
				<Icon name="alert" />
				<div>
					<strong>{failedStep.title} failed</strong>
					<div class="small">{failedStep.error}</div>
					{#if admin}<div class="small muted">Fix the cause and press Retry, or skip the step if you handled it yourself.</div>{/if}
				</div>
			</div>
		{/if}

		<div class="cols">
			<div class="lanes">
				{#each run.nodes as n, ni (n.node)}
					{@const open = expanded === n.node}
					<section class="lane {n.status}" class:open>
						<button
							class="lanehead"
							onclick={() => {
								follow = false;
								expanded = open ? null : n.node;
							}}
							aria-expanded={open}
						>
							<span class="nodeicon"><Icon name={nodeIcon(n)} size={15} /></span>
							<span class="nname">{ni + 1}. {n.name}</span>
							<span class="steps">
								{#each n.steps as s (s.kind)}
									<span class="st {s.status}" title="{s.title}: {statusLabel[s.status]}{s.detail ? ' — ' + s.detail : ''}">
										<Icon name={stepIcon(s)} size={12} spin={s.status === 'running'} />
									</span>
								{/each}
							</span>
							<span class="muted small nstat">{statusLabel[n.status]}</span>
							<Icon name={open ? 'up' : 'down'} size={14} />
						</button>

						{#if open}
							<div class="lanebody">
								<ol class="timeline">
									{#each n.steps as s (s.kind)}
										<li class={s.status}>
											<span class="ticon"><Icon name={stepIcon(s)} size={13} spin={s.status === 'running'} /></span>
											<div class="tbody">
												<div class="trow">
													<strong>{s.title}</strong>
													{#if s.started && s.status !== 'pending'}<span class="muted small">{dur(s.started, s.finished, tick)}</span>{/if}
													{#if s.log?.length}
														<button class="btn ghost sm" onclick={() => (logStep = logStep === n.node + s.kind ? null : n.node + s.kind)}>
															<Icon name="list" size={12} /> {logStep === n.node + s.kind ? 'Hide' : 'Log'}
														</button>
													{/if}
												</div>
												{#if s.detail || s.error}<div class="small" class:errtext={!!s.error}>{s.error || s.detail}</div>{/if}
												{#if s.status === 'running' && s.progress}
													<div class="mini"><div style="width:{s.progress}%"></div></div>
												{/if}
												{#if s.kind === 'drain' && n.vms.length}
													<div class="vms">
														{#each n.vms as v (v.name)}
															<div class="vm {v.status ?? 'pending'}" title={v.detail}>
																<span class="vn"><Icon name="vm" size={12} /> {v.name}</span>
																<span class="muted">{gib(v.memoryBytes)}</span>
																<span class="va">
																	{#if v.action === 'migrate'}<Icon name={v.returned ? 'back' : 'migrate'} size={11} />
																		{v.status === 'running' && v.detail ? v.detail : v.returned ? 'Back from ' + nodeName(v.movedTo) : v.movedTo ? 'On ' + nodeName(v.movedTo) : v.detail || 'To ' + nodeName(v.target)}
																	{:else if v.action === 'shutdown'}<Icon name="power" size={11} /> {v.detail || 'shut down'}
																	{:else}left in place{/if}
																																	</span>
																{#if v.status === 'running' && v.progress}<div class="mini"><div style="width:{v.progress}%"></div></div>{/if}
															</div>
														{/each}
													</div>
												{/if}
												{#if logStep === n.node + s.kind}
													<pre class="log">{s.log?.join('\n')}</pre>
												{/if}
											</div>
										</li>
									{/each}
								</ol>
								{#if n.kernel || n.newKernel}
									<p class="muted small kern">
										Kernel <span class="mono">{n.kernel}</span>
										{#if n.newKernel && n.newKernel !== n.kernel}<Icon name="migrate" size={11} /> <span class="mono">{n.newKernel}</span>{/if}
									</p>
								{/if}
							</div>
						{/if}
					</section>
				{/each}
			</div>

			<aside class="events">
				<h3><Icon name="history" size={14} /> Activity</h3>
				<ol>
					{#each [...run.events].reverse().slice(0, 60) as e, i (e.time + i)}
						<li class={e.level}>
							<span class="edot"></span>
							<div>
								<div>{e.msg}</div>
								<div class="muted small">
									{new Date(e.time).toLocaleTimeString()}{e.node ? ' · ' + nodeName(e.node) : ''}
								</div>
							</div>
						</li>
					{/each}
				</ol>
			</aside>
		</div>
	</div>
{/if}

<style>
	.run {
		--c: var(--accent);
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	.run.done {
		--c: var(--good);
	}
	.run.failed,
	.run.aborted {
		--c: var(--critical);
	}
	.run.paused {
		--c: var(--warning);
	}
	header {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h2 {
		margin: 0.3rem 0 0.2rem;
		font-size: 1.125rem;
	}
	h3 {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.8125rem;
		margin: 0 0 0.75rem;
	}
	.status {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		font-size: 0.75rem;
		font-weight: 600;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--c);
	}
	.pulse {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
		background: var(--c);
	}
	.run.running .pulse {
		animation: pulse 1.6s ease-out infinite;
	}
	@keyframes pulse {
		0% {
			box-shadow: 0 0 0 0 color-mix(in oklab, var(--c) 60%, transparent);
		}
		100% {
			box-shadow: 0 0 0 8px transparent;
		}
	}
	.controls {
		display: flex;
		gap: 0.4rem;
		flex-wrap: wrap;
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
	.progress {
		height: 6px;
		border-radius: 3px;
		background: var(--surface-2);
		overflow: hidden;
	}
	.progress div {
		height: 100%;
		background: var(--c);
		transition: width 0.6s ease;
	}
	.alert div {
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
	}
	.cols {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 18rem;
		gap: 1rem;
		align-items: start;
	}
	@media (max-width: 900px) {
		.cols {
			grid-template-columns: 1fr;
		}
	}
	.lanes {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}
	.lane {
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
		overflow: hidden;
	}
	.lane.running,
	.lane.failed {
		border-color: color-mix(in oklab, var(--c) 55%, var(--border));
	}
	.lanehead {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		width: 100%;
		padding: 0.7rem 0.9rem;
		background: none;
		border: 0;
		color: inherit;
		font: inherit;
		cursor: pointer;
		text-align: left;
	}
	.lanehead:hover {
		background: var(--hover);
	}
	.nodeicon {
		display: inline-grid;
		place-items: center;
		width: 1.75rem;
		height: 1.75rem;
		border-radius: 50%;
		background: var(--surface-2);
		color: var(--text-muted);
		flex-shrink: 0;
	}
	.lane.done .nodeicon {
		background: color-mix(in oklab, var(--good) 18%, transparent);
		color: var(--good-text);
	}
	.lane.running .nodeicon {
		background: var(--accent-soft);
		color: var(--accent);
	}
	.lane.failed .nodeicon {
		background: color-mix(in oklab, var(--critical) 15%, transparent);
		color: var(--critical-text);
	}
	.nname {
		font-weight: 600;
		min-width: 6rem;
	}
	.steps {
		display: flex;
		align-items: center;
		flex: 1;
		gap: 0;
	}
	.st {
		position: relative;
		display: inline-grid;
		place-items: center;
		width: 1.5rem;
		height: 1.5rem;
		border-radius: 50%;
		border: 1.5px solid var(--border);
		color: var(--text-muted);
		background: var(--surface);
		z-index: 1;
	}
	.st + .st {
		margin-left: 1.25rem;
	}
	.st + .st::before {
		content: '';
		position: absolute;
		right: 100%;
		width: 1.25rem;
		height: 1.5px;
		background: var(--border);
		top: 50%;
	}
	.st.done {
		border-color: var(--good);
		background: var(--good);
		color: #fff;
	}
	.st.done + .st::before {
		background: var(--good);
	}
	.st.running {
		border-color: var(--accent);
		color: var(--accent);
		box-shadow: 0 0 0 3px var(--accent-soft);
	}
	.st.failed,
	.st.aborted {
		border-color: var(--critical);
		background: var(--critical);
		color: #fff;
	}
	.st.skipped {
		border-style: dashed;
		opacity: 0.7;
	}
	@media (max-width: 560px) {
		.st + .st {
			margin-left: 0.5rem;
		}
		.st + .st::before {
			width: 0.5rem;
		}
		.nstat {
			display: none;
		}
	}
	.lanebody {
		padding: 0.25rem 0.9rem 0.9rem 3.4rem;
	}
	.timeline {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.timeline li {
		position: relative;
		display: flex;
		gap: 0.75rem;
		padding-bottom: 0.85rem;
	}
	.timeline li:not(:last-child)::before {
		content: '';
		position: absolute;
		left: 0.7rem;
		top: 1.55rem;
		bottom: 0.1rem;
		width: 1.5px;
		background: var(--border);
	}
	.ticon {
		display: inline-grid;
		place-items: center;
		width: 1.4rem;
		height: 1.4rem;
		border-radius: 50%;
		background: var(--surface-2);
		color: var(--text-muted);
		flex-shrink: 0;
	}
	.timeline li.done .ticon {
		background: color-mix(in oklab, var(--good) 18%, transparent);
		color: var(--good-text);
	}
	.timeline li.running .ticon {
		background: var(--accent-soft);
		color: var(--accent);
	}
	.timeline li.failed .ticon {
		background: color-mix(in oklab, var(--critical) 15%, transparent);
		color: var(--critical-text);
	}
	.timeline li.pending strong,
	.timeline li.skipped strong {
		color: var(--text-muted);
		font-weight: 500;
	}
	.tbody {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}
	.trow {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		min-height: 1.4rem;
	}
	.trow strong {
		font-size: 0.875rem;
	}
	.errtext {
		color: var(--critical-text);
	}
	.mini {
		height: 3px;
		border-radius: 2px;
		background: var(--surface-2);
		overflow: hidden;
		max-width: 20rem;
	}
	.mini div {
		height: 100%;
		background: var(--accent);
		transition: width 0.5s;
	}
	.vms {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr));
		gap: 0.4rem;
		margin-top: 0.2rem;
	}
	.vm {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.2rem 0.5rem;
		padding: 0.4rem 0.55rem;
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		font-size: 0.75rem;
		background: var(--surface-2);
	}
	.vm.running {
		border-color: var(--accent);
	}
	.vm.done {
		border-color: color-mix(in oklab, var(--good) 50%, var(--border));
	}
	.vm.failed {
		border-color: var(--critical);
	}
	.vm .mini {
		flex-basis: 100%;
	}
	.vn {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		font-weight: 600;
	}
	.va {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		flex-basis: 100%;
		color: var(--text-muted);
	}
	.log {
		margin: 0.2rem 0 0;
		max-height: 16rem;
		overflow: auto;
		padding: 0.6rem 0.75rem;
		background: var(--bg);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		font-family: var(--mono);
		font-size: 0.6875rem;
		line-height: 1.5;
		white-space: pre-wrap;
		word-break: break-all;
	}
	.kern {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		margin: 0;
	}
	.events {
		padding: 0.9rem;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
		max-height: 34rem;
		overflow-y: auto;
	}
	.events ol {
		list-style: none;
		padding: 0;
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
		font-size: 0.8125rem;
	}
	.events li {
		display: flex;
		gap: 0.55rem;
		align-items: flex-start;
	}
	.edot {
		width: 0.5rem;
		height: 0.5rem;
		border-radius: 50%;
		background: var(--text-muted);
		margin-top: 0.35rem;
		flex-shrink: 0;
	}
	.events li.ok .edot {
		background: var(--good);
	}
	.events li.warn .edot {
		background: var(--warning);
	}
	.events li.error .edot {
		background: var(--critical);
	}
	.events li.info .edot {
		background: var(--accent);
	}
</style>
