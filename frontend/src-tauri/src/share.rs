use std::collections::HashSet;
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::{SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use tauri::{Emitter, Manager};

pub const SCHEMA: &str = "turboist.share-draft";
pub const SCHEMA_VERSION: u32 = 1;
const MAX_ENVELOPE_BYTES: u64 = 256 * 1024;
const MAX_URL_CHARS: usize = 8 * 1024;
const MAX_TITLE_CHARS: usize = 8 * 1024;
const MAX_TEXT_CHARS: usize = 64 * 1024;
const STALE_CLAIM_SECONDS: u64 = 60 * 60;
const MAX_QUEUED_ENVELOPES: usize = 64;

#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct SharedDraftSource {
    pub bundle_identifier: Option<String>,
    pub name: Option<String>,
}

#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct SharedDraftPayload {
    pub url: Option<String>,
    pub title: Option<String>,
    pub text: Option<String>,
}

impl SharedDraftPayload {
    fn normalized(&self) -> Self {
        Self {
            url: normalize(self.url.as_deref()),
            title: normalize(self.title.as_deref()),
            text: normalize(self.text.as_deref()).map(|value| {
                value
                    .replace("\r\n", "\n")
                    .replace('\r', "\n")
                    .trim()
                    .to_string()
            }),
        }
    }

    fn is_empty(&self) -> bool {
        self.url.is_none() && self.title.is_none() && self.text.is_none()
    }
}

#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct SharedDraftEnvelope {
    pub schema: String,
    pub schema_version: u32,
    pub id: String,
    pub captured_at: String,
    pub source: Option<SharedDraftSource>,
    pub draft: SharedDraftPayload,
}

fn normalize(value: Option<&str>) -> Option<String> {
    value
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty())
}

/// Envelopes claimed by the native pickup and not acknowledged by the UI yet.
///
/// The pickup claims at startup and on activation, often before a webview has
/// attached its listener. Keeping the claimed envelopes here lets the panel ask
/// for them at any time instead of losing the event; an envelope stays queued
/// until the UI acknowledges or releases it by identifier.
#[derive(Default)]
pub struct ShareInbox {
    claimed: Mutex<Vec<SharedDraftEnvelope>>,
}

impl ShareInbox {
    pub fn claim_pending(&self, limit: usize) -> Result<Vec<SharedDraftEnvelope>, String> {
        self.fill(limit, |capacity| take_pending_in(&share_root()?, capacity))
    }

    fn fill(
        &self,
        limit: usize,
        take: impl FnOnce(usize) -> Result<Vec<SharedDraftEnvelope>, String>,
    ) -> Result<Vec<SharedDraftEnvelope>, String> {
        let mut claimed = self
            .claimed
            .lock()
            .unwrap_or_else(|error| error.into_inner());
        let capacity = limit.min(MAX_QUEUED_ENVELOPES - claimed.len());
        if capacity == 0 {
            return Ok(Vec::new());
        }
        let mut added = Vec::new();
        for item in take(capacity)? {
            if claimed.iter().any(|known| known.id == item.id) {
                continue;
            }
            claimed.push(item.clone());
            added.push(item);
        }
        Ok(added)
    }

    #[cfg(test)]
    fn offer(&self, mut items: Vec<SharedDraftEnvelope>) -> Vec<SharedDraftEnvelope> {
        self.fill(items.len(), |capacity| {
            items.truncate(capacity);
            Ok(items)
        })
        .unwrap()
    }

    pub fn snapshot(&self) -> Vec<SharedDraftEnvelope> {
        self.claimed
            .lock()
            .unwrap_or_else(|error| error.into_inner())
            .clone()
    }

    pub fn finish(
        &self,
        identifier: &str,
        complete: impl FnOnce(&str) -> Result<(), String>,
    ) -> Result<(), String> {
        let mut claimed = self
            .claimed
            .lock()
            .unwrap_or_else(|error| error.into_inner());
        complete(identifier)?;
        claimed.retain(|item| item.id != identifier);
        Ok(())
    }
}

