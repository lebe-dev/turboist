//! Opt-in update discovery and installation for the macOS shell.
//!
//! Release metadata comes from the public GitHub Releases API and the
//! downloaded bundle is verified by the updater plugin, so the webview never
//! talks to GitHub. Preferences live in `updater.json` under the app config
//! directory. Both toggles default to off and no request is made unless the
//! user enabled automatic checks or asked for a check explicitly.

use std::cmp::Ordering;
use std::fs;
use std::path::{Path, PathBuf};
use std::str::FromStr;
use std::sync::Mutex;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter, Manager, State};
use tauri_plugin_updater::{Error as PluginError, UpdaterExt};
use url::Url;

pub const CONFIG_FILE: &str = "updater.json";
pub const RELEASES_URL: &str =
    "https://api.github.com/repos/lebe-dev/turboist/releases?per_page=20";
pub const CHECK_FOR_UPDATES_ID: &str = "desktop-check-for-updates";
pub const STATE_EVENT: &str = "desktop-update-state";
pub const PROGRESS_EVENT: &str = "desktop-update-progress";
pub const RATE_LIMIT_ERROR: &str = "GitHub rate limit reached, try again later";

const STARTUP_DELAY: Duration = Duration::from_secs(30);
const CHECK_INTERVAL: Duration = Duration::from_secs(6 * 60 * 60);
const REQUEST_TIMEOUT: Duration = Duration::from_secs(30);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Version {
    major: u64,
    minor: u64,
    patch: u64,
    beta: Option<u64>,
}

impl Version {
    fn new(major: u64, minor: u64, patch: u64) -> Self {
        Self {
            major,
            minor,
            patch,
            beta: None,
        }
    }

    pub fn parse(raw: &str) -> Result<Self, String> {
        raw.parse()
    }

    fn is_prerelease(self) -> bool {
        self.beta.is_some()
    }
}

impl Ord for Version {
    fn cmp(&self, other: &Self) -> Ordering {
        let core =
            (self.major, self.minor, self.patch).cmp(&(other.major, other.minor, other.patch));
        if core != Ordering::Equal {
            return core;
        }
        // A beta of the same release sorts below the final release, and beta
        // numbers compare numerically so beta.2 < beta.10.
        match (self.beta, other.beta) {
            (None, None) => Ordering::Equal,
            (None, Some(_)) => Ordering::Greater,
            (Some(_), None) => Ordering::Less,
            (Some(left), Some(right)) => left.cmp(&right),
        }
    }
}

impl PartialOrd for Version {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

impl FromStr for Version {
    type Err = String;

    fn from_str(raw: &str) -> Result<Self, Self::Err> {
        let raw = raw.trim();
        if raw.is_empty() {
            return Err("version is empty".into());
        }
        let (core, beta) = match raw.split_once('-') {
            Some((core, suffix)) => {
                let number = suffix
                    .strip_prefix("beta.")
                    .ok_or_else(|| format!("unsupported prerelease: {raw}"))?;
                (core, Some(parse_number(number, raw)?))
            }
            None => (raw, None),
        };
        let mut parts = core.split('.');
        let major = parse_number(parts.next().unwrap_or_default(), raw)?;
        let minor = parse_number(parts.next().unwrap_or_default(), raw)?;
        let patch = parse_number(parts.next().unwrap_or_default(), raw)?;
        if parts.next().is_some() {
            return Err(format!("version needs three numeric parts: {raw}"));
        }
        Ok(Self {
            major,
            minor,
            patch,
            beta,
        })
    }
}

impl std::fmt::Display for Version {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "{}.{}.{}", self.major, self.minor, self.patch)?;
        if let Some(beta) = self.beta {
            write!(formatter, "-beta.{beta}")?;
        }
        Ok(())
    }
}

