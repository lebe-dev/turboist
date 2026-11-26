//! Configurable global shortcuts for the Quick Add panel.
//!
//! Two actions are registered app-wide: open the panel, and open it with one
//! explicit clipboard paste. Settings live in `shortcuts.json` under the app
//! config directory, so a shortcut conflict can be fixed without a rebuild.
//! The webview has no shortcut permissions: registration is Rust-only.

use std::fs;
use std::path::{Path, PathBuf};
use std::str::FromStr;
use std::sync::Mutex;

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Manager, State};
use tauri_plugin_global_shortcut::{GlobalShortcutExt, Modifiers, Shortcut, ShortcutState};

pub const CONFIG_FILE: &str = "shortcuts.json";
pub const DEFAULT_OPEN: &str = "CommandOrControl+Shift+Space";
pub const DEFAULT_OPEN_WITH_PASTE: &str = "CommandOrControl+Alt+Shift+Space";

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct ShortcutSettings {
    pub open: String,
    pub open_with_paste: String,
}

impl Default for ShortcutSettings {
    fn default() -> Self {
        Self {
            open: DEFAULT_OPEN.to_string(),
            open_with_paste: DEFAULT_OPEN_WITH_PASTE.to_string(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ShortcutStatus {
    pub accelerator: String,
    pub registered: bool,
    pub error: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ShortcutsStatus {
    pub open: ShortcutStatus,
    /// Readable location of the settings file, for the user-facing help.
    pub config_path: String,
    pub open_with_paste: ShortcutStatus,
    /// Set when the file exists but could not be read; defaults were registered
    /// and the file was left alone.
    pub load_error: Option<String>,
}

pub struct Shortcuts {
    path: PathBuf,
    inner: Mutex<Inner>,
}

struct Inner {
    settings: ShortcutSettings,
    open: ShortcutStatus,
    open_with_paste: ShortcutStatus,
    load_error: Option<String>,
}

/// Parse one accelerator and enforce the rules a global capture shortcut needs:
/// a valid key, and at least one non-Shift modifier so ordinary typing is never
/// captured.
pub fn parse_accelerator(raw: &str) -> Result<Shortcut, String> {
    let raw = raw.trim();
    if raw.is_empty() {
        return Err("shortcut is empty".into());
    }
    let shortcut = Shortcut::from_str(raw).map_err(|error| format!("invalid shortcut: {error}"))?;
    if shortcut.mods.is_empty() || !uses_action_modifier(shortcut.mods) {
        return Err(format!("shortcut needs Command, Control or Option: {raw}"));
    }
    Ok(shortcut)
}

fn uses_action_modifier(modifiers: Modifiers) -> bool {
    modifiers.contains(Modifiers::SUPER)
        || modifiers.contains(Modifiers::CONTROL)
        || modifiers.contains(Modifiers::ALT)
}

fn validate_settings(settings: &ShortcutSettings) -> Result<(), String> {
    let open = parse_accelerator(&settings.open)?;
    let open_with_paste = parse_accelerator(&settings.open_with_paste)?;
    if open == open_with_paste {
        return Err("the two shortcuts must differ".into());
    }
    Ok(())
}

fn load_settings(path: &Path) -> Result<Option<ShortcutSettings>, String> {
    let raw = match fs::read_to_string(path) {
        Ok(raw) => raw,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(format!("read {}: {error}", path.display())),
    };
    let settings =
        serde_json::from_str(&raw).map_err(|error| format!("parse {}: {error}", path.display()))?;
    validate_settings(&settings)
        .map_err(|error| format!("validate {}: {error}", path.display()))?;
    Ok(Some(settings))
}

fn save_settings(path: &Path, settings: &ShortcutSettings) -> Result<(), String> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)
            .map_err(|error| format!("create {}: {error}", parent.display()))?;
    }
    let raw = serde_json::to_string_pretty(settings).map_err(|error| error.to_string())?;
    let temporary = path.with_extension("json.tmp");
    fs::write(&temporary, format!("{raw}\n"))
        .map_err(|error| format!("write {}: {error}", temporary.display()))?;
    fs::rename(&temporary, path).map_err(|error| format!("replace {}: {error}", path.display()))
}

fn registration_error(message: &str) -> String {
    format!("{message} (the combination is probably used by another app)")
}

fn register_one(app: &AppHandle, accelerator: &str, paste: bool) -> ShortcutStatus {
    let parsed = match parse_accelerator(accelerator) {
        Ok(parsed) => parsed,
        Err(error) => {
            return ShortcutStatus {
                accelerator: accelerator.to_string(),
                registered: false,
                error: Some(error),
            }
        }
    };
    match app
        .global_shortcut()
        .on_shortcut(parsed, move |app, _shortcut, event| {
            if event.state() == ShortcutState::Pressed {
                if let Err(error) = crate::quick_add::show(app, paste) {
                    eprintln!("quick-add shortcut: {error}");
                }
            }
        }) {
        Ok(()) => ShortcutStatus {
            accelerator: accelerator.to_string(),
            registered: true,
            error: None,
        },
        Err(error) => ShortcutStatus {
            accelerator: accelerator.to_string(),
            registered: false,
            error: Some(registration_error(&error.to_string())),
        },
    }
}

impl Shortcuts {
    /// Read the settings file (creating it with defaults on first run) and
    /// register both shortcuts. Registration failures are reported in the status
    /// and never stop the app.
    pub fn install(app: &AppHandle) -> Self {
        let path = app
            .path()
            .app_config_dir()
            .map(|directory| directory.join(CONFIG_FILE))
            .unwrap_or_else(|_| PathBuf::from(CONFIG_FILE));
        let (settings, load_error) = match load_settings(&path) {
            Ok(Some(settings)) => (settings, None),
            Ok(None) => {
                let settings = ShortcutSettings::default();
                let error = save_settings(&path, &settings).err();
                (settings, error)
            }
            Err(error) => (ShortcutSettings::default(), Some(error)),
        };
        let shortcuts = Self {
            path,
            inner: Mutex::new(Inner {
                settings: settings.clone(),
                open: ShortcutStatus {
                    accelerator: settings.open.clone(),
                    registered: false,
                    error: None,
                },
                open_with_paste: ShortcutStatus {
                    accelerator: settings.open_with_paste.clone(),
                    registered: false,
                    error: None,
                },
                load_error: None,
            }),
        };
        shortcuts.apply(app, settings, load_error);
        shortcuts
    }

    fn apply(&self, app: &AppHandle, settings: ShortcutSettings, load_error: Option<String>) {
        let _ = app.global_shortcut().unregister_all();
        let open = register_one(app, &settings.open, false);
        let open_with_paste = register_one(app, &settings.open_with_paste, true);
        let mut inner = self.inner.lock().unwrap();
        inner.settings = settings;
        inner.open = open;
        inner.open_with_paste = open_with_paste;
        inner.load_error = load_error;
    }

    fn status(&self) -> ShortcutsStatus {
        let inner = self.inner.lock().unwrap();
        ShortcutsStatus {
            open: inner.open.clone(),
            open_with_paste: inner.open_with_paste.clone(),
            config_path: self.path.display().to_string(),
            load_error: inner.load_error.clone(),
        }
    }
}

#[tauri::command]
pub fn desktop_shortcuts_status(state: State<'_, Shortcuts>) -> ShortcutsStatus {
    state.status()
}

/// Replace both shortcuts, persist them and report what the OS accepted.
#[tauri::command]
pub fn desktop_shortcuts_set(
    app: AppHandle,
    state: State<'_, Shortcuts>,
    open: String,
    open_with_paste: String,
) -> Result<ShortcutsStatus, String> {
    let settings = ShortcutSettings {
        open: open.trim().to_string(),
        open_with_paste: open_with_paste.trim().to_string(),
    };
    validate_settings(&settings)?;
    save_settings(&state.path, &settings)?;
    state.apply(&app, settings, None);
    Ok(state.status())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn temporary(name: &str) -> PathBuf {
        std::env::temp_dir().join(format!(
            "turboist-shortcuts-{}-{name}.json",
            std::process::id()
        ))
    }

    #[test]
    fn defaults_are_valid_and_distinct() {
        let settings = ShortcutSettings::default();
        validate_settings(&settings).unwrap();
        assert_eq!(settings.open, DEFAULT_OPEN);
        assert_eq!(settings.open_with_paste, DEFAULT_OPEN_WITH_PASTE);
    }

    #[test]
    fn an_action_modifier_is_required() {
        assert!(parse_accelerator(DEFAULT_OPEN).is_ok());
        assert!(parse_accelerator("Control+Alt+K").is_ok());
        assert!(parse_accelerator("Space").is_err());
        assert!(parse_accelerator("Shift+Space").is_err());
        assert!(parse_accelerator("").is_err());
    }

    #[test]
    fn unknown_keys_and_wrong_order_are_rejected() {
        assert!(parse_accelerator("Command+Bogus").is_err());
        assert!(parse_accelerator("Space+Command").is_err());
    }

    #[test]
    fn duplicate_shortcuts_are_rejected() {
        let settings = ShortcutSettings {
            open: "Command+Shift+Space".into(),
            open_with_paste: "command+shift+space".into(),
        };
        assert!(validate_settings(&settings).is_err());
        assert!(validate_settings(&ShortcutSettings {
            open: "Control+Alt+K".into(),
            open_with_paste: "Alt+Control+K".into(),
        })
        .is_err());
    }

    #[test]
    fn semantically_invalid_settings_on_disk_are_reported() {
        let path = temporary("invalid-accelerator");
        let settings = ShortcutSettings {
            open: "Control+Bogus".into(),
            ..ShortcutSettings::default()
        };
        save_settings(&path, &settings).unwrap();
        let result = load_settings(&path);
        fs::remove_file(&path).unwrap();
        assert!(result.is_err());
    }

    #[test]
    fn settings_round_trip_with_camel_case_keys() {
        let path = temporary("round-trip");
        let _ = fs::remove_file(&path);
        let settings = ShortcutSettings {
            open: "Control+Shift+Y".into(),
            open_with_paste: "Control+Alt+Shift+Y".into(),
        };
        save_settings(&path, &settings).unwrap();
        let raw = fs::read_to_string(&path).unwrap();
        assert!(raw.contains("\"openWithPaste\""));
        assert_eq!(load_settings(&path).unwrap(), Some(settings));
        fs::remove_file(&path).unwrap();
    }

    #[test]
    fn a_missing_file_is_not_an_error() {
        let path = temporary("missing");
        let _ = fs::remove_file(&path);
        assert_eq!(load_settings(&path).unwrap(), None);
    }

    #[test]
    fn a_malformed_file_is_reported() {
        let path = temporary("malformed");
        fs::write(&path, "{ not json").unwrap();
        assert!(load_settings(&path).is_err());
        fs::remove_file(&path).unwrap();
    }
}
