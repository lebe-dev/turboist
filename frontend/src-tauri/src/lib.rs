use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::StreamExt;
use serde::{Deserialize, Serialize};
use tauri::menu::{AboutMetadata, Menu, MenuItem, MenuItemKind, PredefinedMenuItem};
use tauri::{Emitter, Manager, State};
use url::Url;

mod events_owner;
mod quick_add;
mod session;
mod share;
mod shortcuts;
mod sse;
mod updater;
mod window_chrome;

use events_owner::{EventOwner, OwnerStatus};
use quick_add::QuickAdd;
use session::{KeychainSecretStore, Session, SessionStatus, SessionUser};

const ALLOWED_METHODS: [&str; 5] = ["GET", "POST", "PUT", "PATCH", "DELETE"];
const ALLOWED_REQUEST_HEADERS: [&str; 7] = [
    "accept",
    "authorization",
    "content-type",
    "idempotency-key",
    "if-match",
    "if-none-match",
    "x-client-origin",
];

/// Endpoints that authenticate without the session access token. A 401 from
/// them must never trigger a refresh attempt.
const AUTH_ENTRYPOINTS: [&str; 4] = [
    "/auth/login",
    "/auth/setup",
    "/auth/login/otp",
    "/auth/refresh",
];

/// Network access for the desktop shell.
///
/// The webview never talks to the instance directly: it has its own local
/// origin and no CORS relationship with the server. Every request goes through
/// these commands, which are pinned to one confirmed HTTPS origin and cannot be
/// pointed at any other host.
struct Transport {
    origin: Arc<Mutex<Option<Url>>>,
    streams: Mutex<HashMap<u64, tauri::async_runtime::JoinHandle<()>>>,
    next_stream: AtomicU64,
    client: reqwest::Client,
    stream_client: reqwest::Client,
}

impl Transport {
    fn new() -> Self {
        let client = reqwest::Client::builder()
            .timeout(Duration::from_secs(30))
            .redirect(reqwest::redirect::Policy::none())
            .build()
            .expect("build http client");
        let stream_client = reqwest::Client::builder()
            .connect_timeout(Duration::from_secs(15))
            .redirect(reqwest::redirect::Policy::none())
            .build()
            .expect("build stream client");
        Self {
            origin: Arc::new(Mutex::new(None)),
            streams: Mutex::new(HashMap::new()),
            next_stream: AtomicU64::new(0),
            client,
            stream_client,
        }
    }
}

#[derive(Deserialize)]
struct DesktopRequest {
    method: String,
    path: String,
    #[serde(default)]
    headers: HashMap<String, String>,
    body: Option<String>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct DesktopResponse {
    status: u16,
    headers: HashMap<String, String>,
    body: String,
}

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct StreamEvent {
    stream_id: u64,
    kind: &'static str,
    event: Option<String>,
    id: Option<String>,
    data: Option<String>,
}

fn parse_origin(raw: &str) -> Result<Url, String> {
    let url = Url::parse(raw.trim()).map_err(|_| "invalid server URL".to_string())?;
    if url.scheme() != "https" {
        return Err("server URL must use https".into());
    }
    if url.host_str().is_none() {
        return Err("server URL has no host".into());
    }
    if !url.username().is_empty() || url.password().is_some() {
        return Err("server URL must not carry credentials".into());
    }
    if !matches!(url.path(), "" | "/") || url.query().is_some() || url.fragment().is_some() {
        return Err("server URL must be a bare origin".into());
    }
    Ok(url)
}

/// Resolve a request path against the configured origin and refuse anything
/// that would leave it.
fn resolve(state: &Transport, path: &str) -> Result<Url, String> {
    if !path.starts_with('/') || path.starts_with("//") {
        return Err("request path must start with a single '/'".into());
    }
    let origin = state
        .origin
        .lock()
        .unwrap()
        .clone()
        .ok_or("server URL is not configured")?;
    let url = origin
        .join(path)
        .map_err(|_| "invalid request path".to_string())?;
    let same_origin = url.scheme() == origin.scheme()
        && url.host_str() == origin.host_str()
        && url.port_or_known_default() == origin.port_or_known_default();
    if !same_origin {
        return Err("request escapes the configured server".into());
    }
    Ok(url)
}

#[tauri::command]
fn desktop_set_api_origin(
    session: State<'_, Session>,
    events: State<'_, EventOwner>,
    origin: String,
) -> Result<String, String> {
    let url = parse_origin(&origin)?;
    let canonical = url.origin().ascii_serialization();
    if session.set_origin(url) {
        events.stop();
    }
    Ok(canonical)
}

/// Host OS details reported with desktop telemetry.
#[derive(Serialize)]
struct SystemInfo {
    os: &'static str,
    version: String,
    arch: &'static str,
}

#[tauri::command]
fn desktop_system_info() -> SystemInfo {
    SystemInfo {
        os: os_display_name(std::env::consts::OS),
        version: os_version(),
        arch: arch_display_name(std::env::consts::ARCH),
    }
}

fn os_display_name(os: &str) -> &'static str {
    match os {
        "macos" => "macOS",
        "ios" => "iOS",
        "linux" => "Linux",
        "windows" => "Windows",
        _ => "Unknown",
    }
}

