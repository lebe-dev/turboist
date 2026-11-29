//! Desktop session ownership.
//!
//! The shell, not a webview, owns the desktop session: the access token stays in
//! this process memory and the rotating refresh token lives in the macOS
//! Keychain. Windows talk to the session through commands, so opening a second
//! window can never start a second refresh rotation. Every rotation is
//! single-flight and keeps the theft-detection semantics of the server contract:
//! a rejected refresh deletes the stored token and emits `desktop-session`.

use std::sync::{Arc, Mutex};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter};
use url::Url;

pub const KEYCHAIN_SERVICE: &str = "ru.tinyops.turboist.desktop.session";
pub const SESSION_EVENT: &str = "desktop-session";

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct SessionUser {
    pub id: i64,
    pub username: String,
}

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SessionStatus {
    pub state: &'static str,
    pub user: Option<SessionUser>,
}

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct SessionEvent {
    state: &'static str,
    user: Option<SessionUser>,
}

/// Secret persistence. Account keys are derived from the confirmed instance and
/// the user id, so two accounts or two instances never share a token.
pub trait SecretStore: Send + Sync {
    fn get(&self, account: &str) -> Result<Option<String>, String>;
    fn set(&self, account: &str, value: &str) -> Result<(), String>;
    fn delete(&self, account: &str) -> Result<(), String>;
}

/// macOS Keychain implementation. The app is not sandboxed today, so generic
/// password items are visible to it without an entitlement.
pub struct KeychainSecretStore;

#[cfg(target_os = "macos")]
impl SecretStore for KeychainSecretStore {
    fn get(&self, account: &str) -> Result<Option<String>, String> {
        use security_framework::passwords::get_generic_password;
        match get_generic_password(KEYCHAIN_SERVICE, account) {
            Ok(bytes) => String::from_utf8(bytes)
                .map(Some)
                .map_err(|_| "stored session is not valid utf-8".to_string()),
            Err(err) if err.code() == security_framework_sys::base::errSecItemNotFound => Ok(None),
            Err(err) => Err(format!("keychain read failed: {err:?}")),
        }
    }

    fn set(&self, account: &str, value: &str) -> Result<(), String> {
        security_framework::passwords::set_generic_password(
            KEYCHAIN_SERVICE,
            account,
            value.as_bytes(),
        )
        .map_err(|err| format!("keychain write failed: {err:?}"))
    }

    fn delete(&self, account: &str) -> Result<(), String> {
        use security_framework::passwords::delete_generic_password;
        match delete_generic_password(KEYCHAIN_SERVICE, account) {
            Ok(()) => Ok(()),
            Err(err) if err.code() == security_framework_sys::base::errSecItemNotFound => Ok(()),
            Err(err) => Err(format!("keychain delete failed: {err:?}")),
        }
    }
}

#[cfg(not(target_os = "macos"))]
impl SecretStore for KeychainSecretStore {
    fn get(&self, _account: &str) -> Result<Option<String>, String> {
        Err("the system secret store is only available on macOS".into())
    }

    fn set(&self, _account: &str, _value: &str) -> Result<(), String> {
        Err("the system secret store is only available on macOS".into())
    }

    fn delete(&self, _account: &str) -> Result<(), String> {
        Err("the system secret store is only available on macOS".into())
    }
}

/// In-memory store used by unit tests.
#[cfg(test)]
#[derive(Default)]
pub struct MemorySecretStore {
    values: Mutex<std::collections::HashMap<String, String>>,
}

#[cfg(test)]
impl MemorySecretStore {
    pub fn new() -> Self {
        Self::default()
    }
}

#[cfg(test)]
impl SecretStore for MemorySecretStore {
    fn get(&self, account: &str) -> Result<Option<String>, String> {
        Ok(self.values.lock().unwrap().get(account).cloned())
    }

    fn set(&self, account: &str, value: &str) -> Result<(), String> {
        self.values
            .lock()
            .unwrap()
            .insert(account.to_string(), value.to_string());
        Ok(())
    }

    fn delete(&self, account: &str) -> Result<(), String> {
        self.values.lock().unwrap().remove(account);
        Ok(())
    }
}