/// A numeric part without a sign, whitespace or leading zeroes.
fn parse_number(raw: &str, context: &str) -> Result<u64, String> {
    if raw.is_empty() || !raw.bytes().all(|byte| byte.is_ascii_digit()) {
        return Err(format!("invalid version number in {context}"));
    }
    if raw.len() > 1 && raw.starts_with('0') {
        return Err(format!("leading zero in {context}"));
    }
    raw.parse::<u64>()
        .map_err(|_| format!("version number out of range in {context}"))
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct UpdaterPreferences {
    pub auto_check: bool,
    pub beta_channel: bool,
    /// Epoch milliseconds of the last completed request, including one that
    /// only confirmed the cached ETag.
    pub last_checked_at: Option<u64>,
    pub etag: Option<String>,
    pub skipped_version: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum UpdaterPhase {
    Idle,
    Checking,
    Available,
    Downloading,
    Installing,
    UpToDate,
    Error,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct AvailableRelease {
    pub version: String,
    pub notes: Option<String>,
    pub published_at: Option<String>,
    pub release_url: Option<String>,
    pub is_prerelease: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct UpdaterStatus {
    pub auto_check: bool,
    pub beta_channel: bool,
    pub current_version: String,
    pub last_checked_at: Option<u64>,
    pub skipped_version: Option<String>,
    pub state: UpdaterPhase,
    pub available: Option<AvailableRelease>,
    pub error: Option<String>,
    pub load_error: Option<String>,
    pub config_path: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct UpdateProgress {
    pub downloaded_bytes: u64,
    pub total_bytes: Option<u64>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct GitHubAsset {
    pub name: String,
    pub browser_download_url: String,
}

#[derive(Debug, Clone, Deserialize)]
pub struct GitHubRelease {
    pub tag_name: String,
    #[serde(default)]
    pub body: Option<String>,
    #[serde(default)]
    pub draft: bool,
    #[serde(default)]
    pub prerelease: bool,
    #[serde(default)]
    pub published_at: Option<String>,
    #[serde(default)]
    pub html_url: Option<String>,
    #[serde(default)]
    pub assets: Vec<GitHubAsset>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReleaseCandidate {
    pub version: Version,
    pub is_prerelease: bool,
    pub notes: Option<String>,
    pub published_at: Option<String>,
    pub release_url: Option<String>,
    pub manifest_url: String,
}

#[derive(Clone)]
struct PendingUpdate {
    release: AvailableRelease,
    update: tauri_plugin_updater::Update,
}
struct Inner {
    preferences: UpdaterPreferences,
    phase: UpdaterPhase,
    pending: Option<PendingUpdate>,
    error: Option<String>,
    load_error: Option<String>,
}

pub struct Updater {
    path: PathBuf,
    current_version: String,
    client: reqwest::Client,
    inner: Mutex<Inner>,
    scheduler: Mutex<Option<tauri::async_runtime::JoinHandle<()>>>,
}

impl Updater {
    /// Load preferences and start the background checker only when the user
    /// enabled automatic checks. A broken file falls back to defaults and is
    /// left untouched.
    pub fn install(app: &AppHandle) -> Self {
        let path = app
            .path()
            .app_config_dir()
            .map(|directory| directory.join(CONFIG_FILE))
            .unwrap_or_else(|_| PathBuf::from(CONFIG_FILE));
        let (preferences, load_error) = load_preferences(&path);
        let updater = Self {
            path,
            current_version: env!("TURBOIST_APP_VERSION").to_string(),
            client: build_client(),
            inner: Mutex::new(Inner {
                preferences,
                phase: UpdaterPhase::Idle,
                pending: None,
                error: None,
                load_error,
            }),
            scheduler: Mutex::new(None),
        };
        if updater.auto_check_enabled() {
            updater.start_scheduler(app);
        }
        updater
    }

    fn auto_check_enabled(&self) -> bool {
        self.inner.lock().unwrap().preferences.auto_check
    }

    fn current(&self) -> Version {
        Version::parse(&self.current_version).unwrap_or_else(|_| Version::new(0, 0, 0))
    }

    pub fn status(&self) -> UpdaterStatus {
        let inner = self.inner.lock().unwrap();
        status_from(&inner, &self.current_version, &self.path)
    }

    fn emit_status(&self, app: &AppHandle, status: &UpdaterStatus) {
        let _ = app.emit_to(crate::quick_add::MAIN_LABEL, STATE_EVENT, status);
    }

    fn emit_status_now(&self, app: &AppHandle) {
        self.emit_status(app, &self.status());
    }

    fn start_scheduler(&self, app: &AppHandle) {
        let mut slot = self.scheduler.lock().unwrap();
        if slot
            .as_ref()
            .is_some_and(|handle| !handle.inner().is_finished())
        {
            return;
        }
        let app = app.clone();
        *slot = Some(tauri::async_runtime::spawn(scheduler_loop(app)));
    }

    fn stop_scheduler(&self) {
        if let Some(handle) = self.scheduler.lock().unwrap().take() {
            handle.abort();
        }
    }

    fn check_due(&self) -> bool {
        let last = self.inner.lock().unwrap().preferences.last_checked_at;
        is_check_due(last, now_ms(), CHECK_INTERVAL)
    }

    fn record_check(&self, etag: Option<&str>) {
        let mut inner = self.inner.lock().unwrap();
        inner.preferences.last_checked_at = Some(now_ms());
        if let Some(etag) = etag {
            inner.preferences.etag = Some(etag.to_string());
        }
        if let Err(error) = save_preferences(&self.path, &inner.preferences) {
            eprintln!("updater preferences: {error}");
        }
    }

    async fn check_remote(&self, app: &AppHandle) -> Result<Option<PendingUpdate>, String> {
        let (preferences, existing) = {
            let inner = self.inner.lock().unwrap();
            (inner.preferences.clone(), inner.pending.clone())
        };

        let mut request = self
            .client
            .get(RELEASES_URL)
            .header("Accept", "application/vnd.github+json");
        if let Some(etag) = preferences.etag.as_deref() {
            request = request.header("If-None-Match", etag);
        }
        let response = request
            .send()
            .await
            .map_err(|error| format!("network error: {error}"))?;
        let status = response.status().as_u16();
        let etag = response
            .headers()
            .get(reqwest::header::ETAG)
            .and_then(|value| value.to_str().ok())
            .map(str::to_string);
        let body = if status == 304 {
            String::new()
        } else {
            response
                .text()
                .await
                .map_err(|error| format!("read GitHub response: {error}"))?
        };

        self.record_check(etag.as_deref());

        let releases = match interpret_response(status, &body)? {
            Some(releases) => releases,
            // The cached ETag still matches, so the currently offered release
            // (if any) is unchanged.
            None => return Ok(existing),
        };

        let candidates = select_candidates(&releases, self.current(), preferences.beta_channel);
        for candidate in candidates {
            match self.check_manifest(app, &candidate).await {
                Ok(Some(pending)) => return Ok(Some(pending)),
                Ok(None) => continue,
                Err(ManifestFailure::Ignored) => continue,
                Err(ManifestFailure::Fatal(message)) => return Err(message),
            }
        }
        Ok(None)
    }

    async fn check_manifest(
        &self,
        app: &AppHandle,
        candidate: &ReleaseCandidate,
    ) -> Result<Option<PendingUpdate>, ManifestFailure> {
        let url = Url::parse(&candidate.manifest_url).map_err(|_| ManifestFailure::Ignored)?;
        let updater = app
            .updater_builder()
            .endpoints(vec![url])
            .map_err(|error| ManifestFailure::Fatal(error.to_string()))?
            // The release tag was already checked against the running version;
            // the plugin only has to resolve the platform.
            .version_comparator(|_, _| true)
            .timeout(REQUEST_TIMEOUT)
            .build()
            .map_err(|error| ManifestFailure::Fatal(error.to_string()))?;
        let update = match updater.check().await {
            Ok(Some(update)) => update,
            Ok(None) => return Ok(None),
            Err(PluginError::TargetNotFound(_)) | Err(PluginError::TargetsNotFound(_)) => {
                return Err(ManifestFailure::Ignored)
            }
            Err(error) => {
                return Err(ManifestFailure::Fatal(format!(
                    "update manifest failed: {error}"
                )))
            }
        };
        let version = Version::parse(&update.version).map_err(|_| ManifestFailure::Ignored)?;
        if version != candidate.version || version <= self.current() {
            return Ok(None);
        }
        if !is_allowed_github_url(update.download_url.as_str()) {
            return Err(ManifestFailure::Ignored);
        }
        Ok(Some(PendingUpdate {
            release: AvailableRelease {
                version: version.to_string(),
                notes: update.body.clone().or_else(|| candidate.notes.clone()),
                published_at: candidate.published_at.clone(),
                release_url: candidate.release_url.clone(),
                is_prerelease: version.is_prerelease(),
            },
            update,
        }))
    }

    fn fail(&self, app: &AppHandle, message: String) -> String {
        {
            let mut inner = self.inner.lock().unwrap();
            inner.phase = UpdaterPhase::Error;
            inner.error = Some(message.clone());
        }
        self.emit_status_now(app);
        message
    }
}

enum ManifestFailure {
    /// The release has no usable asset for this platform; try the next one.
    Ignored,
    Fatal(String),
}

fn build_client() -> reqwest::Client {
    reqwest::Client::builder()
        .timeout(REQUEST_TIMEOUT)
        .redirect(reqwest::redirect::Policy::none())
        .user_agent(format!("Turboist/{}", env!("TURBOIST_APP_VERSION")))
        .build()
        .expect("build updater http client")
}

fn now_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis() as u64)
        .unwrap_or(0)
}

fn is_check_due(last_checked_at: Option<u64>, now: u64, interval: Duration) -> bool {
    match last_checked_at {
        None => true,
        Some(last) => now.saturating_sub(last) >= interval.as_millis() as u64,
    }
}

fn status_from(inner: &Inner, current_version: &str, path: &Path) -> UpdaterStatus {
    UpdaterStatus {
        auto_check: inner.preferences.auto_check,
        beta_channel: inner.preferences.beta_channel,
        current_version: current_version.to_string(),
        last_checked_at: inner.preferences.last_checked_at,
        skipped_version: inner.preferences.skipped_version.clone(),
        state: inner.phase,
        available: inner
            .pending
            .as_ref()
            .map(|pending| pending.release.clone()),
        error: inner.error.clone(),
        load_error: inner.load_error.clone(),
        config_path: path.display().to_string(),
    }
}

pub fn load_preferences(path: &Path) -> (UpdaterPreferences, Option<String>) {
    let raw = match fs::read_to_string(path) {
        Ok(raw) => raw,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
            return (UpdaterPreferences::default(), None)
        }
        Err(error) => {
            return (
                UpdaterPreferences::default(),
                Some(format!("read {}: {error}", path.display())),
            )
        }
    };
    match serde_json::from_str::<UpdaterPreferences>(&raw) {
        Ok(preferences) => (preferences, None),
        Err(error) => (
            UpdaterPreferences::default(),
            Some(format!("parse {}: {error}", path.display())),
        ),
    }
}

pub fn save_preferences(path: &Path, preferences: &UpdaterPreferences) -> Result<(), String> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)
            .map_err(|error| format!("create {}: {error}", parent.display()))?;
    }
    let raw = serde_json::to_string_pretty(preferences).map_err(|error| error.to_string())?;
    let temporary = path.with_extension("json.tmp");
    fs::write(&temporary, format!("{raw}\n"))
        .map_err(|error| format!("write {}: {error}", temporary.display()))?;
    fs::rename(&temporary, path).map_err(|error| format!("replace {}: {error}", path.display()))
}

/// Split a Releases API answer into "unchanged" and a parsed release list.
pub fn interpret_response(status: u16, body: &str) -> Result<Option<Vec<GitHubRelease>>, String> {
    match status {
        304 => Ok(None),
        200..=299 => serde_json::from_str(body)
            .map(Some)
            .map_err(|error| format!("parse GitHub releases: {error}")),
        403 | 429 => Err(RATE_LIMIT_ERROR.to_string()),
        _ => Err(format!("GitHub releases request failed with HTTP {status}")),
    }
}

/// Pick the releases that this channel may offer, highest version first.
pub fn select_candidates(
    releases: &[GitHubRelease],
    current: Version,
    beta_channel: bool,
) -> Vec<ReleaseCandidate> {
    let mut candidates: Vec<ReleaseCandidate> = releases
        .iter()
        .filter(|release| !release.draft)
        .filter_map(|release| candidate_from(release, beta_channel))
        .filter(|candidate| candidate.version > current)
        .collect();
    candidates.sort_by_key(|candidate| std::cmp::Reverse(candidate.version));
    candidates.dedup_by(|left, right| left.version == right.version);
    candidates
}

fn candidate_from(release: &GitHubRelease, beta_channel: bool) -> Option<ReleaseCandidate> {
    let version = Version::parse(&release.tag_name).ok()?;
    // A stable build never offers a beta; the beta channel accepts both.
    if !beta_channel && (release.prerelease || version.is_prerelease()) {
        return None;
    }
    let manifest = release
        .assets
        .iter()
        .find(|asset| asset.name == "latest.json")
        .filter(|asset| is_allowed_github_url(&asset.browser_download_url))?;
    Some(ReleaseCandidate {
        version,
        is_prerelease: version.is_prerelease(),
        notes: release.body.clone(),
        published_at: release.published_at.clone(),
        release_url: release
            .html_url
            .as_deref()
            .filter(|url| is_allowed_github_url(url))
            .map(str::to_string),
        manifest_url: manifest.browser_download_url.clone(),
    })
}

/// HTTPS only, and only on GitHub, so a tampered API answer cannot point the
/// updater client elsewhere.
fn is_allowed_github_url(raw: &str) -> bool {
    let Ok(url) = Url::parse(raw) else {
        return false;
    };
    if url.scheme() != "https" || !url.username().is_empty() || url.password().is_some() {
        return false;
    }
    url.host_str().is_some_and(|host| {
        let host = host.to_ascii_lowercase();
        host == "github.com"
            || host.ends_with(".github.com")
            || host == "githubusercontent.com"
            || host.ends_with(".githubusercontent.com")
    })
}

async fn scheduler_loop(app: AppHandle) {
    tokio::time::sleep(STARTUP_DELAY).await;
    loop {
        if !app.state::<Updater>().auto_check_enabled() {
            break;
        }
        if app.state::<Updater>().check_due() {
            run_check(&app, false).await;
        }
        tokio::time::sleep(CHECK_INTERVAL).await;
    }
}

/// Run one check. A background failure stays silent; a manual one lands in the
/// status as an error.
pub async fn run_check(app: &AppHandle, manual: bool) -> UpdaterStatus {
    let state = app.state::<Updater>();
    let updater = state.inner();

    {
        let mut inner = updater.inner.lock().unwrap();
        if matches!(
            inner.phase,
            UpdaterPhase::Downloading | UpdaterPhase::Installing
        ) {
            return status_from(&inner, &updater.current_version, &updater.path);
        }
        if inner.phase == UpdaterPhase::Checking {
            return status_from(&inner, &updater.current_version, &updater.path);
        }
        inner.phase = UpdaterPhase::Checking;
        inner.error = None;
    }
    updater.emit_status_now(app);

    let outcome = updater.check_remote(app).await;

    let mut inner = updater.inner.lock().unwrap();
    match outcome {
        Ok(Some(pending)) => {
            inner.phase = UpdaterPhase::Available;
            inner.pending = Some(pending);
        }
        Ok(None) => {
            inner.phase = UpdaterPhase::UpToDate;
            inner.pending = None;
        }
        Err(error) if manual => {
            inner.phase = UpdaterPhase::Error;
            inner.pending = None;
            inner.error = Some(error);
        }
        Err(_) => {
            inner.phase = UpdaterPhase::Idle;
            inner.pending = None;
        }
    }
    let status = status_from(&inner, &updater.current_version, &updater.path);
    drop(inner);
    updater.emit_status(app, &status);
    status
}

fn start_install(app: &AppHandle) -> Result<(UpdaterStatus, tauri_plugin_updater::Update), String> {
    let state = app.state::<Updater>();
    let updater = state.inner();
    let mut inner = updater.inner.lock().unwrap();
    if matches!(
        inner.phase,
        UpdaterPhase::Downloading | UpdaterPhase::Installing
    ) {
        return Err("an update is already being installed".into());
    }
    let update = match inner.pending.as_ref() {
        Some(pending) => pending.update.clone(),
        None => return Err("no update is available".into()),
    };
    inner.phase = UpdaterPhase::Downloading;
    inner.error = None;
    let status = status_from(&inner, &updater.current_version, &updater.path);
    drop(inner);
    updater.emit_status(app, &status);
    Ok((status, update))
}

/// Download, verify and install the offered update, then relaunch. Only called
/// from an explicit user confirmation.
async fn install(app: &AppHandle) -> Result<(), String> {
    let (_, update) = start_install(app)?;
    let progress_app = app.clone();
    let mut downloaded: u64 = 0;
    let bytes = update
        .download(
            move |chunk, total| {
                downloaded += chunk as u64;
                let _ = progress_app.emit_to(
                    crate::quick_add::MAIN_LABEL,
                    PROGRESS_EVENT,
                    UpdateProgress {
                        downloaded_bytes: downloaded,
                        total_bytes: total,
                    },
                );
            },
            || {},
        )
        .await
        .map_err(|error| {
            app.state::<Updater>()
                .inner()
                .fail(app, format!("download failed: {error}"))
        })?;

    {
        let state = app.state::<Updater>();
        let updater = state.inner();
        let mut inner = updater.inner.lock().unwrap();
        inner.phase = UpdaterPhase::Installing;
    }
    app.state::<Updater>().inner().emit_status_now(app);

    let installed = tauri::async_runtime::spawn_blocking(move || update.install(&bytes))
        .await
        .map_err(|error| format!("install task failed: {error}"))?;
    if let Err(error) = installed {
        return Err(app
            .state::<Updater>()
            .inner()
            .fail(app, format!("install failed: {error}")));
    }

    app.restart()
}

#[tauri::command]
pub fn desktop_updater_status(state: State<'_, Updater>) -> UpdaterStatus {
    state.status()
}

/// Persist both toggles and start or stop the background checker.
#[tauri::command]
pub fn desktop_updater_set_preferences(
    app: AppHandle,
    state: State<'_, Updater>,
    auto_check: bool,
    beta_channel: bool,
) -> Result<UpdaterStatus, String> {
    let state = state.inner();
    let mut preferences = state.inner.lock().unwrap().preferences.clone();
    preferences.auto_check = auto_check;
    preferences.beta_channel = beta_channel;
    save_preferences(&state.path, &preferences)?;
    {
        let mut inner = state.inner.lock().unwrap();
        inner.preferences = preferences;
        inner.load_error = None;
    }
    if auto_check {
        state.start_scheduler(&app);
    } else {
        state.stop_scheduler();
    }
    let status = state.status();
    state.emit_status(&app, &status);
    Ok(status)
}

/// Immediate check regardless of the automatic-check toggle.
#[tauri::command]
pub async fn desktop_updater_check(app: AppHandle) -> UpdaterStatus {
    run_check(&app, true).await
}

/// Download, verify, install and relaunch.
#[tauri::command]
pub async fn desktop_updater_install(app: AppHandle) -> Result<(), String> {
    install(&app).await
}

/// Remember that the banner was dismissed for this release.
#[tauri::command]
pub fn desktop_updater_dismiss(
    app: AppHandle,
    state: State<'_, Updater>,
    version: String,
) -> UpdaterStatus {
    let state = state.inner();
    let version = version.trim();
    let mut inner = state.inner.lock().unwrap();
    if !version.is_empty() {
        inner.preferences.skipped_version = Some(version.to_string());
        if let Err(error) = save_preferences(&state.path, &inner.preferences) {
            inner.error = Some(error);
        }
    }
    let status = status_from(&inner, &state.current_version, &state.path);
    drop(inner);
    state.emit_status(&app, &status);
    status
}

/// Give the menu handler a manual check without blocking the main thread.
pub fn spawn_manual_check(app: &AppHandle) {
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        run_check(&app, true).await;
    });
}

