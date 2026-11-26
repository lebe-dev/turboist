// T08 panel observer (test harness, not part of the product).
//
// Injected into the copy of the real SPA that the probe build serves. It does
// nothing outside the Quick Add panel route. The flow is event driven (DOM
// mutations and awaited IPC calls) so it also makes progress on a locked screen
// where long timers are throttled.
//
// Records are written to localStorage after every phase, so partial results are
// readable. When the run completes it posts them to the probe harness.

(function () {
	const boot = { path: location.pathname, href: location.href };
	try {
		localStorage.setItem('t08.panel.boot', JSON.stringify(boot));
	} catch {
		/* storage is best effort */
	}
	if (!location.pathname.startsWith('/quick-add-panel')) return;

	const records = [];
	const panelRoot = () =>
		document.querySelector('[data-testid="quick-add-panel"]') ?? document.body;
	const title = () => document.querySelector('[data-testid="quick-add-panel-title"]');
	const replaceButton = () =>
		document.querySelector('[data-testid="quick-add-panel-replace"]');
	const submitButton = () =>
		document.querySelector('[data-testid="quick-add-panel-submit"]');
	const notice = () => document.querySelector('[data-testid="quick-add-panel-notice"]');

	const state = () => ({
		visible: document.visibilityState,
		hasFocus: document.hasFocus(),
		activeElement: document.activeElement
			? `${document.activeElement.tagName}:${document.activeElement.getAttribute('aria-label') || ''}`
			: null,
		title: title() ? title().value : null,
		notice: notice()?.textContent?.trim() ?? null
	});
	const push = (phase, extra = {}) => {
		records.push({ phase, at: Date.now(), ...state(), ...extra });
		try {
			localStorage.setItem('t08.panel.records', JSON.stringify(records));
		} catch {
			/* storage is best effort */
		}
	};
	const invoke = (command, args) => window.__TAURI__.core.invoke(command, args);

	function typeTitle(value) {
		const element = title();
		if (!element) return;
		element.focus();
		const setter = Object.getOwnPropertyDescriptor(
			window.HTMLTextAreaElement.prototype,
			'value'
		).set;
		setter.call(element, value);
		element.dispatchEvent(new Event('input', { bubbles: true }));
	}

	function when(predicate, callback) {
		if (predicate()) {
			callback();
			return;
		}
		const observer = new MutationObserver(() => {
			if (predicate()) {
				observer.disconnect();
				callback();
			}
		});
		observer.observe(panelRoot(), { childList: true, subtree: true, characterData: true });
	}

	async function dropAndSubmit() {
		const transfer = new DataTransfer();
		transfer.setData('text/plain', 'https://example.com/dropped');
		panelRoot().dispatchEvent(
			new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: transfer })
		);
		await Promise.resolve();
		await Promise.resolve();
		push('dropped');
		when(() => notice() !== null, async () => {
			push('drop-offer');
			submitButton()?.click();
			push('submit-clicked');
			finish();
		});
	}

	async function replaceAndContinue() {
		const button = replaceButton();
		push('replace-available', { found: Boolean(button) });
		if (!button) {
			finish();
			return;
		}
		button.click();
		await Promise.resolve();
		await Promise.resolve();
		push('replaced');
		await dropAndSubmit();
	}

	async function pasteAndReplace() {
		await invoke('desktop_quick_add_open', { paste: true });
		when(() => notice() !== null, () => {
			push('open-with-paste');
			void replaceAndContinue();
		});
	}

	function whenFocused(callback) {
		if (document.activeElement === title()) {
			callback();
			return;
		}
		document.addEventListener(
			'focusin',
			() => {
				if (document.activeElement === title()) callback();
			},
			{ once: true }
		);
	}

	function mounted() {
		push('mounted');
		whenFocused(() => {
			push('first-open');
			typeTitle('Preserved draft');
			push('typed');
			// Esc through the page's own keyboard handler.
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
			push('esc');
			void pasteAndReplace();
		});
	}

	function bootFlow() {
		when(
			() => title() !== null,
			() => mounted()
		);
	}

	function finish() {
		try {
			localStorage.setItem('t08.panel.done', JSON.stringify(records));
		} catch {
			/* storage is best effort */
		}
		invoke('desktop_request', {
			request: {
				method: 'POST',
				path: '/__probe/report',
				headers: { 'content-type': 'application/json' },
				body: JSON.stringify({ kind: 't08-panel', records })
			}
		}).catch(() => {});
	}

	if (localStorage.getItem('t08.originReady') === '1') {
		bootFlow();
	} else {
		window.addEventListener('storage', (event) => {
			if (event.key === 't08.originReady' && event.newValue === '1') bootFlow();
		});
	}
})();