#[derive(Clone, Debug, Deserialize)]
pub struct RotatedSession {
    pub access: String,
    #[serde(default)]
    pub refresh: Option<String>,
    #[serde(default)]
    pub user: Option<SessionUser>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum RefreshFailure {
    /// The server could not be reached. The stored token must be kept.
    Transient(String),
    /// The server rejected the token: expired, revoked, or replayed (theft).
    Rejected,
}

#[async_trait]
pub trait Refresher: Send + Sync {
    async fn refresh(&self, origin: &Url, token: &str) -> Result<RotatedSession, RefreshFailure>;
    async fn logout(&self, origin: &Url, access: Option<&str>, all: bool) -> Result<(), String>;
}

pub struct HttpRefresher {
    client: reqwest::Client,
}

impl HttpRefresher {
    pub fn new() -> Self {
        Self {
            client: reqwest::Client::builder()
                .timeout(std::time::Duration::from_secs(20))
                .redirect(reqwest::redirect::Policy::none())
                .build()
                .expect("build session client"),
        }
    }
}

impl Default for HttpRefresher {
    fn default() -> Self {
        Self::new()
    }
}

#[async_trait]
impl Refresher for HttpRefresher {
    async fn refresh(&self, origin: &Url, token: &str) -> Result<RotatedSession, RefreshFailure> {
        let url = origin
            .join("/auth/refresh")
            .map_err(|_| RefreshFailure::Transient("invalid refresh URL".into()))?;
        let response = self
            .client
            .post(url)
            .header("content-type", "application/json")
            .json(&serde_json::json!({ "refresh": token }))
            .send()
            .await
            .map_err(|err| RefreshFailure::Transient(format!("network error: {err}")))?;
        match response.status().as_u16() {
            200 => response.json::<RotatedSession>().await.map_err(|err| {
                RefreshFailure::Transient(format!("invalid refresh response: {err}"))
            }),
            401 | 403 => Err(RefreshFailure::Rejected),
            status => Err(RefreshFailure::Transient(format!(
                "refresh status {status}"
            ))),
        }
    }

    async fn logout(&self, origin: &Url, access: Option<&str>, all: bool) -> Result<(), String> {
        let Some(access) = access else {
            return Ok(());
        };
        let path = if all {
            "/auth/logout-all"
        } else {
            "/auth/logout"
        };
        let url = origin
            .join(path)
            .map_err(|_| "invalid logout URL".to_string())?;
        let _ = self
            .client
            .post(url)
            .header("authorization", format!("Bearer {access}"))
            .send()
            .await;
        Ok(())
    }
}

#[derive(Default)]
struct Inner {
    user: Option<SessionUser>,
    access: Option<String>,
    generation: u64,
}

#[derive(Clone)]
pub struct Session {
    inner: Arc<Mutex<Inner>>,
    gate: Arc<tokio::sync::Mutex<()>>,
    secrets: Arc<dyn SecretStore>,
    refresher: Arc<dyn Refresher>,
    origin: Arc<Mutex<Option<Url>>>,
    app: Arc<Mutex<Option<AppHandle>>>,
}

impl Session {
    pub fn new(
        origin: Arc<Mutex<Option<Url>>>,
        secrets: Arc<dyn SecretStore>,
        refresher: Arc<dyn Refresher>,
    ) -> Self {
        Self {
            inner: Arc::new(Mutex::new(Inner::default())),
            gate: Arc::new(tokio::sync::Mutex::new(())),
            secrets,
            refresher,
            origin,
            app: Arc::new(Mutex::new(None)),
        }
    }

    pub fn set_app(&self, app: AppHandle) {
        *self.app.lock().unwrap() = Some(app);
    }

    pub fn generation(&self) -> u64 {
        self.inner.lock().unwrap().generation
    }

    pub fn access(&self) -> Option<String> {
        self.inner.lock().unwrap().access.clone()
    }

    pub fn access_for(&self, url: &Url) -> Option<String> {
        let inner = self.inner.lock().unwrap();
        let origin = self.current_origin()?;
        if origin.origin() == url.origin() {
            inner.access.clone()
        } else {
            None
        }
    }

    pub fn user(&self) -> Option<SessionUser> {
        self.inner.lock().unwrap().user.clone()
    }

    pub fn has_stored_session(&self) -> bool {
        let Some(origin) = self.current_origin() else {
            return false;
        };
        self.active_record(&origin)
            .is_ok_and(|record| record.is_some())
    }