pub fn is_configured() -> bool {
    group_id().is_some()
}

fn group_id() -> Option<String> {
    if let Ok(value) = std::env::var("TURBOIST_SHARE_GROUP_ID") {
        let value = value.trim().to_string();
        if !value.is_empty() {
            return Some(value);
        }
    }
    let exe = std::env::current_exe().ok()?;
    let resources = exe.parent()?.parent()?.join("Resources");
    let value = fs::read_to_string(resources.join("share-group.txt")).ok()?;
    let value = value.trim().to_string();
    if value.is_empty() {
        None
    } else {
        Some(value)
    }
}

pub fn share_root() -> Result<PathBuf, String> {
    let group = group_id().ok_or_else(|| "share handoff is not configured".to_string())?;
    let home = std::env::var("HOME").map_err(|_| "HOME is not set".to_string())?;
    Ok(PathBuf::from(home)
        .join("Library/Group Containers")
        .join(group)
        .join("Share"))
}

fn inbox(root: &Path) -> PathBuf {
    root.join("inbox")
}
fn processing(root: &Path) -> PathBuf {
    root.join("processing")
}
fn delivered(root: &Path) -> PathBuf {
    root.join("delivered")
}
fn rejected(root: &Path) -> PathBuf {
    root.join("rejected")
}
fn claims(root: &Path) -> PathBuf {
    root.join("claims")
}

fn prepare(root: &Path) -> Result<(), String> {
    for directory in [
        inbox(root),
        processing(root),
        delivered(root),
        rejected(root),
        claims(root),
    ] {
        fs::create_dir_all(&directory)
            .map_err(|error| format!("create {}: {error}", directory.display()))?;
    }
    Ok(())
}

fn take_pending_in(root: &Path, limit: usize) -> Result<Vec<SharedDraftEnvelope>, String> {
    prepare(root)?;
    recover_stale(root)?;
    let delivered_ids = delivered_ids(root);
    let mut items = Vec::new();

    for file in envelope_files(&inbox(root))? {
        if items.len() >= limit {
            break;
        }
        let Some(identifier) = file
            .file_name()
            .and_then(|name| name.to_str())
            .and_then(identifier_from_file_name)
        else {
            if let Err(error) = quarantine(root, &file, "invalid-name") {
                eprintln!("share-pickup: {error}");
            }
            continue;
        };
        if delivered_ids.contains(&identifier) {
            let _ = fs::remove_file(&file);
            continue;
        }
        let target = processing(root).join(format!("{identifier}.json"));
        if target.exists() {
            continue;
        }
        match claim(root, &identifier) {
            Ok(true) => {}
            Ok(false) => continue,
            Err(error) => {
                eprintln!("share-pickup: {error}");
                continue;
            }
        }
        if let Err(error) = fs::rename(&file, &target) {
            remove_claim(root, &identifier);
            eprintln!("share-pickup: claim {identifier}: {error}");
            continue;
        }
        match read_envelope(&target, Some(&identifier)) {
            Ok(envelope) => items.push(envelope),
            Err(_) => match quarantine(root, &target, &identifier) {
                Ok(()) => remove_claim(root, &identifier),
                Err(error) => {
                    eprintln!("share-pickup: {error}");
                    // The envelope could not be quarantined, so put it back for
                    // a later pickup. The claim must go either way: a claim held
                    // by this live process would keep the envelope out of every
                    // later pickup until the next launch.
                    if let Err(error) = release_in(root, &identifier) {
                        eprintln!("share-pickup: {error}");
                    }
                    remove_claim(root, &identifier);
                }
            },
        }
    }
    Ok(items)
}

pub fn acknowledge(identifier: &str) -> Result<(), String> {
    acknowledge_in(&share_root()?, identifier)
}

fn acknowledge_in(root: &Path, identifier: &str) -> Result<(), String> {
    validate_identifier(identifier)?;
    prepare(root)?;
    let source = processing(root).join(format!("{identifier}.json"));
    let target = delivered(root).join(format!("{identifier}.json"));
    if target.exists() {
        let _ = fs::remove_file(&source);
    } else if source.exists() {
        fs::rename(&source, &target)
            .map_err(|error| format!("acknowledge {identifier}: {error}"))?;
    }
    remove_claim(root, identifier);
    Ok(())
}

