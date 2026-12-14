// Logout orchestration (FEATURE-OFFLINE-ARCH.md §4.9).
//
// Signing out always asks for confirmation. The prompt also names the unsent
// changes the logout would discard: the offline read-through cache and outbox
// are wiped, so anything still queued would be lost.
//
// The flow clears the IndexedDB only after the user agrees. If the user cancels,
// nothing is touched: the session and the queued work both stay intact so a
// later reconnect can still replay them.

export interface LogoutFlowDeps {
	/** Current outbox size (statusStore.pendingOps). */
	pendingOps: () => number;
	/**
	 * Current quarantined-op count (statusStore.failedOps). Optional so existing
	 * callers keep working. Defaults to 0.
	 */
	failedOps?: () => number;
	/**
	 * Confirm signing out, naming how many changes the logout would discard (0
	 * when the outbox is empty). Resolve true to proceed, false to abort.
	 */
	confirmLogout: (unsent: number) => Promise<boolean>;
	/** Server logout + clear in-memory / native-secure-storage session. */
	logout: () => Promise<void>;
	/** Wipe the offline cache + outbox + failedOps (only reached after confirmation). */
	clearOffline: () => Promise<void>;
}

/**
 * Run the logout flow. Returns true when logout completed, false when the user
 * cancelled at the confirmation (in which case neither the session nor the
 * offline database is touched).
 */
export async function runLogout(deps: LogoutFlowDeps): Promise<boolean> {
	// Both queued and quarantined changes are lost by the wipe, so the prompt
	// names their sum (§4.7.3, §4.9).
	const unsent = deps.pendingOps() + (deps.failedOps?.() ?? 0);
	const confirmed = await deps.confirmLogout(unsent);
	if (!confirmed) return false;
	await deps.logout();
	await deps.clearOffline();
	return true;
}