    pub fn status(&self) -> SessionStatus {
        let inner = self.inner.lock().unwrap();
        if inner.access.is_some() {
            SessionStatus {
                state: "authenticated",
                user: inner.user.clone(),
            }
        } else if inner.user.is_some() {
            SessionStatus {
                state: "offline",
                user: inner.user.clone(),
            }
        } else {
            SessionStatus {
                state: "anonymous",
                user: None,
            }
        }
    }

    fn current_origin(&self) -> Option<Url> {
        self.origin.lock().unwrap().clone()
    }

    /// Change the pinned origin and invalidate its in-memory session atomically.
    /// Stored secrets remain keyed by instance.
    pub fn set_origin(&self, origin: Url) -> bool {
        let mut inner = self.inner.lock().unwrap();
        let mut pinned = self.origin.lock().unwrap();
        if pinned.as_ref() == Some(&origin) {
            return false;
        }
        *pinned = Some(origin);
        inner.user = None;
        inner.access = None;
        inner.generation += 1;
        true
    }

    fn origin_generation(&self) -> (Option<Url>, u64) {
        let inner = self.inner.lock().unwrap();
        (self.current_origin(), inner.generation)
    }

    fn active_account(origin: &Url) -> String {
        format!("active|{}", origin.origin().ascii_serialization())
    }

    fn token_account(origin: &Url, user_id: i64) -> String {
        format!("token|{}|{user_id}", origin.origin().ascii_serialization())
    }

    fn active_record(&self, origin: &Url) -> Result<Option<StoredSession>, String> {
        let Some(raw_user) = self.secrets.get(&Self::active_account(origin))? else {
            return Ok(None);
        };
        let user_id: i64 = raw_user
            .parse()
            .map_err(|_| "stored session marker is invalid".to_string())?;
        let Some(raw) = self.secrets.get(&Self::token_account(origin, user_id))? else {
            return Ok(None);
        };
        serde_json::from_str::<StoredSession>(&raw)
            .map(Some)
            .map_err(|_| "stored session is invalid".to_string())
    }

    fn store_record(&self, origin: &Url, refresh: &str, user: &SessionUser) -> Result<(), String> {
        let record = StoredSession {
            refresh: refresh.to_string(),
            user_id: user.id,
            username: user.username.clone(),
        };
        let raw =
            serde_json::to_string(&record).map_err(|_| "could not encode session".to_string())?;
        self.secrets
            .set(&Self::token_account(origin, user.id), &raw)?;
        self.secrets
            .set(&Self::active_account(origin), &user.id.to_string())
    }

    fn delete_record(&self, origin: &Url, user: &SessionUser) {
        let _ = self.secrets.delete(&Self::token_account(origin, user.id));
        let _ = self.secrets.delete(&Self::active_account(origin));
    }

    fn emit(&self, state: &'static str) {
        let app = self.app.lock().unwrap().clone();
        if let Some(app) = app {
            let _ = app.emit(
                SESSION_EVENT,
                SessionEvent {
                    state,
                    user: self.user(),
                },
            );
        }
    }

    /// Store a session produced by a successful login, setup or OTP answer.
    pub async fn establish(
        &self,
        access: String,
        refresh: String,
        user: SessionUser,
    ) -> Result<SessionStatus, String> {
        let _gate = self.gate.lock().await;
        let mut inner = self.inner.lock().unwrap();
        let origin = self
            .current_origin()
            .ok_or("server URL is not configured")?;
        if access.is_empty() || refresh.is_empty() {
            return Err("session tokens are empty".into());
        }
        // A replaced account leaves no unreachable secret behind. Offline data
        // (cache and outbox) lives in a per-account database and is untouched.
        if let Ok(Some(previous)) = self.active_record(&origin) {
            if previous.user_id != user.id {
                let _ = self
                    .secrets
                    .delete(&Self::token_account(&origin, previous.user_id));
            }
        }
        self.store_record(&origin, &refresh, &user)?;
        inner.user = Some(user);
        inner.access = Some(access);
        inner.generation += 1;
        drop(inner);
        self.emit("signed_in");
        Ok(self.status())
    }

