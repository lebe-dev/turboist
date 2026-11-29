// T07 session probe. Test harness only: it drives the shipped IPC commands
// against a disposable HTTPS instance and posts statuses (never tokens) to the
// local harness. It is not part of the product bundle.

const HARNESS = 'https://127.0.0.1:8791';
const USER = 'probe-t07';
const PASSWORD = 'probe-pass-1234';
const logElement = document.getElementById('log');

const invoke = (command, args) => window.__TAURI__.core.invoke(command, args);
const record = (entry) => {
	const line = JSON.stringify(entry);
	logElement.textContent += line + '\n';
	void fetch(`${HARNESS}/__probe/report`, { method: 'POST', body: line });
};

async function request(method, path, headers, body) {
	return invoke('desktop_request', {
		request: {
			method,
			path,
			headers: headers ?? {},
			body: body ?? null
		}
	});
}

async function jsonRequest(method, path, payload, headers) {
	const response = await request(
		method,
		path,
		{ accept: 'application/json', 'content-type': 'application/json', ...(headers ?? {}) },
		payload === undefined ? null : JSON.stringify(payload)
	);
	let body = null;
	try {
		body = response.body ? JSON.parse(response.body) : null;
	} catch {
		body = null;
	}
	return { status: response.status, body };
}

function base32Decode(secret) {
	const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
	let bits = 0;
	let value = 0;
	const output = [];
	for (const character of secret.replace(/=+$/, '').toUpperCase()) {
		const index = alphabet.indexOf(character);
		if (index < 0) continue;
		value = (value << 5) | index;
		bits += 5;
		if (bits >= 8) {
			output.push((value >>> (bits - 8)) & 0xff);
			bits -= 8;
		}
	}
	return new Uint8Array(output);
}

async function totp(secret, stepOffset = 0) {
	const key = await crypto.subtle.importKey(
		'raw',
		base32Decode(secret),
		{ name: 'HMAC', hash: 'SHA-1' },
		false,
		['sign']
	);
	const counter = Math.floor(Date.now() / 1000 / 30) + stepOffset;
	const message = new ArrayBuffer(8);
	const view = new DataView(message);
	view.setUint32(0, Math.floor(counter / 0x100000000));
	view.setUint32(4, counter >>> 0);
	const signature = new Uint8Array(await crypto.subtle.sign('HMAC', key, message));
	const offset = signature[19] & 0x0f;
	const code =
		(((signature[offset] & 0x7f) << 24) |
			(signature[offset + 1] << 16) |
			(signature[offset + 2] << 8) |
			signature[offset + 3]) %
		1000000;
	return String(code).padStart(6, '0');
}

function waitFor(predicate, timeoutMs, label) {
	return new Promise((resolve, reject) => {
		const started = Date.now();
		const timer = setInterval(() => {
			if (predicate()) {
				clearInterval(timer);
				resolve();
			} else if (Date.now() - started > timeoutMs) {
				clearInterval(timer);
				reject(new Error(`timeout: ${label}`));
			}
		}, 100);
	});
}

