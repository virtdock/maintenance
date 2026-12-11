import type { Run, RunStatus, UpdateResult } from './types';

export function gib(bytes: number): string {
	const g = bytes / 2 ** 30;
	return g >= 10 ? `${Math.round(g)} GiB` : `${g.toFixed(1)} GiB`;
}

export function ago(iso?: string): string {
	if (!iso) return 'never';
	const s = (Date.now() - new Date(iso).getTime()) / 1000;
	if (s < 0) return 'just now';
	if (s < 45) return 'just now';
	if (s < 90) return 'a minute ago';
	if (s < 3600) return `${Math.round(s / 60)} min ago`;
	if (s < 86400) return `${Math.round(s / 3600)} h ago`;
	return `${Math.round(s / 86400)} d ago`;
}

export function until(iso?: string): string {
	if (!iso) return '';
	const s = (new Date(iso).getTime() - Date.now()) / 1000;
	if (s <= 60) return 'soon';
	if (s < 3600) return `in ${Math.round(s / 60)} min`;
	return `in ${Math.round(s / 3600)} h`;
}

export function duration(from?: string, to?: string): string {
	if (!from) return '';
	const end = to ? new Date(to).getTime() : Date.now();
	let s = Math.max(0, Math.round((end - new Date(from).getTime()) / 1000));
	if (s < 60) return `${s}s`;
	const h = Math.floor(s / 3600);
	s -= h * 3600;
	const m = Math.floor(s / 60);
	s -= m * 60;
	return h ? `${h}h ${m}m` : `${m}m ${String(s).padStart(2, '0')}s`;
}

export function plural(n: number, one: string, many = one + 's'): string {
	return `${n} ${n === 1 ? one : many}`;
}

export function when(iso?: string): string {
	if (!iso) return '';
	return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
}

/** The node's state as one word, for badges and colours. */
export type Health = 'ok' | 'updates' | 'security' | 'reboot' | 'error' | 'unknown' | 'checking' | 'offline' | 'unsupported';

export function health(n: { status: string; supported: boolean; updates?: UpdateResult }): Health {
	if (n.status !== 'online') return 'offline';
	if (!n.supported) return 'unsupported';
	const u = n.updates;
	if (u?.checking) return 'checking';
	if (!u || !u.checked) return 'unknown';
	if (u.error) return 'error';
	if (u.security > 0) return 'security';
	if (u.packages.length > 0) return 'updates';
	if (u.rebootRequired) return 'reboot';
	return 'ok';
}

export const healthLabel: Record<Health, string> = {
	ok: 'Up to date',
	updates: 'Updates available',
	security: 'Security updates',
	reboot: 'Reboot needed',
	error: 'Check failed',
	unknown: 'Not checked',
	checking: 'Checking…',
	offline: 'Offline',
	unsupported: 'Not supported'
};

export const statusLabel: Record<RunStatus, string> = {
	planned: 'Planned',
	pending: 'Waiting',
	running: 'Running',
	paused: 'Paused',
	failed: 'Needs attention',
	done: 'Done',
	aborted: 'Aborted',
	skipped: 'Skipped'
};

/** Overall progress of a run, 0-100, counting steps. */
export function runProgress(r: Run): number {
	let total = 0;
	let done = 0;
	for (const n of r.nodes) {
		for (const s of n.steps) {
			total++;
			if (s.status === 'done' || s.status === 'skipped') done++;
			else if (s.status === 'running') done += (s.progress ?? 30) / 100;
		}
	}
	return total ? Math.round((done * 100) / total) : 0;
}
