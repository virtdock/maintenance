// Mirrors the plugin backend's JSON (internal/server, internal/rollout,
// internal/updates) and the bits of virtdock's host API the UI uses.

export type Role = 'viewer' | 'operator' | 'admin';

export interface NodeSummary {
	id: string;
	name: string;
	status: string;
}

export interface Http {
	get<T = unknown>(path: string): Promise<T>;
	post<T = unknown>(path: string, body?: unknown): Promise<T>;
}

export interface Host {
	version: number;
	plugin: { id: string; name: string; version: string };
	can(role: Role): boolean;
	backend: Http;
	navigate(href: string): void;
	toast(kind: 'info' | 'success' | 'error' | 'warning', message: string): void;
}

export interface Package {
	name: string;
	from?: string;
	to: string;
	repo?: string;
	security?: boolean;
}

export interface UpdateResult {
	node: string;
	os?: string;
	manager?: string;
	kernel?: string;
	packages: Package[];
	security: number;
	rebootRequired: boolean;
	rebootReason?: string;
	canApply: boolean;
	canReboot: boolean;
	hint?: string;
	stale?: boolean;
	simulated?: boolean;
	checked?: string;
	error?: string;
	checking?: boolean;
}

export interface NodeView {
	id: string;
	name: string;
	status: string;
	mock?: boolean;
	supported: boolean;
	uptime?: number;
	memTotal: number;
	memAssigned: number;
	running: number;
	vms: number;
	updates?: UpdateResult;
	busy?: boolean;
}

export type RunStatus = 'planned' | 'pending' | 'running' | 'paused' | 'failed' | 'done' | 'aborted' | 'skipped';

export interface Options {
	securityOnly: boolean;
	reboot: 'required' | 'always' | 'never';
	returnVMs: boolean;
	pauseBetween: boolean;
	forceOff: boolean;
	shutdownTimeout?: number;
	bootTimeout?: number;
}

export interface Step {
	kind: 'drain' | 'update' | 'reboot' | 'wait' | 'restore';
	title: string;
	status: RunStatus;
	detail?: string;
	error?: string;
	started?: string;
	finished?: string;
	log?: string[];
	progress?: number;
}

export type VMAction = 'migrate' | 'shutdown' | 'leave';

export interface VMPlan {
	name: string;
	state: string;
	memoryBytes: number;
	vcpus: number;
	action: VMAction;
	target?: string;
	copyStorage?: string;
	issues?: string[];
	blocked?: boolean;
	status?: RunStatus;
	detail?: string;
	movedTo?: string;
	stopped?: boolean;
	returned?: boolean;
	progress?: number;
}

export interface Issue {
	level: 'error' | 'warn' | 'info';
	msg: string;
}

export interface NodeRun {
	node: string;
	name: string;
	mock?: boolean;
	status: RunStatus;
	updates: number;
	security: number;
	rebootRequired: boolean;
	kernel?: string;
	newKernel?: string;
	rebooted?: boolean;
	vms: VMPlan[];
	steps: Step[];
	issues?: Issue[];
	started?: string;
	finished?: string;
}

export interface RunEvent {
	time: string;
	level: 'info' | 'ok' | 'warn' | 'error';
	node?: string;
	msg: string;
}

export interface Run {
	id: string;
	status: RunStatus;
	options: Options;
	nodes: NodeRun[];
	created: string;
	createdBy?: string;
	started?: string;
	finished?: string;
	error?: string;
	note?: string;
	events: RunEvent[];
	issues?: Issue[];
}

export interface Overview {
	nodes: NodeView[];
	active?: Run;
	recent: Run[];
	lastCheck?: string;
	nextCheck?: string;
	checking?: boolean;
}

export interface PlanRequest {
	nodes: string[];
	options: Options;
	vms?: Record<string, Record<string, { action: VMAction; target?: string }>>;
}
