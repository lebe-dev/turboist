import { ApiClient, setApiClient, type OfflineBridge } from '../api/client';
import { ApiError } from '../api/errors';
import { createOfflineBridge } from '../offline';
import { auth, type AuthCredentials } from '../api/endpoints/auth';
import { passkeys } from '../api/endpoints/passkeys';
import { createPasskeyCredential, getPasskeyAssertion } from '../webauthn';
import type { User, ClientKind, AuthLoginSuccessResponse } from '../api/types';
import { addApiLogEntry } from '../stores/apiLog.svelte';
import { clientOrigin } from '../realtime/origin';
import { onSelfMutation } from '../realtime/selfRefresh';
import { getPlatform, resolveClientKind } from '../native/platform';
import { nativeRefreshTokenStore, type RefreshTokenStore } from '../native/secureToken';
import { getServerUrl } from '../native/serverUrl';
import { createDesktopSessionDriver } from '../native/desktopSession';
import { createDesktopFetch } from '../native/desktopFetch';
import { tauriDesktopIpc } from '../native/desktopIpc';
import { hasConfirmedDesktopSupport } from '../native/connection';

export type AuthStatus = 'loading' | 'guest' | 'authenticated';

// Outcome of the boot-time refresh attempt (§4.9). Distinguishing a network
// failure from an auth rejection is what lets an offline boot render from cache
// instead of bouncing to /login.
//  - 'ok'       — refresh succeeded, an access token is set;
//  - 'network'  — the server was unreachable (ApiError.status === 0): offline
//                 session, NOT a rejection — the stored token is left intact;
//  - 'rejected' — the server responded and rejected the token (401/403), or
//                 (native) there is no stored token at all → plain guest.
type RefreshOutcome = 'ok' | 'network' | 'rejected';

export interface AuthStoreOptions {
	baseUrl?: string;
	fetchImpl?: typeof fetch;
	// Native only. Web leaves both unset: clientKind defaults to 'web' and the
	// refresh token stays in the HttpOnly cookie (no tokenStore).
	clientKind?: ClientKind;
	tokenStore?: RefreshTokenStore | null;
	/**
	 * Desktop only. The shell owns the tokens and rotation; the store forwards
	 * login answers and reads status back. Undefined on web and iOS.
	 */
	session?: AuthSessionDriver;
	// Optional offline layer. Undefined -> the factory assembles one; `new
	// AuthStore(...)` in unit tests leaves it unset and hermetic.
	offline?: OfflineBridge;
}

/** Token ownership implemented by the desktop shell. */
export interface AuthSessionDriver {
	restore(): Promise<'authenticated' | 'offline' | 'anonymous'>;
	establish(result: AuthLoginSuccessResponse): Promise<void>;
	logout(all: boolean): Promise<void>;
	user(): User | null;
	userId(): number | null;
	subscribe(handler: (event: { state: string }) => void): () => void;
}

interface BootstrapResult {
	setupRequired: boolean;
	authenticated: boolean;
}

export class AuthStore {
	user = $state<User | null>(null);
	accessToken = $state<string | null>(null);
	status = $state<AuthStatus>('loading');
	setupRequired = $state<boolean>(false);
	awaitingOtp = $state<boolean>(false);
	// True when the app booted without reaching the server (§4.9): the session
	// could not be validated, so we render from the read-through cache instead of
	// redirecting to /login. Cleared the moment we get a definitive answer — a
	// successful login, a real refresh rejection (onRefreshFailure) or logout.
	offlineSession = $state<boolean>(false);

	// Ticket from /auth/login that authorises a follow-up /auth/login/otp.
	// Kept in memory only — never persisted to localStorage.
	private otpTicket: string | null = null;

	// User carried by the last successful POST /auth/refresh. Lets bootstrap skip
	// the follow-up GET /auth/me; null when the server predates v1.15.
	private refreshedUser: User | null = null;

	readonly client: ApiClient;
	private readonly clientKind: ClientKind;
	private readonly tokenStore: RefreshTokenStore | null;
	private readonly session: AuthSessionDriver | null;