async function run() {
	const previousBoot = localStorage.getItem('t01.spaBoot');
	if (previousBoot) {
		try {
			record({ phase: 'spa-boot-previous', record: JSON.parse(previousBoot) });
		} catch {
			record({ phase: 'spa-boot-previous', record: null });
		}
	}
	const runNumber = Number(localStorage.getItem('t07-probe-run') ?? '0') + 1;
	localStorage.setItem('t07-probe-run', String(runNumber));
	record({ phase: 'start', run: runNumber });

	await invoke('desktop_set_api_origin', { origin: HARNESS });
	const config = await jsonRequest('GET', '/api/config');
	const supported = config.body?.capabilities?.desktopSessions === true;
	record({ phase: 'capability', status: config.status, desktopSessions: supported });
	if (!supported) {
		record({ phase: 'stale', signedIn: false, note: 'stopped before any login attempt' });
		return;
	}

	let status = await invoke('desktop_session_restore');
	record({ phase: 'restore', run: runNumber, state: status.state });

	if (status.state !== 'authenticated') {
		let login = await jsonRequest('POST', '/auth/setup', {
			username: USER,
			password: PASSWORD,
			clientKind: 'desktop'
		});
		record({ phase: 'setup', status: login.status, hasTokens: Boolean(login.body?.access) });
		if (login.status !== 200) {
			login = await jsonRequest('POST', '/auth/login', {
				username: USER,
				password: PASSWORD,
				clientKind: 'desktop'
			});
			record({ phase: 'login', status: login.status, otp: login.body?.otpRequired === true });
			if (login.body?.otpRequired) {
				const secret = localStorage.getItem('t07-totp-secret');
				const code = await totp(secret);
				const otp = await jsonRequest('POST', '/auth/login/otp', {
					ticket: login.body.ticket,
					code
				});
				login = { status: otp.status, body: otp.body };
				record({ phase: 'otp-login', status: otp.status, hasTokens: Boolean(otp.body?.access) });
			}
		}
		const session = await invoke('desktop_session_establish', {
			access: login.body.access,
			refresh: login.body.refresh,
			user: { id: login.body.user.id, username: login.body.user.username }
		});
		record({ phase: 'establish', state: session.state, user: session.user?.username });
		status = session;

		const configAfter = await jsonRequest('GET', '/api/v1/config');
		record({ phase: 'authenticated-request', status: configAfter.status });

		// Enable OTP, end the session and prove the server revoked it.
		const setup = await jsonRequest('POST', '/auth/totp/setup', undefined);
		record({ phase: 'totp-setup', status: setup.status });
		if (setup.status === 200) {
			localStorage.setItem('t07-totp-secret', setup.body.secret);
			// Confirm with the previous step so the current step's code is still
			// unused for the login replay guard (the server accepts +/-1 skew).
			const confirm = await jsonRequest('POST', '/auth/totp/confirm', {
				code: await totp(setup.body.secret, -1)
			});
			record({ phase: 'totp-confirm', status: confirm.status });

			const oldRefresh = login.body.refresh;
			await invoke('desktop_session_logout', { all: false });
			const revoked = await jsonRequest('POST', '/auth/refresh', { refresh: oldRefresh });
			record({ phase: 'logout-revoked-refresh', status: revoked.status });

			const relogin = await jsonRequest('POST', '/auth/login', {
				username: USER,
				password: PASSWORD,
				clientKind: 'desktop'
			});
			record({ phase: 'otp-challenge', status: relogin.status, otp: relogin.body?.otpRequired === true });
			const code = await totp(localStorage.getItem('t07-totp-secret'));
			const otp = await jsonRequest('POST', '/auth/login/otp', {
				ticket: relogin.body.ticket,
				code
			});
			record({ phase: 'otp-login', status: otp.status, hasTokens: Boolean(otp.body?.access) });
			const again = await invoke('desktop_session_establish', {
				access: otp.body.access,
				refresh: otp.body.refresh,
				user: { id: otp.body.user.id, username: otp.body.user.username }
			});
			record({ phase: 'establish-after-otp', state: again.state });
		}
		record({ phase: 'done', run: runNumber, state: 'session-present' });
		return;
	}

	// Restored session: proves the Keychain token and the rotation path.
	const afterRestore = await jsonRequest('GET', '/api/v1/config');
	record({ phase: 'restored-request', status: afterRestore.status });

	const events = [];
	const unlisten = await window.__TAURI__.event.listen('desktop-events', (event) => {
		events.push(event.payload);
	});
	const owner = await invoke('desktop_events_owner_start');
	const ownerAgain = await invoke('desktop_events_owner_start');
	record({
		phase: 'owner-idempotent',
		firstStream: owner.streamId,
		secondStream: ownerAgain.streamId,
		sameStream: owner.streamId === ownerAgain.streamId
	});
	await waitFor(
		() => events.some((entry) => entry.kind === 'open'),
		15000,
		'sse open'
	);
	record({
		phase: 'sse-open',
		streamId: owner.streamId,
		connected: owner.connected,
		openEvents: events.filter((entry) => entry.kind === 'open').length
	});
	const created = await jsonRequest('POST', '/api/v1/inbox/tasks', { title: `probe ${Date.now()}` });
	await waitFor(
		() =>
			events.some(
				(entry) =>
					entry.kind === 'message' &&
					['tasks', 'inbox', 'plan', 'projects'].includes(entry.event)
			),
		15000,
		'sse scope event'
	);
	record({
		phase: 'sse-event',
		createStatus: created.status,
		events: [...new Set(events.filter((entry) => entry.kind === 'message').map((entry) => entry.event))]
	});
	unlisten();

	await invoke('desktop_session_logout', { all: false });
	const afterLogout = await invoke('desktop_session_restore');
	record({ phase: 'logout', state: afterLogout.state });
	const me = await request('GET', '/auth/me', { accept: 'application/json' });
	record({ phase: 'after-logout-request', status: me.status });
	record({ phase: 'done', run: runNumber, state: 'logged-out' });
}

run().catch((error) => record({ phase: 'error', message: String(error && error.message ? error.message : error) }));