pub fn release(identifier: &str) -> Result<(), String> {
    release_in(&share_root()?, identifier)
}

fn release_in(root: &Path, identifier: &str) -> Result<(), String> {
    validate_identifier(identifier)?;
    prepare(root)?;
    let source = processing(root).join(format!("{identifier}.json"));
    let target = inbox(root).join(format!("{identifier}.json"));
    if source.exists() {
        if target.exists() {
            let _ = fs::remove_file(&source);
        } else {
            fs::rename(&source, &target)
                .map_err(|error| format!("release {identifier}: {error}"))?;
        }
    }
    remove_claim(root, identifier);
    Ok(())
}

pub fn pending_identifiers() -> Result<Vec<String>, String> {
    let root = share_root()?;
    prepare(&root)?;
    let mut ids = HashSet::new();
    for file in envelope_files(&inbox(&root))? {
        if let Some(id) = file
            .file_name()
            .and_then(|name| name.to_str())
            .and_then(identifier_from_file_name)
        {
            ids.insert(id);
        }
    }
    for file in envelope_files(&processing(&root))? {
        if let Some(id) = file
            .file_name()
            .and_then(|name| name.to_str())
            .and_then(identifier_from_file_name)
        {
            ids.insert(id);
        }
    }
    let mut ids: Vec<String> = ids.into_iter().collect();
    ids.sort();
    Ok(ids)
}

pub fn start_pickup(app: tauri::AppHandle) {
    if !is_configured() {
        return;
    }
    std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(500));
        match pickup_once(&app) {
            Ok(0) => println!("share-pickup: none"),
            Ok(count) => println!("share-pickup: {count} pending envelope(s)"),
            Err(error) => eprintln!("share-pickup: {error}"),
        }
    });
}

/// Claims whatever arrived while the shell was running. Called when the app is
/// activated as well as at startup, so a Share does not need to launch it.
///
/// The claimed envelopes are kept in `ShareInbox` until the UI acknowledges
/// them, so a webview that was not listening yet can still collect them.
pub fn pickup_once(app: &tauri::AppHandle) -> Result<usize, String> {
    if !is_configured() {
        return Ok(0);
    }
    let added = app.state::<ShareInbox>().claim_pending(16)?;
    for item in &added {
        let _ = app.emit("desktop-share", item);
    }
    Ok(added.len())
}

fn read_envelope(path: &Path, expected: Option<&str>) -> Result<SharedDraftEnvelope, String> {
    let metadata =
        fs::metadata(path).map_err(|error| format!("read {}: {error}", path.display()))?;
    if metadata.len() > MAX_ENVELOPE_BYTES {
        return Err("envelope is too large".to_string());
    }
    let data = fs::read(path).map_err(|error| format!("read {}: {error}", path.display()))?;
    let envelope: SharedDraftEnvelope =
        serde_json::from_slice(&data).map_err(|_| "unreadable JSON".to_string())?;
    validate(envelope, expected)
}

fn validate(
    envelope: SharedDraftEnvelope,
    expected: Option<&str>,
) -> Result<SharedDraftEnvelope, String> {
    if envelope.schema != SCHEMA {
        return Err("unknown schema".to_string());
    }
    if envelope.schema_version != SCHEMA_VERSION {
        return Err("unsupported schema version".to_string());
    }
    validate_identifier(&envelope.id)?;
    if let Some(expected) = expected {
        if expected != envelope.id {
            return Err("identifier does not match file name".to_string());
        }
    }
    if envelope.captured_at.trim().is_empty() || envelope.captured_at.len() > 64 {
        return Err("invalid capture time".to_string());
    }

    let draft = envelope.draft.normalized();
    if let Some(url) = draft.url.as_deref() {
        if url.chars().count() > MAX_URL_CHARS {
            return Err("URL is too long".to_string());
        }
        let parsed = url::Url::parse(url).map_err(|_| "invalid URL".to_string())?;
        if !matches!(parsed.scheme(), "http" | "https") || parsed.host_str().is_none() {
            return Err("URL is not an http(s) address".to_string());
        }
    }
    if draft
        .title
        .as_deref()
        .is_some_and(|value| value.chars().count() > MAX_TITLE_CHARS)
    {
        return Err("title is too long".to_string());
    }
    if draft
        .text
        .as_deref()
        .is_some_and(|value| value.chars().count() > MAX_TEXT_CHARS)
    {
        return Err("text is too long".to_string());
    }
    if draft.is_empty() {
        return Err("nothing was shared".to_string());
    }

    Ok(SharedDraftEnvelope { draft, ..envelope })
}