fn arch_display_name(arch: &str) -> &'static str {
    match arch {
        "aarch64" => "arm64",
        "x86_64" => "x86_64",
        "x86" => "x86",
        _ => "unknown",
    }
}

#[cfg(target_os = "macos")]
fn os_version() -> String {
    std::process::Command::new("/usr/bin/sw_vers")
        .arg("-productVersion")
        .output()
        .ok()
        .filter(|out| out.status.success())
        .map(|out| String::from_utf8_lossy(&out.stdout).trim().to_string())
        .filter(|version| !version.is_empty())
        .unwrap_or_default()
}

#[cfg(not(target_os = "macos"))]
fn os_version() -> String {
    String::new()
}

fn is_auth_entrypoint(path: &str) -> bool {
    let path = path.split('?').next().unwrap_or(path);
    AUTH_ENTRYPOINTS.contains(&path)
}

/// One wire attempt. The session access token overrides whatever the webview
/// supplied, so no window ever holds or forwards a bearer token.
async fn send_once(
    state: &Transport,
    session: &Session,
    request: &DesktopRequest,
    url: &Url,
) -> Result<DesktopResponse, String> {
    let method = request.method.to_uppercase();
    if !ALLOWED_METHODS.contains(&method.as_str()) {
        return Err(format!("method not allowed: {method}"));
    }
    let access = session.access_for(url);
    let method = reqwest::Method::from_bytes(method.as_bytes()).map_err(|_| "invalid method")?;
    let mut req = state.client.request(method, url.clone());
    for (name, value) in &request.headers {
        let name = name.to_ascii_lowercase();
        if !ALLOWED_REQUEST_HEADERS.contains(&name.as_str()) {
            return Err(format!("header not allowed: {name}"));
        }
        if name == "authorization" && access.is_some() {
            continue;
        }
        req = req.header(name, value);
    }
    if let Some(access) = access {
        req = req.header("authorization", format!("Bearer {access}"));
    }
    if let Some(body) = &request.body {
        req = req.body(body.clone());
    }
    let resp = req
        .send()
        .await
        .map_err(|e| format!("network error: {e}"))?;
    let status = resp.status().as_u16();
    let mut headers = HashMap::new();
    for (name, value) in resp.headers() {
        if matches!(
            name.as_str(),
            "content-type" | "etag" | "cache-control" | "location"
        ) {
            headers.insert(
                name.as_str().to_string(),
                value.to_str().unwrap_or_default().to_string(),
            );
        }
    }
    let body = resp.text().await.map_err(|e| format!("read body: {e}"))?;
    Ok(DesktopResponse {
        status,
        headers,
        body,
    })
}

#[tauri::command]
async fn desktop_request(
    state: State<'_, Transport>,
    session: State<'_, Session>,
    request: DesktopRequest,
) -> Result<DesktopResponse, String> {
    let url = resolve(&state, &request.path)?;
    let observed = session.generation();
    let response = send_once(&state, &session, &request, &url).await?;
    // An aged-out access token is rotated once by the session owner, so the
    // webview never needs a refresh path of its own. Login-shaped endpoints are
    // exempt: their 401 is a real credential failure.
    if response.status == 401
        && !is_auth_entrypoint(&request.path)
        && resolve(&state, &request.path).as_ref() == Ok(&url)
        && session.has_stored_session()
        && session.refresh(observed).await.is_ok()
        && session.access_for(&url).is_some()
    {
        return send_once(&state, &session, &request, &url).await;
    }
    Ok(response)
}