    /// Restore the stored session. Performs one refresh when a token exists and
    /// no access token is held yet. Offline keeps the token and returns the user.
    pub async fn restore(&self) -> SessionStatus {
        let _gate = self.gate.lock().await;
        {
            let inner = self.inner.lock().unwrap();
            if inner.access.is_some() {
                return SessionStatus {
                    state: "authenticated",
                    user: inner.user.clone(),
                };
            }
        }
        let (origin, generation) = self.origin_generation();
        let Some(origin) = origin else {
            return SessionStatus {
                state: "anonymous",
                user: None,
            };
        };
        let record = match self.active_record(&origin) {
            Ok(Some(record)) => record,
            Ok(None) => {
                return SessionStatus {
                    state: "anonymous",
                    user: None,
                }
            }
            Err(_) => {
                return SessionStatus {
                    state: "anonymous",
                    user: None,
                }
            }
        };
        let stored_user = SessionUser {
            id: record.user_id,
            username: record.username.clone(),
        };
        match self
            .refresh_from(origin, record, stored_user.clone(), generation)
            .await
        {
            Ok(status) => status,
            Err(RefreshFailure::Rejected) => SessionStatus {
                state: "anonymous",
                user: None,
            },
            Err(RefreshFailure::Transient(_)) => {
                let mut inner = self.inner.lock().unwrap();
                if inner.generation != generation {
                    drop(inner);
                    return self.status();
                }
                inner.user = Some(stored_user.clone());
                SessionStatus {
                    state: "offline",
                    user: Some(stored_user),
                }
            }
        }
    }

    /// Ensure an access token is available for the SSE owner.
    pub async fn ensure_access(&self) -> Result<(), RefreshFailure> {
        if self.access().is_some() {
            return Ok(());
        }
        let observed = self.generation();
        self.refresh(observed).await
    }

    /// Rotate the refresh token once, even when several windows ask at the same
    /// time. `observed` is the generation the caller saw before its 401; a newer
    /// access token produced meanwhile is returned without another rotation.
    pub async fn refresh(&self, observed: u64) -> Result<(), RefreshFailure> {
        let _gate = self.gate.lock().await;
        {
            let inner = self.inner.lock().unwrap();
            if inner.access.is_some() && inner.generation != observed {
                return Ok(());
            }
        }
        let (origin, generation) = self.origin_generation();
        let Some(origin) = origin else {
            return Err(RefreshFailure::Transient(
                "server URL is not configured".into(),
            ));
        };
        let record = self
            .active_record(&origin)
            .map_err(RefreshFailure::Transient)?
            .ok_or(RefreshFailure::Rejected)?;
        let user = SessionUser {
            id: record.user_id,
            username: record.username.clone(),
        };
        self.refresh_from(origin, record, user, generation)
            .await
            .map(|_| ())
    }

    async fn refresh_from(
        &self,
        origin: Url,
        record: StoredSession,
        user: SessionUser,
        generation: u64,
    ) -> Result<SessionStatus, RefreshFailure> {
        let rotated = self
            .refresher
            .refresh(&origin, &record.refresh)
            .await
            .map_err(|failure| match failure {
                RefreshFailure::Transient(message) => RefreshFailure::Transient(message),
                RefreshFailure::Rejected => {
                    self.delete_record(&origin, &user);
                    let mut inner = self.inner.lock().unwrap();
                    if inner.generation != generation {
                        return RefreshFailure::Rejected;
                    }
                    inner.user = None;
                    inner.access = None;
                    inner.generation += 1;
                    drop(inner);
                    self.emit("expired");
                    RefreshFailure::Rejected
                }
            })?;
        let next_user = rotated.user.unwrap_or(user);
        if let Some(refresh) = rotated.refresh.as_deref() {
            self.store_record(&origin, refresh, &next_user)
                .map_err(RefreshFailure::Transient)?;
        }
        let mut inner = self.inner.lock().unwrap();
        if inner.generation != generation {
            return Err(RefreshFailure::Rejected);
        }
        inner.user = Some(next_user);
        inner.access = Some(rotated.access);
        inner.generation += 1;
        drop(inner);
        self.emit("rotated");
        Ok(self.status())
    }

    /// Revoke the server session (best effort) and delete the stored token.
    pub async fn logout(&self, all: bool) -> Result<(), String> {
        let _gate = self.gate.lock().await;
        let Some(origin) = self.current_origin() else {
            self.clear_local();
            return Ok(());
        };
        let access = self.access();
        let user = self.user();
        let _ = self.refresher.logout(&origin, access.as_deref(), all).await;
        if let Some(user) = user {
            self.delete_record(&origin, &user);
        } else if let Ok(Some(record)) = self.active_record(&origin) {
            let stored = SessionUser {
                id: record.user_id,
                username: record.username,
            };
            self.delete_record(&origin, &stored);
        }
        self.clear_local();
        Ok(())
    }

