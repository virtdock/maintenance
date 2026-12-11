<script lang="ts">
	// A few line icons (24px grid, stroke), matching virtdock's look.
	const paths: Record<string, string> = {
		check: 'M20 6 9 17l-5-5',
		x: 'M18 6 6 18M6 6l12 12',
		shield: 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z',
		'shield-alert': 'M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10zM12 8v4M12 16h.01',
		download: 'M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3',
		refresh: 'M21 12a9 9 0 1 1-2.64-6.36M21 3v6h-6',
		reboot: 'M3 12a9 9 0 1 0 3-6.7L3 8M3 3v5h5',
		power: 'M12 2v10M18.4 6.6a9 9 0 1 1-12.77 0',
		migrate: 'M5 12h14M13 6l6 6-6 6',
		back: 'M19 12H5M11 18l-6-6 6-6',
		server: 'M4 3h16v6H4zM4 15h16v6H4zM8 6h.01M8 18h.01',
		vm: 'M3 4h18v12H3zM8 20h8M12 16v4',
		clock: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM12 6v6l4 2',
		alert: 'M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0zM12 9v4M12 17h.01',
		info: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM12 16v-4M12 8h.01',
		play: 'M6 4l14 8-14 8z',
		pause: 'M6 4h4v16H6zM14 4h4v16h-4z',
		stop: 'M5 5h14v14H5z',
		skip: 'M5 4l10 8-10 8zM19 5v14',
		up: 'm18 15-6-6-6 6',
		down: 'm6 9 6 6 6-6',
		right: 'm9 18 6-6-6-6',
		list: 'M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01',
		package: 'M16.5 9.4 7.5 4.2M21 16V8a2 2 0 0 0-1-1.7l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.7l7 4a2 2 0 0 0 2 0l7-4a2 2 0 0 0 1-1.7zM3.3 7 12 12l8.7-5M12 22V12',
		wrench: 'M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.8-3.8a6 6 0 0 1-7.9 7.9l-6.9 6.9a2.1 2.1 0 0 1-3-3l6.9-6.9a6 6 0 0 1 7.9-7.9z',
		history: 'M3 12a9 9 0 1 0 3-6.7L3 8M3 3v5h5M12 7v5l4 2',
		loader: 'M12 2v4M12 18v4M4.9 4.9l2.9 2.9M16.2 16.2l2.9 2.9M2 12h4M18 12h4M4.9 19.1l2.9-2.9M16.2 7.8l2.9-2.9',
		external: 'M15 3h6v6M10 14 21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6'
	};
	let { name, size = 16, spin = false }: { name: string; size?: number; spin?: boolean } = $props();
</script>

<svg
	width={size}
	height={size}
	viewBox="0 0 24 24"
	fill="none"
	stroke="currentColor"
	stroke-width="2"
	stroke-linecap="round"
	stroke-linejoin="round"
	aria-hidden="true"
	class:spin
	style="flex-shrink:0"
>
	<path d={paths[name] ?? paths.info} />
</svg>
