//! The single server-sent-events owner for the desktop shell.
//!
//! One Rust task holds the stream for the whole app, so a second window (the
//! Quick Add panel) attaches to the same connection instead of opening another
//! one. The task survives the main window being closed for as long as the app
//! process runs. It issues its own ticket with the session access token and
//! reconnects with the same backoff, health and liveness rules the browser
//! client uses.
//!
//! Every window receives the parsed blocks as the `desktop-events` event. The
//! owner uses `streamId = OWNER_STREAM_ID`, which never collides with the
//! ad-hoc probe streams opened by `desktop_events_open`.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use futures_util::StreamExt;
use serde::{Deserialize, Serialize};
use tauri::AppHandle;
use url::Url;

use crate::session::{RefreshFailure, Session};
use crate::{emit, emit_block};

/// Exactly representable as a JavaScript number, unlike `u64::MAX`.
pub const OWNER_STREAM_ID: u64 = u32::MAX as u64;
const RECONNECT_BACKOFF_MS: [u64; 6] = [1_000, 2_000, 4_000, 8_000, 15_000, 30_000];
const HEALTHY_AFTER: Duration = Duration::from_secs(10);
const LIVENESS_TIMEOUT: Duration = Duration::from_secs(70);

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct OwnerStatus {
    pub stream_id: u64,
    pub connected: bool,
    /// Milliseconds since the current coverage gap started, when there is one.
    pub gap_since: Option<u64>,
}

#[derive(Clone)]
struct RestartParts {
    app: AppHandle,
    origin: Arc<Mutex<Option<Url>>>,
    client: reqwest::Client,
    session: Session,
}

#[derive(Default)]
pub struct EventOwner {
    task: Mutex<Option<tauri::async_runtime::JoinHandle<()>>>,
    parts: Mutex<Option<RestartParts>>,
    running: Arc<AtomicBool>,
    connected: Arc<AtomicBool>,
    run_id: Arc<AtomicU64>,
    gap_since: Arc<Mutex<Option<u64>>>,
}

#[derive(Deserialize)]
struct TicketResponse {
    ticket: String,
}

fn now_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis() as u64)
        .unwrap_or(0)
}

impl EventOwner {
    pub fn status(&self) -> OwnerStatus {
        OwnerStatus {
            stream_id: OWNER_STREAM_ID,
            connected: self.connected.load(Ordering::SeqCst),
            gap_since: *self.gap_since.lock().unwrap(),
        }
    }

    /// Start the owner unless it is already running. Idempotent: every window
    /// that asks gets the same status and no second server connection.
    pub fn start(
        &self,
        app: AppHandle,
        origin: Arc<Mutex<Option<Url>>>,
        client: reqwest::Client,
        session: Session,
    ) -> OwnerStatus {
        let parts = RestartParts {
            app,
            origin,
            client,
            session,
        };
        *self.parts.lock().unwrap() = Some(parts.clone());
        if self.running.swap(true, Ordering::SeqCst) {
            return self.status();
        }
        self.spawn(parts);
        self.status()
    }

    /// Stop the owner for good (logout or app shutdown). Closing one window must
    /// not call this.
    pub fn stop(&self) {
        self.running.store(false, Ordering::SeqCst);
        self.run_id.fetch_add(1, Ordering::SeqCst);
        if let Some(task) = self.task.lock().unwrap().take() {
            task.abort();
        }
        self.connected.store(false, Ordering::SeqCst);
        *self.gap_since.lock().unwrap() = None;
    }

    /// Reconnect now. `force` drops a stream that still looks open, which is what
    /// a wake from a long sleep needs.
    pub fn resume(&self, force: bool) -> OwnerStatus {
        if !force && self.connected.load(Ordering::SeqCst) {
            return self.status();
        }
        let Some(parts) = self.parts.lock().unwrap().clone() else {
            return self.status();
        };
        self.run_id.fetch_add(1, Ordering::SeqCst);
        if let Some(task) = self.task.lock().unwrap().take() {
            task.abort();
        }
        self.connected.store(false, Ordering::SeqCst);
        {
            let mut gap = self.gap_since.lock().unwrap();
            if gap.is_none() {
                *gap = Some(now_ms());
            }
        }
        self.running.store(true, Ordering::SeqCst);
        self.spawn(parts);
        self.status()
    }

    fn spawn(&self, parts: RestartParts) {
        let run_id = self.run_id.fetch_add(1, Ordering::SeqCst) + 1;
        let running = Arc::clone(&self.running);
        let connected = Arc::clone(&self.connected);
        let gap_since = Arc::clone(&self.gap_since);
        let run_id_ref = Arc::clone(&self.run_id);
        let task = tauri::async_runtime::spawn(async move {
            let mut attempt = 0usize;
            while running.load(Ordering::SeqCst) && run_id_ref.load(Ordering::SeqCst) == run_id {
                let started = Instant::now();
                let outcome = connect_once(
                    &parts.app,
                    &parts.origin,
                    &parts.client,
                    &parts.session,
                    &connected,
                    &gap_since,
                )
                .await;
                connected.store(false, Ordering::SeqCst);
                {
                    let mut gap = gap_since.lock().unwrap();
                    if gap.is_none() {
                        *gap = Some(now_ms());
                    }
                }
                match outcome {
                    Ok(()) => emit(&parts.app, OWNER_STREAM_ID, "end", None, None, None),
                    Err(StopReason::NoSession) => {
                        emit(&parts.app, OWNER_STREAM_ID, "end", None, None, None);
                        running.store(false, Ordering::SeqCst);
                        break;
                    }
                    Err(StopReason::Transient(message)) => {
                        emit(
                            &parts.app,
                            OWNER_STREAM_ID,
                            "error",
                            None,
                            None,
                            Some(message),
                        );
                        emit(&parts.app, OWNER_STREAM_ID, "end", None, None, None);
                    }
                }
                if started.elapsed() >= HEALTHY_AFTER {
                    attempt = 0;
                }
                let delay = RECONNECT_BACKOFF_MS[attempt.min(RECONNECT_BACKOFF_MS.len() - 1)];
                attempt += 1;
                tokio::time::sleep(Duration::from_millis(delay)).await;
            }
            running.store(false, Ordering::SeqCst);
        });
        *self.task.lock().unwrap() = Some(task);
    }
}