/// Show and focus the main window before a menu-triggered check, so the
/// result is visible where the user is looking.
pub fn spawn_menu_check(app: &AppHandle) {
    if let Some(window) = app.get_webview_window(crate::quick_add::MAIN_LABEL) {
        let _ = crate::window_chrome::show_main(&window);
    }
    spawn_manual_check(app);
}

#[cfg(test)]
mod tests {
    use super::*;

    fn temporary(name: &str) -> PathBuf {
        std::env::temp_dir().join(format!(
            "turboist-updater-{}-{name}.json",
            std::process::id()
        ))
    }

    fn asset(name: &str) -> GitHubAsset {
        GitHubAsset {
            name: name.into(),
            browser_download_url: format!(
                "https://github.com/lebe-dev/turboist/releases/download/tag/{name}"
            ),
        }
    }

    fn release(tag: &str, prerelease: bool, draft: bool) -> GitHubRelease {
        GitHubRelease {
            tag_name: tag.into(),
            body: Some(format!("notes for {tag}")),
            draft,
            prerelease,
            published_at: Some("2026-01-02T03:04:05Z".into()),
            html_url: Some(format!(
                "https://github.com/lebe-dev/turboist/releases/tag/{tag}"
            )),
            assets: vec![asset("latest.json"), asset("Turboist-arm64.app.tar.gz")],
        }
    }