fn validate_identifier(identifier: &str) -> Result<(), String> {
    if !is_canonical_identifier(identifier) {
        return Err(format!("invalid share identifier: {identifier}"));
    }
    Ok(())
}

fn is_canonical_identifier(value: &str) -> bool {
    let bytes = value.as_bytes();
    if bytes.len() != 36 {
        return false;
    }
    for (index, byte) in bytes.iter().enumerate() {
        match index {
            8 | 13 | 18 | 23 => {
                if *byte != b'-' {
                    return false;
                }
            }
            _ => {
                if !byte.is_ascii_hexdigit() || byte.is_ascii_uppercase() {
                    return false;
                }
            }
        }
    }
    true
}

fn identifier_from_file_name(name: &str) -> Option<String> {
    let identifier = name.strip_suffix(".json")?;
    if is_canonical_identifier(identifier) {
        Some(identifier.to_string())
    } else {
        None
    }
}

fn claim(root: &Path, identifier: &str) -> Result<bool, String> {
    let path = claims(root).join(format!("{identifier}.{}", std::process::id()));
    match OpenOptions::new().write(true).create_new(true).open(&path) {
        Ok(mut file) => {
            let _ = writeln!(file, "{}", std::process::id());
            Ok(true)
        }
        Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => Ok(false),
        Err(error) => Err(format!("claim {identifier}: {error}")),
    }
}

fn remove_claim(root: &Path, identifier: &str) {
    let directory = claims(root);
    let Ok(entries) = fs::read_dir(&directory) else {
        return;
    };
    for entry in entries.flatten() {
        let name = entry.file_name();
        let Some(name) = name.to_str() else { continue };
        if name.starts_with(&format!("{identifier}.")) {
            let _ = fs::remove_file(entry.path());
        }
    }
}

fn recover_stale(root: &Path) -> Result<(), String> {
    let claim_names: Vec<String> = fs::read_dir(claims(root))
        .map(|entries| {
            entries
                .flatten()
                .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
                .collect()
        })
        .unwrap_or_default();

    for name in &claim_names {
        let mut parts = name.rsplitn(2, '.');
        let Some(pid_text) = parts.next() else {
            continue;
        };
        let Some(identifier) = parts.next() else {
            continue;
        };
        let Ok(pid) = pid_text.parse::<u32>() else {
            if is_old(&claims(root).join(name)) {
                let _ = fs::remove_file(claims(root).join(name));
            }
            continue;
        };
        if !is_canonical_identifier(identifier) {
            if is_old(&claims(root).join(name)) {
                let _ = fs::remove_file(claims(root).join(name));
            }
            continue;
        }
        if pid == std::process::id() || process_is_alive(pid) {
            continue;
        }
        recover_one(root, identifier);
        let _ = fs::remove_file(claims(root).join(name));
    }

    for file in envelope_files(&processing(root))? {
        let Some(identifier) = file
            .file_name()
            .and_then(|name| name.to_str())
            .and_then(identifier_from_file_name)
        else {
            quarantine(root, &file, "invalid-name")?;
            continue;
        };
        if delivered(root).join(format!("{identifier}.json")).exists() {
            let _ = fs::remove_file(&file);
            continue;
        }
        let has_claim = claim_names
            .iter()
            .any(|name| name.starts_with(&format!("{identifier}.")));
        if !has_claim {
            recover_one(root, &identifier);
        }
    }
    Ok(())
}