	constructor(options: AuthStoreOptions = {}) {
		this.clientKind = options.clientKind ?? 'web';
		this.tokenStore = options.tokenStore ?? null;
		this.session = options.session ?? null;
		this.client = new ApiClient({
			baseUrl: options.baseUrl,
			fetchImpl: options.fetchImpl,
			getAccessToken: () => this.accessToken,
			setAccessToken: (token) => {
				this.accessToken = token;
			},
			onRefreshFailure: () => {
				this.resetLocal();
			},
			onLog: (entry) => addApiLogEntry(entry),
			clientOrigin,
			onMutation: (path) => onSelfMutation(path),
			getRefreshToken: this.tokenStore ? () => this.tokenStore!.get() : undefined,
			setRefreshToken: this.tokenStore ? (t) => this.tokenStore!.set(t) : undefined,
			// Desktop: the shell refreshes and retries on its own. A 401 that
			// reaches the webview is final, so the client must not start a second
			// rotation with a cookie or a token it does not have.
			refreshHandledExternally: this.session !== null,
			offline: options.offline
		});
		this.session?.subscribe((event) => {
			if (event.state === 'expired') this.resetLocal();
		});
		setApiClient(this.client);
	}

	async bootstrap(): Promise<BootstrapResult> {
		this.status = 'loading';
		this.offlineSession = false;

		if (this.session) return this.bootstrapDesktop();

		const outcome = await this.tryRefresh();

		if (outcome === 'network') {
			// Boot without network (§4.9): the server was unreachable, so the
			// session cannot be validated. Do NOT bounce to /login — enter an
			// offline session and let the (app) shell render from the read-through
			// cache. `status` stays 'authenticated' so the existing render/load
			// gates work unchanged; the first request after reconnect either
			// refreshes silently or, on a truly dead token, 401s →
			// onRefreshFailure → guest → /login.
			this.offlineSession = true;
			this.status = 'authenticated';
			return { setupRequired: false, authenticated: false };
		}

		if (outcome === 'rejected') {
			// Refresh failed with a server response (no/expired token): probe
			// /api/v1/config without auth. SetupCheckMiddleware runs before the auth
			// middleware on the /api/v1 group, so an un-set-up instance returns 503
			// setup_required; a set-up instance returns 401 (plain guest).
			const setupNeeded = await this.probeSetupRequired();
			this.setupRequired = setupNeeded;
			this.status = 'guest';
			return { setupRequired: setupNeeded, authenticated: false };
		}

		// The refresh response carries the user (since v1.15), so boot no longer
		// spends a serial GET /auth/me round-trip before it can render.
		if (this.refreshedUser) {
			this.user = this.refreshedUser;
			this.status = 'authenticated';
			return { setupRequired: false, authenticated: true };
		}

		// Fallback for a new bundle against a not-yet-restarted older server.
		try {
			const me = await auth.me(this.client);
			this.user = me.user;
			this.status = 'authenticated';
			return { setupRequired: false, authenticated: true };
		} catch {
			this.accessToken = null;
			this.status = 'guest';
			return { setupRequired: false, authenticated: false };
		}
	}

	// Desktop boot: the shell restores (and rotates) the stored session. A
	// transient failure is the same offline session the web gets; an anonymous
	// answer still probes an un-set-up instance.
	private async bootstrapDesktop(): Promise<BootstrapResult> {
		const outcome = await this.session!.restore();
		if (outcome === 'offline') {
			this.offlineSession = true;
			this.user = this.session!.user();
			this.status = 'authenticated';
			return { setupRequired: false, authenticated: false };
		}
		if (outcome === 'authenticated') {
			this.user = this.session!.user();
			this.status = 'authenticated';
			return { setupRequired: false, authenticated: true };
		}
		const setupNeeded = await this.probeSetupRequired();
		this.setupRequired = setupNeeded;
		this.status = 'guest';
		return { setupRequired: setupNeeded, authenticated: false };
	}

