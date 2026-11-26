// Transport probe for the packaged desktop shell.
//
// Runs inside the installed app's webview, against a disposable HTTPS instance
// on loopback. Reports only statuses, sizes and error names: never response
// bodies or credentials.

const ORIGIN = 'https://127.0.0.1:8791';
const PROBE_USER = 'probe';
const PROBE_PASSWORD = 'probe-password-t01';
const REPORT_TIMEOUT_MS = 20000;

const report = {
	at: new Date().toISOString(),
	phase: 'unknown',
	env: {},
	persistence: {},
	routes: [],
	webviewFetch: {},
	webviewEventSource: {},
	native: {},
	cache: {},
	cspViolations: [],
	errors: []
};

const output = document.getElementById('output');

function show() {
	output.textContent = JSON.stringify(report, null, 2);
}

function truncate(value, limit = 300) {
	return typeof value === 'string' ? value.slice(0, limit) : value;
}

function errorInfo(error) {
	return {
		name: error && error.name ? String(error.name) : 'unknown',
		message: truncate(error && error.message ? String(error.message) : String(error))
	};
}

window.addEventListener('securitypolicyviolation', (event) => {
	report.cspViolations.push({
		directive: event.violatedDirective,
		blocked: truncate(event.blockedURI),
		effective: event.effectiveDirective
	});
});
window.addEventListener('error', (event) => {
	report.errors.push({ kind: 'error', message: truncate(String(event.message)) });
});
window.addEventListener('unhandledrejection', (event) => {
	report.errors.push({ kind: 'rejection', message: truncate(String(event.reason)) });
});

const invoke =
	window.__TAURI__ && window.__TAURI__.core
		? window.__TAURI__.core.invoke
		: (command, args) => window.__TAURI_INTERNALS__.invoke(command, args);

async function request(method, path, { headers = {}, body = null } = {}) {
	return invoke('desktop_request', { request: { method, path, headers, body } });
}

function parseJson(body) {
	try {
		return JSON.parse(body);
	} catch {
		return null;
	}
}

function withTimeout(promise, ms, label) {
	return Promise.race([
		promise,
		new Promise((_, reject) =>
			setTimeout(() => reject(new Error('timeout: ' + label)), ms)
		)
	]);
}

function describeEnvironment() {
	report.env = {
		origin: location.origin,
		href: location.href,
		userAgent: navigator.userAgent,
		secureContext: window.isSecureContext,
		subtleCrypto: typeof (window.crypto && window.crypto.subtle),
		indexedDb: typeof window.indexedDB,
		localStorage: typeof window.localStorage,
		serviceWorker: 'serviceWorker' in navigator,
		online: navigator.onLine,
		hardwareConcurrency: navigator.hardwareConcurrency,
		renderer: (() => {
			const canvas = document.createElement('canvas');
			const gl = canvas.getContext('webgl');
			if (!gl) return 'none';
			const info = gl.getExtension('WEBGL_debug_renderer_info');
			return info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : 'masked';
		})()
	};
}

function openDatabase() {
	return new Promise((resolve, reject) => {
		const open = indexedDB.open('t01-probe', 1);
		open.onupgradeneeded = () => {
			open.result.createObjectStore('kv');
		};
		open.onsuccess = () => resolve(open.result);
		open.onerror = () => reject(open.error);
	});
}

async function idbGet(db, key) {
	return new Promise((resolve, reject) => {
		const transaction = db.transaction('kv', 'readonly');
		const get = transaction.objectStore('kv').get(key);
		get.onsuccess = () => resolve(get.result ?? null);
		get.onerror = () => reject(get.error);
	});
}

async function idbSet(db, key, value) {
	return new Promise((resolve, reject) => {
		const transaction = db.transaction('kv', 'readwrite');
		transaction.objectStore('kv').put(value, key);
		transaction.oncomplete = () => resolve();
		transaction.onerror = () => reject(transaction.error);
	});
}

async function probePersistence() {
	const previousRuns = Number(localStorage.getItem('t01.runs') || '0');
	localStorage.setItem('t01.runs', String(previousRuns + 1));
	localStorage.setItem('t01.lastSeen', new Date().toISOString());

	const db = await openDatabase();
	const previousHeartbeat = await idbGet(db, 'heartbeat');
	const heartbeat = {
		run: previousRuns + 1,
		at: new Date().toISOString(),
		origin: location.origin
	};
	await idbSet(db, 'heartbeat', heartbeat);
	const storedHeartbeat = await idbGet(db, 'heartbeat');
	const cachedConfig = await idbGet(db, 'cache:/api/v1/config');

	let persisted = 'unknown';
	let quota = null;
	try {
		persisted = await navigator.storage.persist();
		const estimate = await navigator.storage.estimate();
		quota = { usage: estimate.usage ?? null, quota: estimate.quota ?? null };
	} catch (error) {
		persisted = errorInfo(error).name;
	}

	report.spaBoot = (() => {
		try {
			return JSON.parse(localStorage.getItem('t01.spaBoot') || 'null');
		} catch {
			return null;
		}
	})();
	report.spaEntry = (() => {
		try {
			return JSON.parse(localStorage.getItem('t01.entry') || 'null');
		} catch {
			return null;
		}
	})();

	report.persistence = {
		run: previousRuns + 1,
		localStorageRunsBefore: previousRuns,
		localStorageRunsAfter: Number(localStorage.getItem('t01.runs')),
		idbBefore: previousHeartbeat,
		idbAfter: storedHeartbeat,
		idbRoundTrip: storedHeartbeat && storedHeartbeat.run === heartbeat.run,
		storagePersisted: persisted,
		quota
	};
	report.cache.storedConfig = cachedConfig
		? {
				storedAt: cachedConfig.storedAt,
				status: cachedConfig.status,
				bodyLength: cachedConfig.bodyLength,
				etag: Boolean(cachedConfig.etag)
			}
		: null;
}