    fn version(raw: &str) -> Version {
        raw.parse().unwrap()
    }

    #[test]
    fn versions_parse_stable_and_beta_tags() {
        assert_eq!(
            version("1.22.0"),
            Version {
                major: 1,
                minor: 22,
                patch: 0,
                beta: None
            }
        );
        assert_eq!(
            version("1.22.0-beta.2"),
            Version {
                major: 1,
                minor: 22,
                patch: 0,
                beta: Some(2)
            }
        );
        assert_eq!(version("1.22.0-beta.2").to_string(), "1.22.0-beta.2");
        assert_eq!(version("1.22.0").to_string(), "1.22.0");
    }

    #[test]
    fn invalid_tags_are_rejected() {
        for raw in [
            "",
            "v1.22.0",
            "1.22",
            "1.22.0.1",
            "1.22.0-beta",
            "1.22.0-beta.x",
            "1.22.0-beta.1.2",
            "1.22.0-alpha.1",
            "1.22.0+build",
            "1.022.0",
            "01.22.0",
            "1.22.-1",
            "  ",
        ] {
            assert!(Version::parse(raw).is_err(), "{raw:?} should not parse");
        }
    }

    #[test]
    fn beta_versions_sort_below_stable_and_by_number() {
        assert!(version("1.22.0-beta.1") < version("1.22.0-beta.2"));
        assert!(version("1.22.0-beta.2") < version("1.22.0-beta.10"));
        assert!(version("1.22.0-beta.10") < version("1.22.0"));
        assert!(version("1.21.9") < version("1.22.0-beta.1"));
        assert!(version("1.22.1-beta.1") > version("1.22.0"));
    }

