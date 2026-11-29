//! Quick Add panel window.
//!
//! The panel is a second, normally hidden window. A global shortcut (or an
//! explicit command) shows and focuses it over the active app; Esc hides it and
//! gives focus back. The clipboard is read only through an explicit command and
//! exactly once per call, never while opening.

use std::sync::atomic::{AtomicBool, Ordering};

use serde::Serialize;
use tauri::{AppHandle, Emitter, Manager, State, WebviewWindow};

pub const PANEL_LABEL: &str = "quick-add";
pub const MAIN_LABEL: &str = "main";
pub const OPEN_EVENT: &str = "quick-add-open";

/// Pending "open with paste" request. The panel consumes it with
/// `desktop_quick_add_take_paste`, which makes a repeated open-only press cancel
/// an unconsumed paste instead of replaying it later.
#[derive(Default)]
pub struct QuickAdd {
    paste_pending: AtomicBool,
}

impl QuickAdd {
    /// Record what the next open should do. An open-only press also clears a
    /// paste request that arrived before the panel was ready.
    pub fn request(&self, paste: bool) {
        self.paste_pending.store(paste, Ordering::SeqCst);
    }

    /// Consume the request; each request is delivered at most once.
    pub fn take_paste(&self) -> bool {
        self.paste_pending.swap(false, Ordering::SeqCst)
    }

