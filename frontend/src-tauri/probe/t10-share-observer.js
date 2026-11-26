// T10 share observer (test harness, not part of the product).
//
// Injected into the copy of the real SPA that the probe build serves. It only
// acts in the Quick Add panel route: it types one draft into the empty panel
// and records every state change. When a queued Share arrives it records that
// the typed draft survived and then clicks "Use shared item".

(function () {
	if (!location.pathname.startsWith('/quick-add-panel')) return;

	const records = [];
	let typed = false;
	let used = false;
	let last = '';

	const title = () => document.querySelector('[data-testid="quick-add-panel-title"]');
	const notice = () => document.querySelector('[data-testid="quick-add-panel-notice"]');
	const useShare = () => document.querySelector('[data-testid="quick-add-panel-use-share"]');

	function inbox() {
		try {
			return JSON.parse(localStorage.getItem('turboist.desktop.shareInbox') || 'null');
		} catch {
			return null;
		}
	}

	function state() {
		const shared = inbox();
		return {
			title: title() ? title().value : null,
			notice: notice()?.textContent?.trim() ?? null,
			pending: shared?.pending?.length ?? null,
			accepted: shared?.accepted?.length ?? null,
			pendingId: shared?.pending?.[0]?.id ?? null
		};
	}

	function store() {
		try {
			localStorage.setItem('t10.panel.records', JSON.stringify(records));
		} catch {
			/* storage is best effort */
		}
	}

	function record(phase, force = false) {
		const value = state();
		const key = JSON.stringify(value);
		if (!force && key === last) return;
		last = key;
		records.push({ phase, at: Date.now(), ...value });
		store();
	}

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
		typed = true;
	}

	function onMutation() {
		record('change');
		if (!typed && title() && !title().value) {
			typeTitle('Typed draft');
			record('typed', true);
		}
		if (!used && useShare()) {
			used = true;
			record('share-offered', true);
			useShare().click();
			setTimeout(() => {
				record('share-used', true);
				localStorage.setItem('t10.panel.done', new Date().toISOString());
			}, 200);
		}
	}

	function boot() {
		record('mounted', true);
		const observer = new MutationObserver(onMutation);
		observer.observe(document.body, {
			subtree: true,
			childList: true,
			attributes: true,
			characterData: true
		});
		onMutation();
	}

	function whenMounted() {
		if (title()) {
			boot();
			return;
		}
		setTimeout(whenMounted, 100);
	}

	whenMounted();
})();