    #[test]
    fn stable_channel_ignores_prereleases() {
        let releases = vec![
            release("1.22.0-beta.2", true, false),
            release("1.22.0-beta.1", true, false),
            release("1.21.0", false, false),
        ];
        let candidates = select_candidates(&releases, version("1.21.0"), false);
        assert!(candidates.is_empty());
    }

    #[test]
    fn beta_channel_accepts_stable_and_prerelease_but_prefers_the_highest() {
        let releases = vec![
            release("1.22.0-beta.2", true, false),
            release("1.22.0-beta.10", true, false),
            release("1.22.0", false, false),
        ];
        let candidates = select_candidates(&releases, version("1.21.0"), true);
        assert_eq!(
            candidates
                .iter()
                .map(|candidate| candidate.version.to_string())
                .collect::<Vec<_>>(),
            vec!["1.22.0", "1.22.0-beta.10", "1.22.0-beta.2"]
        );
    }

    #[test]
    fn no_downgrade_is_offered() {
        let releases = vec![release("1.21.0", false, false)];
        assert!(select_candidates(&releases, version("1.22.0"), true).is_empty());
        // Leaving the beta channel does not move a beta user back either.
        assert!(select_candidates(&releases, version("1.22.0-beta.1"), false).is_empty());
    }

    #[test]
    fn releases_without_a_latest_json_are_skipped() {
        let mut missing = release("1.22.0-beta.2", true, false);
        missing.assets.retain(|asset| asset.name != "latest.json");
        let releases = vec![missing, release("1.22.0-beta.1", true, false)];
        let candidates = select_candidates(&releases, version("1.21.0"), true);
        assert_eq!(candidates.len(), 1);
        assert_eq!(candidates[0].version.to_string(), "1.22.0-beta.1");
    }

