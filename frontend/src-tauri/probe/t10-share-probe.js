// T10 share probe (test harness, not part of the product).
//
// Runs as the main window of a probe build. It clears the harness keys, closes
// the main window through the real CloseRequested handler and leaves the Quick
// Add panel window alive. The panel runs t10-share-observer.js, which types a
// draft and records what an arriving Share does to it. The shell writes the
// Share after this page has closed the main window.

const logElement = document.getElementById('log');
function log(message) {
	logElement.textContent += `\n${message}`;
}

window.addEventListener('error', (event) => log(`error: ${event.message}`));

async function main() {
	const { invoke } = window.__TAURI__.core;
	log('closing the main window');

	localStorage.removeItem('t10.panel.records');
	localStorage.removeItem('t10.panel.done');
	localStorage.removeItem('t10.panel.typed');
	localStorage.removeItem('t10.panel.used');
	localStorage.removeItem('turboist.desktop.shareInbox');
	localStorage.setItem('t10.mode', 'active-draft');
	// A synthetic session keeps the panel form rendered; the probe makes no
	// request, and the Keychain item is removed after the run.
	localStorage.setItem('turboist.desktop.serverUrl', 'https://127.0.0.1:8799');
	try {
		await invoke('desktop_set_api_origin', { origin: 'https://127.0.0.1:8799' });
		await invoke('desktop_session_establish', {
			access: 't10-probe-access',
			refresh: 't10-probe-refresh',
			user: { id: 9010, username: 't10-probe' }
		});
		log('synthetic session established');
	} catch (error) {
		log(`session: ${error}`);
	}

	await window.__TAURI__.window.getCurrentWindow().close();
	localStorage.setItem('t10.main.closed', new Date().toISOString());
	log('main window close requested');

	// Keep the probe result readable after the run. The panel observer owns the
	// records; the shell reads them from the webview storage after quitting.
	setInterval(() => {
		const records = localStorage.getItem('t10.panel.records');
		const inbox = localStorage.getItem('turboist.desktop.shareInbox');
		localStorage.setItem(
			't10.main.snapshot',
			JSON.stringify({ at: Date.now(), records, inbox })
		);
	}, 1000);

	// Opening the panel is the product path that also claims pending Shares. It
	// runs without a visible screen and without touching the clipboard.
	setInterval(async () => {
		try {
			await invoke('desktop_quick_add_open', { paste: false });
		} catch (error) {
			log(`open: ${error}`);
		}
	}, 1500);

	const status = await invoke('desktop_quick_add_status');
	localStorage.setItem('t10.main.panel', JSON.stringify(status));
}

main().catch((error) => log(`probe failed: ${error}`));