async function probeRoutes() {
	const paths = [
		'/',
		'/today',
		'/inbox',
		'/settings',
		'/project/42',
		'/task/42',
		'/manifest.webmanifest',
		'/api/config',
		'/api/v1/config'
	];
	for (const path of paths) {
		const entry = { path };
		try {
			const response = await withTimeout(fetch(path), 5000, 'route ' + path);
			const body = await response.text();
			entry.status = response.status;
			entry.contentType = response.headers.get('content-type');
			entry.bodyLength = body.length;
			entry.html = /^\s*<!doctype html>/i.test(body);
			entry.start = truncate(body.trim().slice(0, 60), 60);
		} catch (error) {
			entry.error = errorInfo(error);
		}
		report.routes.push(entry);
	}
}

async function probeWebviewNetwork() {
	try {
		const response = await withTimeout(fetch(ORIGIN + '/api/config'), 5000, 'webview GET');
		report.webviewFetch.get = { ok: response.ok, status: response.status };
	} catch (error) {
		report.webviewFetch.get = { error: errorInfo(error) };
	}

	try {
		const response = await withTimeout(
			fetch(ORIGIN + '/__probe/health', {
				method: 'POST',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify({ probe: true })
			}),
			5000,
			'webview preflight'
		);
		report.webviewFetch.preflight = { ok: response.ok, status: response.status };
	} catch (error) {
		report.webviewFetch.preflight = { error: errorInfo(error) };
	}

	report.webviewEventSource = await new Promise((resolve) => {
		const result = { events: [], errors: 0, closed: false };
		let source;
		const finish = () => {
			try {
				if (source) source.close();
			} catch {
				// ignore
			}
			resolve(result);
		};
		try {
			source = new EventSource(ORIGIN + '/api/v1/events?ticket=probe-invalid');
			source.onerror = () => {
				result.errors += 1;
				finish();
			};
			source.onopen = () => {
				result.opened = true;
			};
			setTimeout(finish, 3000);
		} catch (error) {
			result.error = errorInfo(error);
			finish();
		}
	});
}