    #[test]
    fn drafts_and_invalid_tags_are_ignored() {
        let releases = vec![
            release("1.30.0", false, true),
            release("1.29.0", false, false),
            release("not-a-version", false, false),
            release("1.28.0-rc.1", true, false),
        ];
        let candidates = select_candidates(&releases, version("1.20.0"), true);
        assert_eq!(candidates.len(), 1);
        assert_eq!(candidates[0].version.to_string(), "1.29.0");
    }

    #[test]
    fn manifest_urls_must_stay_on_github_over_https() {
        for url in [
            "http://github.com/lebe-dev/turboist/releases/download/1/latest.json",
            "https://evil.example/latest.json",
            "https://github.com.evil.example/latest.json",
            "file:///tmp/latest.json",
            "https://user:pass@github.com/latest.json",
        ] {
            assert!(!is_allowed_github_url(url), "{url} should be rejected");
        }
        assert!(is_allowed_github_url(
            "https://github.com/lebe-dev/turboist/releases/download/1/latest.json"
        ));
        assert!(is_allowed_github_url(
            "https://objects.githubusercontent.com/latest.json"
        ));
    }

    #[test]
    fn release_metadata_is_carried_into_the_candidate() {
        let releases = vec![release("1.22.0-beta.1", true, false)];
        let candidates = select_candidates(&releases, version("1.21.0"), true);
        assert_eq!(candidates.len(), 1);
        assert_eq!(
            candidates[0].notes.as_deref(),
            Some("notes for 1.22.0-beta.1")
        );
        assert!(candidates[0].is_prerelease);
        assert_eq!(
            candidates[0].release_url.as_deref(),
            Some("https://github.com/lebe-dev/turboist/releases/tag/1.22.0-beta.1")
        );
    }