	// probeSetupRequired hits /api/v1/config without auth to learn whether the
	// instance still needs the initial admin user. The endpoint requires auth in
	// general; we only care about the SetupCheckMiddleware response in front of
	// it, which short-circuits with 503 setup_required when the DB has no users.
	private async probeSetupRequired(): Promise<boolean> {
		try {
			await this.client.fetch('/api/v1/config', { skipAuth: true, skipRefresh: true });
			return false;
		} catch (err) {
			if (err instanceof ApiError && err.code === 'setup_required') {
				return true;
			}
			return false;
		}
	}

	private async tryRefresh(): Promise<RefreshOutcome> {
		let stored: string | undefined;
		if (this.tokenStore) {
			const rt = await this.tokenStore.get();
			// Native and logged out: no stored token → plain guest, no network call
			// (and therefore no offline session — there is nothing to render).
			if (!rt) return 'rejected';
			stored = rt;
		}
		try {
			const res = await auth.refresh(this.client, stored);
			this.accessToken = res.access;
			// Undefined when the server predates v1.15; bootstrap then falls back
			// to GET /auth/me.
			this.refreshedUser = res.user ?? null;
			if (this.tokenStore && res.refresh) await this.tokenStore.set(res.refresh);
			return 'ok';
		} catch (err) {
			// Network error (ApiError.status === 0): the server is unreachable, not
			// rejecting us. Keep the stored token — it may still be valid — and let
			// bootstrap enter an offline session (§4.9).
			if (err instanceof ApiError && err.status === 0) {
				return 'network';
			}
			if (
				this.tokenStore &&
				err instanceof ApiError &&
				(err.status === 401 || err.status === 403)
			) {
				// Dead token — clear it so we don't retry the same one every launch.
				await this.tokenStore.set(null);
			}
			return 'rejected';
		}
	}

	// finaliseAuth applies a successful login/setup/otp response. The desktop
	// shell stores the refresh token (the webview keeps neither token); native
	// iOS writes its Keychain item; web relies on the cookie.
	private async finaliseAuth(res: AuthLoginSuccessResponse): Promise<void> {
		if (this.session) await this.session.establish(res);
		this.otpTicket = null;
		this.awaitingOtp = false;
		this.accessToken = this.session ? null : res.access;
		this.user = res.user;
		this.status = 'authenticated';
		this.setupRequired = false;
		this.offlineSession = false;
		if (this.tokenStore && res.refresh) await this.tokenStore.set(res.refresh);
	}

	private assertDesktopSupported(): void {
		if (this.session && !hasConfirmedDesktopSupport()) {
			throw new ApiError(
				'desktop_server_outdated',
				'This server must be updated before the desktop app can sign in.',
				426
			);
		}
	}

	async login(credentials: Omit<AuthCredentials, 'clientKind'>): Promise<{ otpRequired: boolean }> {
		this.assertDesktopSupported();
		const res = await auth.login(this.client, { ...credentials, clientKind: this.clientKind });
		if ('otpRequired' in res) {
			this.otpTicket = res.ticket;
			this.awaitingOtp = true;
			return { otpRequired: true };
		}
		await this.finaliseAuth(res);
		return { otpRequired: false };
	}

	/**
	 * Sign in with a passkey. Discoverable ("usernameless"): the platform picker
	 * chooses the credential and the authenticator tells the server which account
	 * it belongs to, so nothing is typed.
	 *
	 * No OTP step can follow — a passkey assertion is already multi-factor, so
	 * the server issues the session outright.
	 */
	async loginWithPasskey(): Promise<void> {
		const ceremony = await passkeys.loginBegin(this.client, this.clientKind);
		const credential = await getPasskeyAssertion(ceremony.options);
		const res = await passkeys.loginFinish(this.client, {
			ceremonyId: ceremony.ceremonyId,
			clientKind: this.clientKind,
			credential
		});
		await this.finaliseAuth(res);
	}