    fn clear_local(&self) {
        let mut inner = self.inner.lock().unwrap();
        inner.user = None;
        inner.access = None;
        inner.generation += 1;
        drop(inner);
        self.emit("signed_out");
    }
}

#[derive(Clone, Debug, Serialize, Deserialize)]
struct StoredSession {
    refresh: String,
    user_id: i64,
    username: String,
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    struct CountingRefresher {
        calls: AtomicUsize,
        outcome: Mutex<Result<RotatedSession, RefreshFailure>>,
        delay: Duration,
    }

    impl CountingRefresher {
        fn new(outcome: Result<RotatedSession, RefreshFailure>, delay: Duration) -> Self {
            Self {
                calls: AtomicUsize::new(0),
                outcome: Mutex::new(outcome),
                delay,
            }
        }
    }

    #[async_trait]
    impl Refresher for CountingRefresher {
        async fn refresh(
            &self,
            _origin: &Url,
            _token: &str,
        ) -> Result<RotatedSession, RefreshFailure> {
            self.calls.fetch_add(1, Ordering::SeqCst);
            tokio::time::sleep(self.delay).await;
            self.outcome.lock().unwrap().clone()
        }

        async fn logout(
            &self,
            _origin: &Url,
            _access: Option<&str>,
            _all: bool,
        ) -> Result<(), String> {
            Ok(())
        }
    }

    fn session_with(refresher: Arc<CountingRefresher>, secrets: Arc<MemorySecretStore>) -> Session {
        let origin = Arc::new(Mutex::new(Some(
            Url::parse("https://todo.example.com").unwrap(),
        )));
        Session::new(origin, secrets as Arc<dyn SecretStore>, refresher)
    }

    #[tokio::test]
    async fn switching_instances_discards_an_in_flight_restore() {
        for outcome in [
            Ok(rotated()),
            Err(RefreshFailure::Transient("offline".into())),
            Err(RefreshFailure::Rejected),
        ] {
            let secrets = Arc::new(MemorySecretStore::new());
            let refresher = Arc::new(CountingRefresher::new(outcome, Duration::from_millis(10)));
            let session = session_with(Arc::clone(&refresher), secrets);
            let origin = session.current_origin().unwrap();
            session
                .store_record(&origin, "refresh-1", &rotated().user.unwrap())
                .unwrap();
            let restore = session.restore();
            let switch = async {
                while refresher.calls.load(Ordering::SeqCst) == 0 {
                    tokio::task::yield_now().await;
                }
                session.set_origin(Url::parse("https://two.example.com").unwrap());
            };
            let (status, ()) = tokio::join!(restore, switch);
            assert_eq!(status.state, "anonymous");
            assert_eq!(session.status().state, "anonymous");
            assert!(session.access().is_none());
        }
    }

    fn rotated() -> RotatedSession {
        RotatedSession {
            access: "access-2".into(),
            refresh: Some("refresh-2".into()),
            user: Some(SessionUser {
                id: 7,
                username: "admin".into(),
            }),
        }
    }

    #[tokio::test]
    async fn establish_persists_the_refresh_token_by_instance_and_user() {
        let secrets = Arc::new(MemorySecretStore::new());
        let refresher = Arc::new(CountingRefresher::new(Ok(rotated()), Duration::ZERO));
        let session = session_with(refresher, Arc::clone(&secrets));
        session
            .establish(
                "access-1".into(),
                "refresh-1".into(),
                SessionUser {
                    id: 7,
                    username: "admin".into(),
                },
            )
            .await
            .unwrap();

        assert_eq!(session.access().as_deref(), Some("access-1"));
        let active = secrets.get("active|https://todo.example.com").unwrap();
        assert_eq!(active.as_deref(), Some("7"));
        let stored = secrets
            .get("token|https://todo.example.com|7")
            .unwrap()
            .unwrap();
        assert!(stored.contains("refresh-1"));
    }

    #[tokio::test]
    async fn restore_without_a_stored_session_is_anonymous() {
        let refresher = Arc::new(CountingRefresher::new(Ok(rotated()), Duration::ZERO));
        let session = session_with(refresher, Arc::new(MemorySecretStore::new()));
        let status = session.restore().await;
        assert_eq!(status.state, "anonymous");
    }