async function probeNativeTransport() {
	const native = report.native;
	try {
		native.origin = await invoke('desktop_set_api_origin', { origin: ORIGIN });
	} catch (error) {
		native.configureError = errorInfo(error);
		return false;
	}

	let publicConfig;
	try {
		publicConfig = await request('GET', '/api/config', {
			headers: { accept: 'application/json' }
		});
		native.publicConfig = {
			status: publicConfig.status,
			contentType: publicConfig.headers['content-type'] || null,
			bodyLength: publicConfig.body.length
		};
		if (publicConfig.status < 200 || publicConfig.status >= 300) {
			native.unreachable = true;
			return false;
		}
	} catch (error) {
		native.publicConfig = { error: errorInfo(error) };
		return false;
	}

	native.guards = {};
	const guard = async (label, action) => {
		try {
			await action();
			native.guards[label] = 'allowed';
		} catch (error) {
			native.guards[label] = errorInfo(error).message;
		}
	};
	await guard('plain http origin', () =>
		invoke('desktop_set_api_origin', { origin: 'http://127.0.0.1:8791' })
	);
	await guard('origin with path', () =>
		invoke('desktop_set_api_origin', { origin: 'https://127.0.0.1:8791/foo' })
	);
	await guard('absolute foreign path', () => request('GET', 'https://example.com/'));
	await guard('protocol relative path', () => request('GET', '//example.com/'));
	await guard('cookie header', () =>
		request('GET', '/api/config', { headers: { cookie: 'probe=1' } })
	);
	await guard('trace method', () => request('TRACE', '/api/config'));

	let config = null;
	try {
		config = await request('GET', '/api/v1/config', {
			headers: { accept: 'application/json' }
		});
		native.unauthenticatedConfig = {
			status: config.status,
			code: (parseJson(config.body) || {}).error?.code ?? null
		};
	} catch (error) {
		native.unauthenticatedConfig = { error: errorInfo(error) };
	}

	let session = null;
	try {
		session = await request('POST', '/auth/setup', {
			headers: { accept: 'application/json', 'content-type': 'application/json' },
			body: JSON.stringify({
				username: PROBE_USER,
				password: PROBE_PASSWORD,
				clientKind: 'web'
			})
		});
	} catch (error) {
		native.setup = { error: errorInfo(error) };
	}
	if (!session || session.status !== 200) {
		try {
			session = await request('POST', '/auth/login', {
				headers: { accept: 'application/json', 'content-type': 'application/json' },
				body: JSON.stringify({
					username: PROBE_USER,
					password: PROBE_PASSWORD,
					clientKind: 'web'
				})
			});
		} catch (error) {
			native.login = { error: errorInfo(error) };
			return true;
		}
	}

	const auth = session ? parseJson(session.body) : null;
	native.session = {
		status: session ? session.status : null,
		hasAccess: Boolean(auth && auth.access),
		hasRefresh: Boolean(auth && auth.refresh),
		setCookieHeaderSeen: session ? Boolean(session.headers['set-cookie']) : false,
		documentCookie: document.cookie
	};
	if (!auth || !auth.access) return true;
	const authorization = { authorization: 'Bearer ' + auth.access };

	try {
		const authed = await request('GET', '/api/v1/config', {
			headers: { accept: 'application/json', ...authorization }
		});
		native.authedConfig = {
			status: authed.status,
			bodyLength: authed.body.length,
			etagPresent: Boolean(authed.headers.etag),
			topLevelKeys: Object.keys(parseJson(authed.body) || {}).slice(0, 12)
		};
		const db = await openDatabase();
		await idbSet(db, 'cache:/api/v1/config', {
			storedAt: new Date().toISOString(),
			status: authed.status,
			bodyLength: authed.body.length,
			etag: authed.headers.etag || null
		});
	} catch (error) {
		native.authedConfig = { error: errorInfo(error) };
	}

	try {
		const ticket = await request('POST', '/api/v1/events/ticket', {
			headers: {
				accept: 'application/json',
				'content-type': 'application/json',
				...authorization
			},
			body: JSON.stringify({ origin: 'probe-stream' })
		});
		const ticketBody = parseJson(ticket.body);
		native.ticket = {
			status: ticket.status,
			hasTicket: Boolean(ticketBody && ticketBody.ticket)
		};
		if (!ticketBody || !ticketBody.ticket) return true;

		const received = [];
		let streamId = null;
		const listen = window.__TAURI__.event.listen;
		const unlisten = await listen('desktop-events', (event) => {
			const payload = event.payload || {};
			if (payload.streamId !== streamId) return;
			received.push({
				kind: payload.kind,
				event: payload.event ?? null,
				data: truncate(payload.data ?? '', 80)
			});
		});
		streamId = await invoke('desktop_events_open', {
			path: '/api/v1/events?ticket=' + encodeURIComponent(ticketBody.ticket)
		});
		await new Promise((resolve) => setTimeout(resolve, 500));

		try {
			await request('POST', '/api/v1/inbox/tasks', {
				headers: {
					accept: 'application/json',
					'content-type': 'application/json',
					'x-client-origin': 'probe-mutation',
					...authorization
				},
				body: JSON.stringify({ title: 'T01 transport probe' })
			});
		} catch (error) {
			native.mutation = { error: errorInfo(error) };
		}

		const deadline = Date.now() + 6000;
		while (Date.now() < deadline && !received.some((entry) => entry.event)) {
			await new Promise((resolve) => setTimeout(resolve, 200));
		}
		await invoke('desktop_events_close', { streamId });
		received.length = Math.min(received.length, 10);
		native.sse = { streamId, events: received };
		await unlisten();
	} catch (error) {
		native.sse = { error: errorInfo(error) };
	}
	return true;
}

async function probeOfflineCache() {
	const db = await openDatabase();
	const cached = await idbGet(db, 'cache:/api/v1/config');
	report.cache.offlineRead = cached
		? {
				found: true,
				storedAt: cached.storedAt,
				ageSeconds: Math.round(
					(Date.now() - new Date(cached.storedAt).getTime()) / 1000
				),
				status: cached.status,
				bodyLength: cached.bodyLength
			}
		: { found: false };
}

async function sendReport() {
	const body = JSON.stringify(report);
	try {
		const response = await withTimeout(
			request('POST', '/__probe/report', {
				headers: { 'content-type': 'application/json' },
				body
			}),
			REPORT_TIMEOUT_MS,
			'native report'
		);
		report.delivery = { via: 'native', status: response.status };
	} catch (error) {
		report.delivery = { via: 'native', error: errorInfo(error) };
		try {
			const response = await fetch(ORIGIN + '/__probe/report', {
				method: 'POST',
				headers: { 'content-type': 'application/json' },
				body
			});
			report.delivery = { via: 'webview', status: response.status };
		} catch (inner) {
			report.delivery.webview = errorInfo(inner);
		}
	}
	show();
}

async function main() {
	describeEnvironment();
	await probePersistence();
	await probeRoutes();
	await probeWebviewNetwork();
	const online = await probeNativeTransport();
	report.phase = online ? 'online' : 'offline';
	if (!online) {
		await probeOfflineCache();
	}
	await sendReport();
}

main().catch(async (error) => {
	report.errors.push({ kind: 'fatal', message: truncate(String(error)) });
	report.phase = 'error';
	await sendReport();
});
