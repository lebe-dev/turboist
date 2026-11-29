use tauri::WebviewWindow;

pub(super) fn show_main(window: &WebviewWindow) -> tauri::Result<()> {
    set_titlebar_visible(window, false)?;
    window.show()?;
    window.set_focus()
}

#[tauri::command]
pub(super) fn desktop_set_titlebar_visible(
    window: WebviewWindow,
    visible: bool,
) -> Result<(), String> {
    if window.label() != crate::quick_add::MAIN_LABEL {
        return Err("title bar controls are only available for the main window".into());
    }
    set_titlebar_visible(&window, visible).map_err(|error| error.to_string())
}

#[cfg(target_os = "macos")]
fn set_titlebar_visible(window: &WebviewWindow, visible: bool) -> tauri::Result<()> {
    use objc2_app_kit::{NSWindow, NSWindowButton, NSWindowTitleVisibility};
    use tauri::TitleBarStyle;

    // Keep the native titled/resizable frame. Removing decorations removes the
    // AX fullscreen button; tiling managers such as AeroSpace then float it.
    window.set_title_bar_style(if visible {
        TitleBarStyle::Visible
    } else {
        TitleBarStyle::Overlay
    })?;
    window.with_webview(move |webview| {
        // SAFETY: Tauri runs this callback on the main thread and the webview
        // owns a live AppKit NSWindow for the duration of the callback.
        let native = unsafe { &*webview.ns_window().cast::<NSWindow>() };
        native.setTitleVisibility(if visible {
            NSWindowTitleVisibility::Visible
        } else {
            NSWindowTitleVisibility::Hidden
        });
        for kind in [
            NSWindowButton::CloseButton,
            NSWindowButton::MiniaturizeButton,
            NSWindowButton::ZoomButton,
        ] {
            if let Some(button) = native.standardWindowButton(kind) {
                // Hiding the views keeps the controls enabled in accessibility.
                button.setHidden(!visible);
            }
        }
    })
}

#[cfg(not(target_os = "macos"))]
fn set_titlebar_visible(window: &WebviewWindow, visible: bool) -> tauri::Result<()> {
    window.set_decorations(visible)
}