    #[tokio::test]
    async fn concurrent_refresh_rotates_once() {
        let secrets = Arc::new(MemorySecretStore::new());
        let refresher = Arc::new(CountingRefresher::new(
            Ok(rotated()),
            Duration::from_millis(30),
        ));
        let session = session_with(Arc::clone(&refresher), Arc::clone(&secrets));
        session
            .establish(
                "access-1".into(),
                "refresh-1".into(),
                SessionUser {
                    id: 7,
                    username: "admin".into(),
                },
            )
            .await
            .unwrap();
        // Force the access token away as if it had expired, keeping the record.
        {
            let mut inner = session.inner.lock().unwrap();
            inner.access = None;
        }
        let observed = session.generation();
        let (first, second, third) = tokio::join!(
            session.refresh(observed),
            session.refresh(observed),
            session.refresh(observed)
        );
        assert!(first.is_ok());
        assert!(second.is_ok());
        assert!(third.is_ok());
        assert_eq!(refresher.calls.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn a_rejected_refresh_deletes_the_token_and_reports_expired() {
        let secrets = Arc::new(MemorySecretStore::new());
        let refresher = Arc::new(CountingRefresher::new(
            Err(RefreshFailure::Rejected),
            Duration::ZERO,
        ));
        let session = session_with(Arc::clone(&refresher), Arc::clone(&secrets));
        session
            .establish(
                "access-1".into(),
                "refresh-1".into(),
                SessionUser {
                    id: 7,
                    username: "admin".into(),
                },
            )
            .await
            .unwrap();
        {
            let mut inner = session.inner.lock().unwrap();
            inner.access = None;
        }
        let result = session.refresh(session.generation()).await;
        assert_eq!(result, Err(RefreshFailure::Rejected));
        assert!(secrets
            .get("token|https://todo.example.com|7")
            .unwrap()
            .is_none());
        assert!(secrets
            .get("active|https://todo.example.com")
            .unwrap()
            .is_none());
        assert_eq!(session.status().state, "anonymous");
    }

    #[tokio::test]
    async fn an_unreachable_server_keeps_the_token_and_restores_offline() {
        let secrets = Arc::new(MemorySecretStore::new());
        let refresher = Arc::new(CountingRefresher::new(
            Err(RefreshFailure::Transient("offline".into())),
            Duration::ZERO,
        ));
        let session = session_with(Arc::clone(&refresher), Arc::clone(&secrets));
        session
            .establish(
                "access-1".into(),
                "refresh-1".into(),
                SessionUser {
                    id: 7,
                    username: "admin".into(),
                },
            )
            .await
            .unwrap();
        {
            let mut inner = session.inner.lock().unwrap();
            inner.access = None;
            inner.user = None;
        }
        let status = session.restore().await;
        assert_eq!(status.state, "offline");
        assert_eq!(
            status.user,
            Some(SessionUser {
                id: 7,
                username: "admin".into()
            })
        );
        assert!(secrets
            .get("token|https://todo.example.com|7")
            .unwrap()
            .is_some());
    }

    #[tokio::test]
    async fn tokens_are_isolated_per_instance_and_user() {
        let secrets = Arc::new(MemorySecretStore::new());
        let refresher = Arc::new(CountingRefresher::new(Ok(rotated()), Duration::ZERO));
        let origin = Arc::new(Mutex::new(Some(
            Url::parse("https://one.example.com").unwrap(),
        )));
        let session = Session::new(
            Arc::clone(&origin),
            Arc::clone(&secrets) as Arc<dyn SecretStore>,
            refresher,
        );
        session
            .establish(
                "a".into(),
                "r-one".into(),
                SessionUser {
                    id: 1,
                    username: "one".into(),
                },
            )
            .await
            .unwrap();
        session.set_origin(Url::parse("https://two.example.com").unwrap());
        session
            .establish(
                "b".into(),
                "r-two".into(),
                SessionUser {
                    id: 2,
                    username: "two".into(),
                },
            )
            .await
            .unwrap();
        let first = Url::parse("https://one.example.com/api/config").unwrap();
        let second = Url::parse("https://two.example.com/api/config").unwrap();
        assert!(session.access_for(&first).is_none());
        assert_eq!(session.access_for(&second).as_deref(), Some("b"));
        assert!(secrets
            .get("token|https://one.example.com|1")
            .unwrap()
            .unwrap()
            .contains("r-one"));
        assert!(secrets
            .get("token|https://two.example.com|2")
            .unwrap()
            .unwrap()
            .contains("r-two"));
    }
}