/// Open a server-sent event stream. Events are forwarded to the webview as
/// `desktop-events` payloads; the stream itself lives in Rust so it is not
/// subject to the webview's origin rules.
#[tauri::command]
fn desktop_events_open(
    app: tauri::AppHandle,
    state: State<'_, Transport>,
    path: String,
) -> Result<u64, String> {
    let url = resolve(&state, &path)?;
    let stream_id = state.next_stream.fetch_add(1, Ordering::SeqCst) + 1;
    let client = state.stream_client.clone();

    let handle = tauri::async_runtime::spawn(async move {
        emit(&app, stream_id, "open", None, None, None);
        let response = match client
            .get(url)
            .header("accept", "text/event-stream")
            .send()
            .await
        {
            Ok(response) => response,
            Err(err) => {
                emit(&app, stream_id, "error", None, None, Some(err.to_string()));
                return;
            }
        };
        if !response.status().is_success() {
            emit(
                &app,
                stream_id,
                "error",
                None,
                None,
                Some(format!("status {}", response.status().as_u16())),
            );
            return;
        }

        let mut stream = response.bytes_stream();
        let mut blocks = sse::SseBlocks::default();
        while let Some(chunk) = stream.next().await {
            let chunk = match chunk {
                Ok(chunk) => chunk,
                Err(err) => {
                    emit(&app, stream_id, "error", None, None, Some(err.to_string()));
                    return;
                }
            };
            blocks.push(&chunk, |block| emit_block(&app, stream_id, block));
        }
        emit(&app, stream_id, "end", None, None, None);
    });

    state.streams.lock().unwrap().insert(stream_id, handle);
    Ok(stream_id)
}

#[tauri::command]
fn desktop_events_close(state: State<'_, Transport>, stream_id: u64) -> Result<(), String> {
    if let Some(handle) = state.streams.lock().unwrap().remove(&stream_id) {
        handle.abort();
    }
    Ok(())
}

#[tauri::command]
async fn desktop_session_status(session: State<'_, Session>) -> Result<SessionStatus, String> {
    Ok(session.status())
}

/// Load the stored session and rotate once when needed. Offline keeps the
/// Keychain token and answers `offline` with the stored user.
#[tauri::command]
async fn desktop_session_restore(session: State<'_, Session>) -> Result<SessionStatus, String> {
    Ok(session.restore().await)
}

/// Hand a login, setup or OTP answer to the session owner. The refresh token
/// leaves the webview here and is never read back into it.
#[tauri::command]
async fn desktop_session_establish(
    session: State<'_, Session>,
    access: String,
    refresh: String,
    user: SessionUser,
) -> Result<SessionStatus, String> {
    session.establish(access, refresh, user).await
}

/// Revoke the session (single or all sessions) and delete the stored token.
#[tauri::command]
async fn desktop_session_logout(
    session: State<'_, Session>,
    events: State<'_, EventOwner>,
    all: bool,
) -> Result<(), String> {
    events.stop();
    session.logout(all).await
}

/// Start the single app-wide event stream. Idempotent across windows.
#[tauri::command]
fn desktop_events_owner_start(
    app: tauri::AppHandle,
    transport: State<'_, Transport>,
    session: State<'_, Session>,
    owner: State<'_, EventOwner>,
) -> OwnerStatus {
    owner.start(
        app,
        Arc::clone(&transport.origin),
        transport.stream_client.clone(),
        session.inner().clone(),
    )
}

#[tauri::command]
fn desktop_events_owner_status(owner: State<'_, EventOwner>) -> OwnerStatus {
    owner.status()
}

/// Reconnect now. `force` drops a stream that still looks open after a wake.
#[tauri::command]
fn desktop_events_owner_resume(owner: State<'_, EventOwner>, force: bool) -> OwnerStatus {
    owner.resume(force)
}