    #[test]
    fn missing_preferences_file_yields_defaults() {
        let path = temporary("missing");
        let _ = fs::remove_file(&path);
        let (preferences, error) = load_preferences(&path);
        assert_eq!(preferences, UpdaterPreferences::default());
        assert!(!preferences.auto_check);
        assert!(!preferences.beta_channel);
        assert_eq!(preferences.last_checked_at, None);
        assert_eq!(preferences.etag, None);
        assert_eq!(preferences.skipped_version, None);
        assert!(error.is_none());
    }

    #[test]
    fn preferences_round_trip_with_camel_case_keys() {
        let path = temporary("round-trip");
        let _ = fs::remove_file(&path);
        let preferences = UpdaterPreferences {
            auto_check: true,
            beta_channel: true,
            last_checked_at: Some(1_700_000_000_000),
            etag: Some("\"abc\"".into()),
            skipped_version: Some("1.22.0-beta.2".into()),
        };
        save_preferences(&path, &preferences).unwrap();
        let raw = fs::read_to_string(&path).unwrap();
        assert!(raw.contains("\"autoCheck\": true"));
        assert!(raw.contains("\"betaChannel\": true"));
        assert!(raw.contains("\"lastCheckedAt\": 1700000000000"));
        assert!(raw.contains("\"skippedVersion\": \"1.22.0-beta.2\""));
        assert_eq!(load_preferences(&path).0, preferences);
        fs::remove_file(&path).unwrap();
    }

