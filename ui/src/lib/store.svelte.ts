import type { Host, Overview, PlanRequest, Run } from './types';

/**
 * Shared state for every mounted view (page, node tab, widget): one poller,
 * faster while something is happening.
 */
class Store {
	host: Host | null = null;
	overview = $state<Overview | null>(null);
	error = $state('');
	loading = $state(false);

	#users = 0;
	#timer: ReturnType<typeof setTimeout> | undefined;

	get busy(): boolean {
		const o = this.overview;
		if (!o) return false;
		return !!o.checking || !!o.active || o.nodes.some((n) => n.updates?.checking);
	}

	attach(host: Host): () => void {
		this.host = host;
		this.#users++;
		if (this.#users === 1) void this.refresh();
		return () => {
			this.#users--;
			if (this.#users === 0) clearTimeout(this.#timer);
		};
	}

	async refresh(): Promise<void> {
		if (!this.host) return;
		clearTimeout(this.#timer);
		this.loading = true;
		try {
			this.overview = await this.host.backend.get<Overview>('/overview');
			this.error = '';
		} catch (e) {
			this.error = (e as Error).message;
		} finally {
			this.loading = false;
		}
		if (this.#users > 0) {
			const ms = this.busy ? 1500 : document.hidden ? 60000 : 20000;
			this.#timer = setTimeout(() => void this.refresh(), ms);
		}
	}

	async check(nodes: string[] = []): Promise<void> {
		await this.host!.backend.post('/check', { nodes });
		await this.refresh();
	}

	plan(req: PlanRequest): Promise<Run> {
		return this.host!.backend.post<Run>('/plan', req);
	}

	async start(req: PlanRequest): Promise<Run> {
		const r = await this.host!.backend.post<Run>('/runs', req);
		await this.refresh();
		return r;
	}

	async action(id: string, action: string): Promise<Run> {
		const r = await this.host!.backend.post<Run>(`/runs/${encodeURIComponent(id)}/${action}`);
		await this.refresh();
		return r;
	}

	getRun(id: string): Promise<Run> {
		return this.host!.backend.get<Run>(`/runs/${encodeURIComponent(id)}`);
	}
}

export const store = new Store();