fn recover_one(root: &Path, identifier: &str) {
    let source = processing(root).join(format!("{identifier}.json"));
    if !source.exists() {
        return;
    }
    if delivered(root).join(format!("{identifier}.json")).exists() {
        let _ = fs::remove_file(&source);
        return;
    }
    let target = inbox(root).join(format!("{identifier}.json"));
    if target.exists() {
        let _ = fs::remove_file(&source);
    } else {
        let _ = fs::rename(&source, &target);
    }
}

fn process_is_alive(pid: u32) -> bool {
    if pid == 0 {
        return false;
    }
    let result = unsafe { libc::kill(pid as libc::pid_t, 0) };
    if result == 0 {
        return true;
    }
    std::io::Error::last_os_error().raw_os_error() == Some(libc::EPERM)
}

fn delivered_ids(root: &Path) -> HashSet<String> {
    envelope_files(&delivered(root))
        .unwrap_or_default()
        .into_iter()
        .filter_map(|file| {
            file.file_name()
                .and_then(|name| name.to_str())
                .and_then(identifier_from_file_name)
        })
        .collect()
}

fn envelope_files(directory: &Path) -> Result<Vec<PathBuf>, String> {
    if !directory.exists() {
        return Ok(Vec::new());
    }
    let mut files = Vec::new();
    for entry in fs::read_dir(directory)
        .map_err(|error| format!("read {}: {error}", directory.display()))?
        .flatten()
    {
        let path = entry.path();
        if path.extension().and_then(|value| value.to_str()) == Some("json") {
            files.push(path);
        }
    }
    files.sort_by(|left, right| {
        let left_time = left.metadata().and_then(|meta| meta.modified()).ok();
        let right_time = right.metadata().and_then(|meta| meta.modified()).ok();
        left_time
            .cmp(&right_time)
            .then_with(|| left.file_name().cmp(&right.file_name()))
    });
    Ok(files)
}

fn quarantine(root: &Path, file: &Path, identifier: &str) -> Result<(), String> {
    let directory = rejected(root);
    fs::create_dir_all(&directory)
        .map_err(|error| format!("create {}: {error}", directory.display()))?;
    let stamp = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_secs())
        .unwrap_or_default();
    let target = directory.join(format!("{identifier}.{stamp}.json"));
    if target.exists() {
        let _ = fs::remove_file(file);
    } else {
        fs::rename(file, target)
            .map_err(|error| format!("quarantine {}: {error}", file.display()))?;
    }
    Ok(())
}