#[tauri::command]
fn desktop_events_owner_stop(owner: State<'_, EventOwner>) -> OwnerStatus {
    owner.stop();
    owner.status()
}

/// Claims envelopes produced by the Share extension and returns everything the
/// UI still has to accept. A claimed envelope stays here until it is
/// acknowledged or released, so a panel that attached its listener late still
/// receives it.
#[tauri::command]
fn desktop_share_take_pending(
    inbox: State<'_, share::ShareInbox>,
    limit: Option<usize>,
) -> Result<Vec<share::SharedDraftEnvelope>, String> {
    inbox.claim_pending(limit.unwrap_or(16).clamp(1, 64))?;
    Ok(inbox.snapshot())
}

#[tauri::command]
fn desktop_share_acknowledge(
    identifier: String,
    inbox: State<'_, share::ShareInbox>,
) -> Result<(), String> {
    inbox.finish(&identifier, share::acknowledge)
}

#[tauri::command]
fn desktop_share_release(
    identifier: String,
    inbox: State<'_, share::ShareInbox>,
) -> Result<(), String> {
    inbox.finish(&identifier, share::release)
}

#[tauri::command]
fn desktop_share_pending() -> Result<Vec<String>, String> {
    share::pending_identifiers()
}

fn emit(
    app: &tauri::AppHandle,
    stream_id: u64,
    kind: &'static str,
    event: Option<String>,
    id: Option<String>,
    data: Option<String>,
) {
    let _ = app.emit(
        "desktop-events",
        StreamEvent {
            stream_id,
            kind,
            event,
            id,
            data,
        },
    );
}

/// One framed SSE block split into the fields the webview consumes.
struct ParsedBlock {
    kind: &'static str,
    event: Option<String>,
    id: Option<String>,
    data: Option<String>,
}

/// A block is either a heartbeat comment or a named message. Field values follow
/// the SSE framing rules; multiple `data:` lines join with a newline.
fn parse_block(block: &str) -> ParsedBlock {
    let mut event = None;
    let mut id = None;
    let mut data: Vec<String> = Vec::new();
    let mut is_comment = true;
    for line in block.lines() {
        if line.is_empty() {
            continue;
        }
        if let Some(rest) = line.strip_prefix(':') {
            data.push(rest.trim().to_string());
            continue;
        }
        is_comment = false;
        if let Some(rest) = line.strip_prefix("event:") {
            event = Some(rest.trim().to_string());
        } else if let Some(rest) = line.strip_prefix("id:") {
            id = Some(rest.trim().to_string());
        } else if let Some(rest) = line.strip_prefix("data:") {
            data.push(rest.trim_start().to_string());
        }
    }
    ParsedBlock {
        kind: if is_comment { "comment" } else { "message" },
        event,
        id,
        data: if data.is_empty() {
            None
        } else {
            Some(data.join("\n"))
        },
    }
}

pub(crate) fn emit_block(app: &tauri::AppHandle, stream_id: u64, block: &str) {
    let parsed = parse_block(block);
    emit(
        app,
        stream_id,
        parsed.kind,
        parsed.event,
        parsed.id,
        parsed.data,
    );
}

#[tauri::command]
async fn desktop_open_external_url(url: String) -> Result<(), String> {
    let url = Url::parse(&url).map_err(|_| "invalid external URL".to_string())?;
    if !matches!(url.scheme(), "http" | "https") {
        return Err("only HTTP and HTTPS URLs can be opened".into());
    }

    tauri::async_runtime::spawn_blocking(move || {
        let status = std::process::Command::new("/usr/bin/open")
            .arg(url.as_str())
            .status()
            .map_err(|error| format!("could not launch the default browser: {error}"))?;
        if status.success() {
            Ok(())
        } else {
            Err(format!("could not open external URL: {status}"))
        }
    })
    .await
    .map_err(|error| error.to_string())?
}