	/**
	 * Enrol a new passkey for the signed-in account. Returns the stored
	 * credential so the settings list can show it without a refetch.
	 */
	async registerPasskey(name: string) {
		const ceremony = await passkeys.registerBegin(this.client);
		const credential = await createPasskeyCredential(ceremony.options);
		return passkeys.registerFinish(this.client, {
			ceremonyId: ceremony.ceremonyId,
			name,
			credential
		});
	}

	async verifyOtp(code: string): Promise<void> {
		if (!this.otpTicket) {
			throw new Error('No OTP challenge in progress');
		}
		const res = await auth.loginOtp(this.client, { ticket: this.otpTicket, code });
		await this.finaliseAuth(res);
	}

	cancelOtp(): void {
		this.otpTicket = null;
		this.awaitingOtp = false;
	}

	async setup(credentials: Omit<AuthCredentials, 'clientKind'>): Promise<void> {
		this.assertDesktopSupported();
		const res = await auth.setup(this.client, { ...credentials, clientKind: this.clientKind });
		await this.finaliseAuth(res);
	}

	async logout(): Promise<void> {
		if (this.session) {
			await this.session.logout(false);
			this.resetLocal();
			return;
		}
		try {
			await auth.logout(this.client);
		} catch {
			// best-effort; clear local state regardless
		}
		await this.clear();
	}

	async logoutAll(): Promise<void> {
		if (this.session) {
			await this.session.logout(true);
			this.resetLocal();
			return;
		}
		try {
			await auth.logoutAll(this.client);
		} catch {
			// best-effort
		}
		await this.clear();
	}

	private resetLocal(): void {
		this.user = null;
		this.accessToken = null;
		this.status = 'guest';
		this.otpTicket = null;
		this.awaitingOtp = false;
		// A hard rejection ends any offline session: fall through to /login.
		this.offlineSession = false;
	}

	// clear wipes in-memory auth state and, on native, the stored refresh token
	// (so a relaunch requires login). The server URL is left intact - it is
	// configuration, not a credential.
	private async clear(): Promise<void> {
		this.resetLocal();
		if (this.tokenStore) await this.tokenStore.set(null);
	}
}

let storeInstance: AuthStore | null = null;

export function createAuthStore(options: AuthStoreOptions = {}): AuthStore {
	// The factory is the ONLY place the platform is resolved, so unit tests that
	// construct `new AuthStore({...})` directly stay hermetic - web defaults,
	// never touching the Capacitor or Tauri bridges.
	const platform = getPlatform();
	const desktop = platform === 'desktop';
	const baseUrl =
		options.baseUrl ?? (platform === 'web' ? undefined : getServerUrl());
	const session =
		options.session ?? (desktop ? createDesktopSessionDriver(tauriDesktopIpc) : undefined);
	const resolved: AuthStoreOptions = {
		...options,
		clientKind: options.clientKind ?? resolveClientKind(),
		// The desktop transport is the only way out of the tauri:// webview.
		fetchImpl: options.fetchImpl ?? (desktop ? createDesktopFetch(tauriDesktopIpc) : undefined),
		// The iOS Keychain token is a Capacitor path. Desktop uses the shell-owned
		// session instead, and web uses its HttpOnly cookie.
		tokenStore:
			options.tokenStore ??
			(platform === 'ios' ? nativeRefreshTokenStore : null),
		session,
		baseUrl,
		// Assemble the offline bridge here (the one place the platform is resolved)
		// so it is namespaced to the resolved server/account and `new
		// AuthStore(...)` in tests stays purely online (4.10). Degrades to a no-op
		// without IndexedDB.
		offline:
			options.offline ??
			(desktop
				? createOfflineBridge({
						getContext: () => ({
							instance: baseUrl ?? '',
							userId: session?.userId() ?? null
						})
					})
				: createOfflineBridge({ serverUrl: baseUrl ?? '' }))
	};
	storeInstance = new AuthStore(resolved);
	return storeInstance;
}

export function getAuthStore(): AuthStore {
	if (!storeInstance) {
		throw new Error('AuthStore is not initialised. Call createAuthStore first.');
	}
	return storeInstance;
}