fn is_old(path: &Path) -> bool {
    let Ok(metadata) = fs::metadata(path) else {
        return false;
    };
    let Ok(modified) = metadata.modified() else {
        return false;
    };
    modified
        .elapsed()
        .map(|age| age.as_secs() > STALE_CLAIM_SECONDS)
        .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::*;

    struct TestRoot(PathBuf);

    impl TestRoot {
        fn new(name: &str) -> Self {
            let path = std::env::temp_dir().join(format!(
                "turboist-share-{name}-{}-{}",
                std::process::id(),
                SystemTime::now()
                    .duration_since(UNIX_EPOCH)
                    .unwrap()
                    .as_nanos()
            ));
            fs::create_dir_all(&path).unwrap();
            Self(path)
        }
    }

    impl Drop for TestRoot {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    fn envelope(id: &str, url: Option<&str>, title: Option<&str>) -> SharedDraftEnvelope {
        SharedDraftEnvelope {
            schema: SCHEMA.to_string(),
            schema_version: SCHEMA_VERSION,
            id: id.to_string(),
            captured_at: "2026-11-26T12:00:00.000Z".to_string(),
            source: None,
            draft: SharedDraftPayload {
                url: url.map(str::to_string),
                title: title.map(str::to_string),
                text: None,
            },
        }
    }

    fn write_envelope(root: &Path, envelope: &SharedDraftEnvelope) {
        prepare(root).unwrap();
        fs::write(
            inbox(root).join(format!("{}.json", envelope.id)),
            serde_json::to_vec(envelope).unwrap(),
        )
        .unwrap();
    }

    fn sample_id(suffix: u8) -> String {
        format!("00000000-0000-4000-8000-0000000000{suffix:02x}")
    }

    #[test]
    fn an_error_after_a_successful_claim_does_not_hide_the_claimed_draft() {
        let root = TestRoot::new("partial-claim");
        let first = envelope(&sample_id(1), None, Some("first"));
        let second = envelope(&sample_id(2), None, Some("second"));
        write_envelope(&root.0, &first);
        write_envelope(&root.0, &second);
        let file = inbox(&root.0).join(format!("{}.json", second.id));
        fs::write(file, b"invalid JSON").unwrap();
        use std::os::unix::fs::PermissionsExt;
        let directory = rejected(&root.0);
        fs::set_permissions(&directory, fs::Permissions::from_mode(0o500)).unwrap();
        let result = take_pending_in(&root.0, 2);
        fs::set_permissions(&directory, fs::Permissions::from_mode(0o700)).unwrap();
        assert!(inbox(&root.0).join(format!("{}.json", second.id)).exists());
        assert_eq!(result.unwrap(), vec![first]);
    }

    #[test]
    fn a_failed_quarantine_releases_the_envelope_and_its_claim() {
        let root = TestRoot::new("quarantine-failure");
        let id = sample_id(10);
        write_envelope(&root.0, &envelope(&id, Some("https://example.com/a"), None));
        let file = inbox(&root.0).join(format!("{id}.json"));
        fs::write(&file, b"invalid JSON").unwrap();
        use std::os::unix::fs::PermissionsExt;
        let directory = rejected(&root.0);
        fs::set_permissions(&directory, fs::Permissions::from_mode(0o500)).unwrap();
        let result = take_pending_in(&root.0, 10);
        fs::set_permissions(&directory, fs::Permissions::from_mode(0o700)).unwrap();

        assert!(result.unwrap().is_empty());
        // The envelope went back to the inbox, with no claim blocking a retry.
        assert!(inbox(&root.0).join(format!("{id}.json")).exists());
        assert!(!processing(&root.0).join(format!("{id}.json")).exists());
        assert!(fs::read_dir(claims(&root.0)).unwrap().next().is_none());

        write_envelope(&root.0, &envelope(&id, Some("https://example.com/a"), None));
        let retried = take_pending_in(&root.0, 10).unwrap();
        assert_eq!(retried.len(), 1);
        assert_eq!(retried[0].id, id);
    }

    #[test]
    fn claims_once_and_acknowledges() {
        let root = TestRoot::new("claim");
        let id = sample_id(1);
        write_envelope(
            &root.0,
            &envelope(&id, Some("https://example.com/a"), Some("A")),
        );

        let first = take_pending_in(&root.0, 10).unwrap();
        assert_eq!(first.len(), 1);
        assert_eq!(first[0].id, id);
        assert!(take_pending_in(&root.0, 10).unwrap().is_empty());

        acknowledge_in(&root.0, &id).unwrap();
        assert!(delivered(root.0.as_path())
            .join(format!("{id}.json"))
            .exists());
        assert!(!processing(root.0.as_path())
            .join(format!("{id}.json"))
            .exists());
    }

    #[test]
    fn delivered_identifiers_are_not_replayed() {
        let root = TestRoot::new("dedup");
        let id = sample_id(2);
        write_envelope(&root.0, &envelope(&id, Some("https://example.com/a"), None));
        take_pending_in(&root.0, 10).unwrap();
        acknowledge_in(&root.0, &id).unwrap();
        write_envelope(&root.0, &envelope(&id, Some("https://example.com/a"), None));

        assert!(take_pending_in(&root.0, 10).unwrap().is_empty());
        assert!(!inbox(root.0.as_path()).join(format!("{id}.json")).exists());
    }

    #[test]
    fn recovers_a_dead_consumer_claim() {
        let root = TestRoot::new("recover");
        let id = sample_id(3);
        prepare(&root.0).unwrap();
        fs::write(
            processing(root.0.as_path()).join(format!("{id}.json")),
            serde_json::to_vec(&envelope(&id, Some("https://example.com/a"), None)).unwrap(),
        )
        .unwrap();
        fs::write(
            claims(root.0.as_path()).join(format!("{id}.2147483647")),
            b"dead",
        )
        .unwrap();

        let items = take_pending_in(&root.0, 10).unwrap();
        assert_eq!(items.len(), 1);
        assert_eq!(items[0].id, id);
    }

    #[test]
    fn rejects_a_bad_schema_without_delivering_it() {
        let root = TestRoot::new("schema");
        let id = sample_id(4);
        let mut value = envelope(&id, Some("https://example.com/a"), None);
        value.schema_version = 99;
        write_envelope(&root.0, &value);

        assert!(take_pending_in(&root.0, 10).unwrap().is_empty());
        let rejected_files = fs::read_dir(rejected(root.0.as_path())).unwrap().count();
        assert_eq!(rejected_files, 1);
    }

    #[test]
    fn rejects_a_non_http_url() {
        let root = TestRoot::new("url");
        let id = sample_id(5);
        write_envelope(&root.0, &envelope(&id, Some("file:///tmp/a"), None));
        assert!(take_pending_in(&root.0, 10).unwrap().is_empty());
    }

    #[test]
    fn a_full_queue_leaves_unclaimed_drafts_available_for_later_pickup() {
        let root = TestRoot::new("queue-capacity");
        let queue = ShareInbox::default();
        let items: Vec<_> = (0..=MAX_QUEUED_ENVELOPES)
            .map(|i| envelope(&sample_id(i as u8), None, Some("draft")))
            .collect();
        for item in &items[..MAX_QUEUED_ENVELOPES] {
            write_envelope(&root.0, item);
        }
        let take = |limit| take_pending_in(&root.0, limit);
        assert_eq!(
            queue.fill(usize::MAX, take).unwrap().len(),
            MAX_QUEUED_ENVELOPES
        );
        let extra = items.last().unwrap();
        write_envelope(&root.0, extra);
        assert!(queue.fill(16, take).unwrap().is_empty());
        assert!(inbox(&root.0).join(format!("{}.json", extra.id)).exists());
        queue
            .finish(&items[0].id, |id| acknowledge_in(&root.0, id))
            .unwrap();
        assert_eq!(queue.fill(16, take).unwrap(), vec![extra.clone()]);
    }

    #[test]
    fn the_queue_keeps_each_identifier_once() {
        let inbox = ShareInbox::default();
        let id = sample_id(6);
        let item = envelope(&id, Some("https://example.com/a"), None);
        assert_eq!(inbox.offer(vec![item.clone()]).len(), 1);
        assert!(inbox.offer(vec![item.clone()]).is_empty());
        assert_eq!(inbox.snapshot().len(), 1);
        assert_eq!(inbox.snapshot()[0].id, id);
    }

    #[test]
    fn the_queue_releases_an_acknowledged_identifier() {
        let inbox = ShareInbox::default();
        let first = sample_id(7);
        let second = sample_id(8);
        inbox.offer(vec![
            envelope(&first, Some("https://example.com/a"), None),
            envelope(&second, Some("https://example.com/b"), None),
        ]);
        assert_eq!(inbox.snapshot().len(), 2);
        inbox.finish(&first, |_| Ok(())).unwrap();
        let remaining = inbox.snapshot();
        assert_eq!(remaining.len(), 1);
        assert_eq!(remaining[0].id, second);
    }

    #[test]
    fn a_released_identifier_can_be_queued_again() {
        let inbox = ShareInbox::default();
        let id = sample_id(9);
        let item = envelope(&id, Some("https://example.com/a"), None);
        inbox.offer(vec![item.clone()]);
        inbox.finish(&id, |_| Ok(())).unwrap();
        assert_eq!(inbox.offer(vec![item]).len(), 1);
    }
}
