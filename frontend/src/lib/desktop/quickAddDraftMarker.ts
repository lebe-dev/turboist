// Shared flag for an unsaved Quick Add draft.
//
// The panel window and the main window share storage, so the panel publishes
// whether its draft has text and the updater warning reads it before a restart.
// Hiding the panel keeps the in-memory draft, so the marker stays as long as
// the draft does.

export const QUICK_ADD_DRAFT_KEY = 'turboist:quickAddDraftPending';

function storage(): Storage | null {
	if (typeof localStorage === 'undefined') return null;
	return localStorage;
}

export function setQuickAddDraftPending(pending: boolean): void {
	const store = storage();
	if (!store) return;
	try {
		if (pending) store.setItem(QUICK_ADD_DRAFT_KEY, '1');
		else store.removeItem(QUICK_ADD_DRAFT_KEY);
	} catch {
		// A read-only or full storage must not break capture.
	}
}

export function readQuickAddDraftPending(): boolean {
	const store = storage();
	if (!store) return false;
	try {
		return store.getItem(QUICK_ADD_DRAFT_KEY) === '1';
	} catch {
		return false;
	}
}