/// The native About panel. A `tauri dev` executable has no bundle, so the
/// default menu cannot show the product version or the app icon; the app menu
/// carries both explicitly. `TURBOIST_APP_BUILD` is the commit hash in dev and
/// the release version otherwise.
fn app_menu<R: tauri::Runtime>(app: &tauri::AppHandle<R>) -> tauri::Result<Menu<R>> {
    let menu = Menu::default(app)?;
    let Some(MenuItemKind::Submenu(application)) = menu.items()?.into_iter().next() else {
        return Ok(menu);
    };
    let about = PredefinedMenuItem::about(
        app,
        None,
        Some(AboutMetadata {
            name: Some("Turboist".into()),
            version: Some(env!("TURBOIST_APP_VERSION").into()),
            short_version: Some(env!("TURBOIST_APP_BUILD").into()),
            icon: tauri::image::Image::from_bytes(include_bytes!("../icons/icon.png")).ok(),
            ..Default::default()
        }),
    )?;
    application.remove_at(0)?;
    application.insert(&about, 0)?;
    let check = MenuItem::with_id(
        app,
        updater::CHECK_FOR_UPDATES_ID,
        "Check for Updates...",
        true,
        None::<&str>,
    )?;
    application.insert(&check, 1)?;
    Ok(menu)
}