enum StopReason {
    NoSession,
    Transient(String),
}

/// Open one stream and forward blocks until it ends or the liveness watchdog
/// fires.
async fn connect_once(
    app: &AppHandle,
    origin: &Arc<Mutex<Option<Url>>>,
    client: &reqwest::Client,
    session: &Session,
    connected: &Arc<AtomicBool>,
    gap_since: &Arc<Mutex<Option<u64>>>,
) -> Result<(), StopReason> {
    if let Err(failure) = session.ensure_access().await {
        return match failure {
            RefreshFailure::Rejected => Err(StopReason::NoSession),
            RefreshFailure::Transient(message) => Err(StopReason::Transient(message)),
        };
    }
    let origin = origin
        .lock()
        .unwrap()
        .clone()
        .ok_or_else(|| StopReason::Transient("server URL is not configured".into()))?;

    let ticket = issue_ticket(client, &origin, session, false).await?;
    match open_stream(client, &origin, &ticket).await {
        Ok(response) => {
            after_open(app, connected, gap_since);
            read_blocks(app, response).await;
            Ok(())
        }
        Err(StopReason::NoSession) => {
            // A 401 on the stream means the access token aged out between the
            // ticket and the GET; rotate once and retry the whole handshake.
            if session.refresh(session.generation()).await.is_err() {
                return Err(StopReason::NoSession);
            }
            let ticket = issue_ticket(client, &origin, session, true).await?;
            let response = open_stream(client, &origin, &ticket).await?;
            after_open(app, connected, gap_since);
            read_blocks(app, response).await;
            Ok(())
        }
        Err(other) => Err(other),
    }
}

fn after_open(app: &AppHandle, connected: &Arc<AtomicBool>, gap_since: &Arc<Mutex<Option<u64>>>) {
    connected.store(true, Ordering::SeqCst);
    *gap_since.lock().unwrap() = None;
    emit(app, OWNER_STREAM_ID, "open", None, None, None);
}

async fn open_stream(
    client: &reqwest::Client,
    origin: &Url,
    ticket: &str,
) -> Result<reqwest::Response, StopReason> {
    let query: String = url::form_urlencoded::byte_serialize(ticket.as_bytes()).collect();
    let url = origin
        .join(&format!("/api/v1/events?ticket={query}"))
        .map_err(|_| StopReason::Transient("invalid events URL".into()))?;
    let response = client
        .get(url)
        .header("accept", "text/event-stream")
        .send()
        .await
        .map_err(|err| StopReason::Transient(format!("network error: {err}")))?;
    if response.status().as_u16() == 401 {
        return Err(StopReason::NoSession);
    }
    if !response.status().is_success() {
        return Err(StopReason::Transient(format!(
            "events status {}",
            response.status().as_u16()
        )));
    }
    Ok(response)
}

async fn issue_ticket(
    client: &reqwest::Client,
    origin: &Url,
    session: &Session,
    force_refresh: bool,
) -> Result<String, StopReason> {
    if (force_refresh || session.access().is_none())
        && session.refresh(session.generation()).await.is_err()
    {
        return Err(StopReason::NoSession);
    }
    let Some(access) = session.access() else {
        return Err(StopReason::NoSession);
    };
    let url = origin
        .join("/api/v1/events/ticket")
        .map_err(|_| StopReason::Transient("invalid ticket URL".into()))?;
    let response = client
        .post(url)
        .header("authorization", format!("Bearer {access}"))
        .header("content-type", "application/json")
        .body("{}")
        .send()
        .await
        .map_err(|err| StopReason::Transient(format!("network error: {err}")))?;
    if response.status().as_u16() == 401 {
        return Err(StopReason::NoSession);
    }
    if !response.status().is_success() {
        return Err(StopReason::Transient(format!(
            "ticket status {}",
            response.status().as_u16()
        )));
    }
    response
        .json::<TicketResponse>()
        .await
        .map(|ticket| ticket.ticket)
        .map_err(|err| StopReason::Transient(format!("invalid ticket response: {err}")))
}

async fn read_blocks(app: &AppHandle, response: reqwest::Response) {
    let mut stream = response.bytes_stream();
    let mut buffer = String::new();
    loop {
        match tokio::time::timeout(LIVENESS_TIMEOUT, stream.next()).await {
            Ok(None) => return,
            Ok(Some(Err(err))) => {
                emit(
                    app,
                    OWNER_STREAM_ID,
                    "error",
                    None,
                    None,
                    Some(err.to_string()),
                );
                return;
            }
            Ok(Some(Ok(chunk))) => {
                buffer.push_str(&String::from_utf8_lossy(&chunk));
                while let Some(index) = buffer.find("\n\n") {
                    let block: String = buffer.drain(..index + 2).collect();
                    emit_block(app, OWNER_STREAM_ID, &block);
                }
            }
            Err(_) => {
                emit(
                    app,
                    OWNER_STREAM_ID,
                    "error",
                    None,
                    None,
                    Some("heartbeat timed out".into()),
                );
                return;
            }
        }
    }
}