    #[test]
    fn a_corrupt_file_falls_back_without_being_overwritten() {
        let path = temporary("corrupt");
        let _ = fs::remove_file(&path);
        fs::write(&path, "{ not json").unwrap();
        let (preferences, error) = load_preferences(&path);
        assert_eq!(preferences, UpdaterPreferences::default());
        assert!(error.is_some());
        assert_eq!(fs::read_to_string(&path).unwrap(), "{ not json");
        fs::remove_file(&path).unwrap();
    }

    #[test]
    fn saving_replaces_the_file_atomically() {
        let path = temporary("atomic");
        let _ = fs::remove_file(&path);
        save_preferences(&path, &UpdaterPreferences::default()).unwrap();
        assert!(path.exists());
        assert!(!path.with_extension("json.tmp").exists());
        fs::remove_file(&path).unwrap();
    }

    #[test]
    fn not_modified_means_the_cached_answer_is_still_valid() {
        assert!(interpret_response(304, "").unwrap().is_none());
    }

    #[test]
    fn rate_limits_are_reported_as_such() {
        for status in [403, 429] {
            let error = interpret_response(status, "").unwrap_err();
            assert!(error.contains("rate limit"), "{error}");
        }
    }

    #[test]
    fn other_http_failures_mention_the_status() {
        let error = interpret_response(500, "").unwrap_err();
        assert!(error.contains("HTTP 500"), "{error}");
    }

    #[test]
    fn a_release_list_parses_from_the_api_shape() {
        let body = r#"[
            {
                "tag_name": "1.22.0",
                "body": "Release notes",
                "draft": false,
                "prerelease": false,
                "published_at": "2026-01-02T03:04:05Z",
                "html_url": "https://github.com/lebe-dev/turboist/releases/tag/1.22.0",
                "assets": [
                    {
                        "name": "latest.json",
                        "browser_download_url": "https://github.com/lebe-dev/turboist/releases/download/1.22.0/latest.json"
                    }
                ]
            }
        ]"#;
        let releases = interpret_response(200, body).unwrap().unwrap();
        assert_eq!(releases.len(), 1);
        assert_eq!(releases[0].tag_name, "1.22.0");
        let candidates = select_candidates(&releases, version("1.21.0"), false);
        assert_eq!(candidates.len(), 1);
    }

    #[test]
    fn malformed_release_json_is_an_error() {
        assert!(interpret_response(200, "[{").is_err());
    }

    #[test]
    fn only_a_recent_check_skips_the_background_run() {
        let interval = Duration::from_secs(6 * 60 * 60);
        let last = 1_000_000;
        assert!(is_check_due(None, last + 1, interval));
        assert!(is_check_due(
            Some(last),
            last + interval.as_millis() as u64,
            interval
        ));
        assert!(!is_check_due(
            Some(last),
            last + interval.as_millis() as u64 - 1,
            interval
        ));
    }

    #[test]
    fn status_serializes_with_camel_case_fields() {
        let inner = Inner {
            preferences: UpdaterPreferences::default(),
            phase: UpdaterPhase::UpToDate,
            pending: None,
            error: None,
            load_error: None,
        };
        let status = status_from(&inner, "1.21.0", Path::new("updater.json"));
        let json = serde_json::to_value(&status).unwrap();
        assert_eq!(json["autoCheck"], false);
        assert_eq!(json["betaChannel"], false);
        assert_eq!(json["currentVersion"], "1.21.0");
        assert_eq!(json["state"], "upToDate");
        assert_eq!(json["lastCheckedAt"], serde_json::Value::Null);
    }

    #[test]
    fn progress_serializes_with_camel_case_fields() {
        let progress = UpdateProgress {
            downloaded_bytes: 10,
            total_bytes: Some(100),
        };
        let json = serde_json::to_value(&progress).unwrap();
        assert_eq!(json["downloadedBytes"], 10);
        assert_eq!(json["totalBytes"], 100);
    }
}
