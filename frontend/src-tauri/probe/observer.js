// Injected into a copy of the real SPA shell to record what the packaged
// webview actually rendered. It never talks to the network; the next probe run
// reads the record from localStorage and forwards it to the harness.

(() => {
	const errors = [];
	const csp = [];
	try {
		localStorage.setItem(
			't01.entry',
			JSON.stringify({ at: new Date().toISOString(), href: location.href })
		);
	} catch {
		// storage unavailable
	}
	window.addEventListener('error', (event) => {
		errors.push(String(event.message).slice(0, 200));
	});
	window.addEventListener('unhandledrejection', (event) => {
		errors.push(String(event.reason).slice(0, 200));
	});
	document.addEventListener('securitypolicyviolation', (event) => {
		csp.push(event.violatedDirective + ' ' + String(event.blockedURI).slice(0, 120));
	});

	function record(phase) {
		const data = {
			phase,
			at: new Date().toISOString(),
			href: location.href,
			origin: location.origin,
			readyState: document.readyState,
			title: document.title,
			text: (document.body ? document.body.innerText : '')
				.replace(/\s+/g, ' ')
				.trim()
				.slice(0, 240),
			nodes: document.querySelectorAll('*').length,
			scripts: document.scripts.length,
			stylesheets: document.styleSheets.length,
			sveltekitGlobals: Object.keys(window).filter((key) => key.startsWith('__sveltekit')).length,
			errors: errors.slice(0, 10),
			csp: csp.slice(0, 10)
		};
		try {
			const previous = JSON.parse(localStorage.getItem('t01.spaBoot') || 'null');
			const phases = previous && Array.isArray(previous.phases) ? previous.phases : [];
			phases.push(data);
			localStorage.setItem(
				't01.spaBoot',
				JSON.stringify({ latestRun: data.at, phases: phases.slice(-4) })
			);
		} catch {
			// storage unavailable; nothing else to do
		}
	}

	window.setTimeout(() => record('boot'), 2000);
	window.setTimeout(() => record('settled'), 8000);
})();