pub fn run() {
    let transport = Transport::new();
    let session = Session::new(
        Arc::clone(&transport.origin),
        Arc::new(KeychainSecretStore),
        Arc::new(session::HttpRefresher::new()),
    );

    tauri::Builder::default()
        .menu(app_menu)
        .plugin(tauri_plugin_global_shortcut::Builder::new().build())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_process::init())
        .manage(transport)
        .manage(session)
        .manage(EventOwner::default())
        .manage(QuickAdd::default())
        .manage(share::ShareInbox::default())
        .setup(|app| {
            if let Some(session) = app.try_state::<Session>() {
                session.set_app(app.handle().clone());
            }
            app.manage(shortcuts::Shortcuts::install(app.handle()));
            app.manage(updater::Updater::install(app.handle()));
            quick_add::enable_overlay_behavior(app.handle());
            share::start_pickup(app.handle().clone());
            if let Some(window) = app.get_webview_window(quick_add::MAIN_LABEL) {
                let handle = app.handle().clone();
                let window_handle = window.clone();
                window.on_window_event(move |event| match event {
                    tauri::WindowEvent::Focused(true) => {
                        if let Err(error) = share::pickup_once(&handle) {
                            eprintln!("share-pickup: {error}");
                        }
                    }
                    // Closing the main window keeps the app alive so the global
                    // shortcut still works. The Dock icon reopens it.
                    tauri::WindowEvent::CloseRequested { api, .. } => {
                        api.prevent_close();
                        let _ = window_handle.hide();
                    }
                    _ => {}
                });
                window_chrome::show_main(&window)?;
            }
            if let Some(window) = app.get_webview_window(quick_add::PANEL_LABEL) {
                let handle = app.handle().clone();
                window.on_window_event(move |event| {
                    if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                        api.prevent_close();
                        if let Err(error) = quick_add::hide(&handle) {
                            eprintln!("quick-add close: {error}");
                        }
                    }
                });
            }
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            window_chrome::desktop_set_titlebar_visible,
            desktop_open_external_url,
            desktop_set_api_origin,
            desktop_request,
            desktop_events_open,
            desktop_events_close,
            desktop_events_owner_start,
            desktop_events_owner_status,
            desktop_events_owner_resume,
            desktop_events_owner_stop,
            desktop_system_info,
            desktop_session_status,
            desktop_session_restore,
            desktop_session_establish,
            desktop_session_logout,
            desktop_share_take_pending,
            desktop_share_acknowledge,
            desktop_share_release,
            desktop_share_pending,
            quick_add::desktop_quick_add_open,
            quick_add::desktop_quick_add_hide,
            quick_add::desktop_quick_add_status,
            quick_add::desktop_quick_add_take_paste,
            quick_add::desktop_clipboard_read_text,
            shortcuts::desktop_shortcuts_status,
            shortcuts::desktop_shortcuts_set,
            updater::desktop_updater_status,
            updater::desktop_updater_set_preferences,
            updater::desktop_updater_check,
            updater::desktop_updater_install,
            updater::desktop_updater_dismiss
        ])
        .on_menu_event(|app, event| {
            if event.id().as_ref() == updater::CHECK_FOR_UPDATES_ID {
                updater::spawn_menu_check(app);
            }
        })
        .build(tauri::generate_context!())
        .expect("error while building tauri application")
        .run(|app, event| {
            // Dock icon with no visible window: bring the main window back.
            if let tauri::RunEvent::Reopen { .. } = event {
                if let Some(window) = app.get_webview_window(quick_add::MAIN_LABEL) {
                    let _ = window.show();
                    let _ = window.unminimize();
                    let _ = window.set_focus();
                }
            }
        });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn system_info_names_the_host_platform() {
        let info = desktop_system_info();
        assert_eq!(info.os, os_display_name(std::env::consts::OS));
        assert_eq!(info.arch, arch_display_name(std::env::consts::ARCH));
        assert_ne!(info.os, "Unknown");
        assert_ne!(info.arch, "unknown");
    }

    #[tokio::test]
    async fn external_opener_rejects_non_web_urls() {
        for url in [
            "--help",
            "/relative/path",
            "file:///tmp/task",
            "turboist://localhost/task",
        ] {
            assert!(
                desktop_open_external_url(url.into()).await.is_err(),
                "{url}"
            );
        }
    }

    fn transport_with(origin: &str) -> Transport {
        let transport = Transport::new();
        *transport.origin.lock().unwrap() = Some(parse_origin(origin).unwrap());
        transport
    }

    #[test]
    fn origin_must_be_https() {
        assert!(parse_origin("http://example.com").is_err());
        assert!(parse_origin("https://example.com").is_ok());
    }

    #[test]
    fn origin_must_be_bare() {
        assert!(parse_origin("https://example.com/app").is_err());
        assert!(parse_origin("https://example.com/?a=1").is_err());
        assert!(parse_origin("https://user:pass@example.com").is_err());
    }

    #[test]
    fn request_paths_stay_on_the_server() {
        let transport = transport_with("https://example.com");
        assert!(resolve(&transport, "/api/v1/config").is_ok());
        assert!(resolve(&transport, "//evil.example/api").is_err());
        assert!(resolve(&transport, "https://evil.example/api").is_err());
        assert!(resolve(&transport, "api/v1/config").is_err());
    }

    #[test]
    fn requests_need_a_configured_origin() {
        let transport = Transport::new();
        assert!(resolve(&transport, "/api/config").is_err());
    }

    #[test]
    fn an_sse_block_carries_its_event_id_and_data() {
        let parsed = parse_block("event: tasks\nid: 42\ndata: {\"a\":1}");
        assert_eq!(parsed.kind, "message");
        assert_eq!(parsed.event.as_deref(), Some("tasks"));
        assert_eq!(parsed.id.as_deref(), Some("42"));
        assert_eq!(parsed.data.as_deref(), Some("{\"a\":1}"));
    }

    #[test]
    fn several_data_lines_are_joined_with_newlines() {
        let parsed = parse_block("data: first\ndata: second");
        assert_eq!(parsed.kind, "message");
        assert_eq!(parsed.event, None);
        assert_eq!(parsed.data.as_deref(), Some("first\nsecond"));
    }

    #[test]
    fn a_comment_only_block_is_a_heartbeat() {
        let parsed = parse_block(": keepalive");
        assert_eq!(parsed.kind, "comment");
        assert_eq!(parsed.event, None);
        assert_eq!(parsed.data.as_deref(), Some("keepalive"));
    }

    #[test]
    fn a_block_without_data_has_no_payload() {
        let parsed = parse_block("event: ping");
        assert_eq!(parsed.kind, "message");
        assert_eq!(parsed.event.as_deref(), Some("ping"));
        assert_eq!(parsed.data, None);
    }

    #[test]
    fn only_auth_entrypoints_skip_the_session_rotation() {
        for path in AUTH_ENTRYPOINTS {
            assert!(is_auth_entrypoint(path));
            assert!(is_auth_entrypoint(&format!("{path}?retry=1")));
        }
        assert!(!is_auth_entrypoint("/api/v1/tasks"));
        assert!(!is_auth_entrypoint("/auth/login/otp/extra"));
    }
}
