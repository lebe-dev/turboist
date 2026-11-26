// T08 panel probe (test harness, not part of the product).
//
// Runs as the main window of a probe build. It pins a disposable HTTPS origin,
// creates a synthetic desktop session, stores the instance for the panel and
// closes the main window through the real CloseRequested handler. The panel
// window runs t08-panel-observer.js and leaves its records in localStorage.

const ORIGIN = 'https://127.0.0.1:8791';
const USER = 'probe-t08';
const PASSWORD = 'probe-t08-password';

const logElement = document.getElementById('log');
function log(message) {
	logElement.textContent += `\n${message}`;
}

async function main() {
	const { invoke } = window.__TAURI__.core;
	const result = { kind: 't08-main' };
	try {
		localStorage.removeItem('t08.panel.done');
		result.setOrigin = await invoke('desktop_set_api_origin', { origin: ORIGIN });
		result.shortcuts = await invoke('desktop_shortcuts_status');
		result.panelAtStartup = await invoke('desktop_quick_add_status');

		const setup = await invoke('desktop_request', {
			request: {
				method: 'POST',
				path: '/auth/setup',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify({ username: USER, password: PASSWORD, clientKind: 'desktop' })
			}
		});
		const setupBody = JSON.parse(setup.body);
		result.setupStatus = setup.status;
		if (setup.status !== 200 && setup.status !== 201) throw new Error(`setup ${setup.status}`);

		await invoke('desktop_session_establish', {
			access: setupBody.access,
			refresh: setupBody.refresh,
			user: { id: setupBody.user.id, username: setupBody.user.username }
		});
		result.session = await invoke('desktop_session_status');
		localStorage.setItem('turboist.desktop.serverUrl', ORIGIN);
		localStorage.setItem('t08.originReady', '1');

		// Close the main window exactly like the user would. The shell prevents
		// the close and hides the window, so the panel is now the only window.
		await window.__TAURI__.window.getCurrentWindow().close();
		result.mainCloseRequested = true;
		log('main window close requested');

		// The panel window is created hidden. Showing it starts its webview; from
		// then on the panel observer drives the sequence while the main window
		// stays closed.
		await invoke('desktop_quick_add_open', { paste: false });
		result.panelOpenedWhileMainClosed = await invoke('desktop_quick_add_status');
		result.panelBoot = JSON.parse(localStorage.getItem('t08.panel.boot') || 'null');
		result.panelRecords = JSON.parse(localStorage.getItem('t08.panel.records') || 'null');

		// A duplicate pair must be refused before registering anything.
		try {
			await invoke('desktop_shortcuts_set', {
				open: 'Command+Shift+Space',
				openWithPaste: 'command+shift+space'
			});
			result.duplicateShortcuts = 'accepted';
		} catch (error) {
			result.duplicateShortcuts = String(error);
		}
		// Unknown key must be refused too.
		try {
			await invoke('desktop_shortcuts_set', {
				open: 'Command+Bogus',
				openWithPaste: 'Command+Alt+Shift+Space'
			});
			result.invalidShortcut = 'accepted';
		} catch (error) {
			result.invalidShortcut = String(error);
		}
		await invoke('desktop_shortcuts_set', {
			open: result.shortcuts.open.accelerator,
			openWithPaste: result.shortcuts.openWithPaste.accelerator
		});
	} catch (error) {
		result.error = String(error);
	}
	log(JSON.stringify(result, null, 2));
	await window.__TAURI__.core
		.invoke('desktop_request', {
			request: {
				method: 'POST',
				path: '/__probe/report',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify(result)
			}
		})
		.catch((error) => log(`report failed: ${error}`));
	document.title = 'T08 probe done';
}

main();