    pub fn paste_pending(&self) -> bool {
        self.paste_pending.load(Ordering::SeqCst)
    }
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct OpenEventPayload {
    pub paste: bool,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct PanelStatus {
    pub visible: bool,
    pub focused: bool,
    pub paste_pending: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum ClipboardKind {
    Text,
    Empty,
    Unsupported,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ClipboardPayload {
    pub kind: ClipboardKind,
    pub text: Option<String>,
}

/// Whether Esc should hand focus back to the main window or leave the app.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FocusTarget {
    MainWindow,
    PreviousApp,
}

/// A visible, non-minimized main window is the sensible focus target; otherwise
/// the panel was the only window on screen and the whole app goes away so macOS
/// returns activation to the previously active app.
pub fn focus_target(main_visible: bool, main_minimized: bool) -> FocusTarget {
    if main_visible && !main_minimized {
        FocusTarget::MainWindow
    } else {
        FocusTarget::PreviousApp
    }
}

/// Map one clipboard read to what the panel can understand. A clipboard holding
/// no text (empty, or an image-only payload) is `Empty`; a failed read is
/// `Unsupported`. Neither is an error the panel should close over.
pub fn classify_clipboard(result: Result<String, arboard::Error>) -> ClipboardPayload {
    match result {
        Ok(text) if text.trim().is_empty() => ClipboardPayload {
            kind: ClipboardKind::Empty,
            text: None,
        },
        Ok(text) => ClipboardPayload {
            kind: ClipboardKind::Text,
            text: Some(text),
        },
        Err(arboard::Error::ContentNotAvailable) => ClipboardPayload {
            kind: ClipboardKind::Empty,
            text: None,
        },
        Err(_) => ClipboardPayload {
            kind: ClipboardKind::Unsupported,
            text: None,
        },
    }
}

fn panel_status(app: &AppHandle) -> PanelStatus {
    let window = app.get_webview_window(PANEL_LABEL);
    let visible = window
        .as_ref()
        .and_then(|window| window.is_visible().ok())
        .unwrap_or(false);
    let focused = window
        .as_ref()
        .and_then(|window| window.is_focused().ok())
        .unwrap_or(false);
    PanelStatus {
        visible,
        focused,
        paste_pending: app.state::<QuickAdd>().paste_pending(),
    }
}

/// Top-left corner that centers `size` inside an area placed at `origin`. All
/// four values share one coordinate space, normally screen points.
pub fn centered_origin(origin: (f64, f64), area: (f64, f64), size: (f64, f64)) -> (f64, f64) {
    (
        origin.0 + (area.0 - size.0) / 2.0,
        origin.1 + (area.1 - size.1) / 2.0,
    )
}

/// Center the panel in the work area of the screen holding the pointer, so the
/// shortcut opens it where the user is working. Recentering on every open also
/// corrects a position left behind by a screen that was reconfigured, added or
/// removed after launch.
#[cfg(target_os = "macos")]
fn place_panel(window: &WebviewWindow) -> tauri::Result<()> {
    use objc2::MainThreadMarker;
    use objc2_app_kit::{NSEvent, NSScreen, NSWindow};

    window.with_webview(|webview| {
        let Some(mtm) = MainThreadMarker::new() else {
            return;
        };
        // SAFETY: the callback runs on the main thread and the webview owns a
        // live NSWindow for its duration.
        let native = unsafe { &*webview.ns_window().cast::<NSWindow>() };
        let cursor = NSEvent::mouseLocation();
        let screen = NSScreen::screens(mtm)
            .to_vec()
            .into_iter()
            .find(|screen| {
                // AppKit screen points, bottom-left origin.
                let frame = screen.frame();
                cursor.x >= frame.origin.x
                    && cursor.x < frame.origin.x + frame.size.width
                    && cursor.y >= frame.origin.y
                    && cursor.y < frame.origin.y + frame.size.height
            })
            .or_else(|| NSScreen::mainScreen(mtm));
        let Some(screen) = screen else {
            return;
        };
        let area = screen.visibleFrame();
        let mut frame = native.frame();
        let (x, y) = centered_origin(
            (area.origin.x, area.origin.y),
            (area.size.width, area.size.height),
            (frame.size.width, frame.size.height),
        );
        frame.origin.x = x;
        frame.origin.y = y;
        native.setFrame_display(frame, true);
    })
}

#[cfg(not(target_os = "macos"))]
fn place_panel(window: &WebviewWindow) -> tauri::Result<()> {
    window.center()
}

/// Show and focus the panel over the active app. The window already exists
/// (created hidden at startup), so this never reloads the panel and never reads
/// the clipboard by itself.
pub fn show(app: &AppHandle, paste: bool) -> Result<PanelStatus, String> {
    app.state::<QuickAdd>().request(paste);
    let window = app
        .get_webview_window(PANEL_LABEL)
        .ok_or_else(|| "quick add panel is not available".to_string())?;
    if let Err(error) = place_panel(&window) {
        eprintln!("quick-add placement: {error}");
    }
    window
        .show()
        .map_err(|error| format!("show quick add panel: {error}"))?;
    let _ = window.set_always_on_top(true);
    window
        .set_focus()
        .map_err(|error| format!("focus quick add panel: {error}"))?;
    let _ = app.emit(OPEN_EVENT, OpenEventPayload { paste });
    Ok(panel_status(app))
}

/// Hide the panel and return focus. The draft lives in the window and survives
/// because the window is hidden, never destroyed.
pub fn hide(app: &AppHandle) -> Result<PanelStatus, String> {
    let window = app
        .get_webview_window(PANEL_LABEL)
        .ok_or_else(|| "quick add panel is not available".to_string())?;
    let main = app.get_webview_window(MAIN_LABEL);
    let main_visible = main
        .as_ref()
        .and_then(|window| window.is_visible().ok())
        .unwrap_or(false);
    let main_minimized = main
        .as_ref()
        .and_then(|window| window.is_minimized().ok())
        .unwrap_or(false);
    window
        .hide()
        .map_err(|error| format!("hide quick add panel: {error}"))?;
    match focus_target(main_visible, main_minimized) {
        FocusTarget::MainWindow => {
            if let Some(main) = main {
                let _ = main.set_focus();
            }
        }
        FocusTarget::PreviousApp => {
            // Only the panel was on screen. Hiding the app lets macOS activate
            // the app the user came from.
            let _ = app.hide();
        }
    }
    Ok(panel_status(app))
}

/// Ask the panel to become an auxiliary overlay: it joins every Space and may
/// appear over a full-screen app. Tauri's own `visibleOnAllWorkspaces` only sets
/// `CanJoinAllSpaces`, so the full-screen bit is added here.
#[cfg(target_os = "macos")]
pub fn enable_overlay_behavior(app: &AppHandle) {
    let Some(window) = app.get_webview_window(PANEL_LABEL) else {
        return;
    };
    let Ok(pointer) = window.ns_window() else {
        return;
    };
    if pointer.is_null() {
        return;
    }
    let ns_window = pointer as *mut objc2::runtime::AnyObject;
    // SAFETY: `ns_window` is the live NSWindow owned by the panel window, and the
    // calls only read and write its collection behaviour on the main thread.
    unsafe {
        let current: usize = objc2::msg_send![ns_window, collectionBehavior];
        // CanJoinAllSpaces | Stationary | FullScreenAuxiliary
        let behavior = current | (1 << 0) | (1 << 4) | (1 << 8);
        let _: () = objc2::msg_send![ns_window, setCollectionBehavior: behavior];
    }
}

#[tauri::command]
pub fn desktop_quick_add_open(app: AppHandle, paste: bool) -> Result<PanelStatus, String> {
    show(&app, paste)
}

#[tauri::command]
pub fn desktop_quick_add_hide(app: AppHandle) -> Result<PanelStatus, String> {
    hide(&app)
}

#[tauri::command]
pub fn desktop_quick_add_status(app: AppHandle) -> PanelStatus {
    panel_status(&app)
}

#[tauri::command]
pub fn desktop_quick_add_take_paste(state: State<'_, QuickAdd>) -> bool {
    state.take_paste()
}

/// One explicit clipboard read. The panel calls this only for the paste button,
/// the paste shortcut and the open-with-paste action.
#[tauri::command]
pub async fn desktop_clipboard_read_text() -> Result<ClipboardPayload, String> {
    let read = tauri::async_runtime::spawn_blocking(|| {
        let mut clipboard = arboard::Clipboard::new()?;
        clipboard.get_text()
    })
    .await
    .map_err(|error| format!("clipboard task failed: {error}"))?;
    Ok(classify_clipboard(read))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn open_only_never_requests_a_paste() {
        let state = QuickAdd::default();
        state.request(false);
        assert!(!state.take_paste());
        assert!(!state.paste_pending());
    }

    #[test]
    fn a_paste_request_is_delivered_once() {
        let state = QuickAdd::default();
        state.request(true);
        assert!(state.take_paste());
        assert!(!state.take_paste());
    }

    #[test]
    fn an_open_only_press_cancels_an_unconsumed_paste() {
        let state = QuickAdd::default();
        state.request(true);
        state.request(false);
        assert!(!state.take_paste());
    }

    #[test]
    fn esc_returns_to_the_main_window_only_when_it_is_on_screen() {
        assert_eq!(focus_target(true, false), FocusTarget::MainWindow);
        assert_eq!(focus_target(false, false), FocusTarget::PreviousApp);
        assert_eq!(focus_target(true, true), FocusTarget::PreviousApp);
        assert_eq!(focus_target(false, true), FocusTarget::PreviousApp);
    }

    #[test]
    fn the_panel_is_centered_inside_the_screen() {
        assert_eq!(
            centered_origin((0.0, 0.0), (1512.0, 982.0), (640.0, 248.0)),
            (436.0, 367.0)
        );
    }

    #[test]
    fn a_screen_offset_is_kept_when_centering() {
        assert_eq!(
            centered_origin((-1512.0, 400.0), (1512.0, 982.0), (640.0, 248.0)),
            (-1076.0, 767.0)
        );
    }

    #[test]
    fn clipboard_text_is_passed_through() {
        let payload = classify_clipboard(Ok("  https://example.com/a  ".into()));
        assert_eq!(payload.kind, ClipboardKind::Text);
        assert_eq!(payload.text.as_deref(), Some("  https://example.com/a  "));
    }

    #[test]
    fn a_blank_clipboard_is_empty() {
        let payload = classify_clipboard(Ok("   \n ".into()));
        assert_eq!(payload.kind, ClipboardKind::Empty);
        assert!(payload.text.is_none());
    }

    #[test]
    fn a_clipboard_without_text_format_is_empty() {
        let payload = classify_clipboard(Err(arboard::Error::ContentNotAvailable));
        assert_eq!(payload.kind, ClipboardKind::Empty);
        assert!(payload.text.is_none());
    }

    #[test]
    fn a_failed_read_is_unsupported() {
        let payload = classify_clipboard(Err(arboard::Error::ClipboardOccupied));
        assert_eq!(payload.kind, ClipboardKind::Unsupported);
        assert!(payload.text.is_none());
    }
}
