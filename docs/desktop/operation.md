# Using the desktop app

The desktop app runs the same workspace as the web client. This page covers what
is specific to macOS: the app lifecycle, the global Quick Add panel, the Share
extension, previews and offline capture.

## Windows and app lifecycle

Turboist has two windows:

- the main window with the workspace and settings;
- the Quick Add panel, created hidden at startup and shown by a global shortcut.

Closing the main window hides it and keeps the app running so the shortcut keeps
working. Clicking the Dock icon shows the main window again. Quit with
Command-Q to end the app; while it runs with no visible window it still answers
shortcuts, and a Share extension can still save a draft for the next launch.

The main window opens without the native title bar. The window button in the
sidebar header, next to the sidebar toggle, shows or hides the title bar and its
traffic lights; the choice is remembered for the next launch. The window remains
resizable and follows the layout assigned by tiling window managers such as
AeroSpace. While the title bar is hidden, drag the top edge of the sidebar or
the top bar to move the window. The About panel shows the app version and the rounded app icon; a dev
build adds the git short hash in parentheses.

## Quick Add panel

### Global shortcuts

| Action | Default |
|---|---|
| Open Quick Add | Command-Shift-Space |
| Open Quick Add and paste the clipboard once | Command-Option-Shift-Space |

Shortcuts are stored in
`~/Library/Application Support/ru.tinyops.turboist.desktop/shortcuts.json`. The
file is created with the defaults on first run:

```json
{
  "open": "CommandOrControl+Shift+Space",
  "openWithPaste": "CommandOrControl+Alt+Shift+Space"
}
```

Open **Settings → Shortcuts** to see and change both combinations. Type an
accelerator such as `Command+Shift+K` and select **Save**. Each combination needs
Command, Control or Option; Shift alone is refused. The two combinations must
differ. Changes are saved on this Mac and applied without restarting. If macOS
cannot register a combination, choose another one or free it and save again. If
the config file cannot be read, the app loads the defaults but leaves the file
untouched until you save.

### Panel keys

- Command-Enter adds the task.
- Esc hides the panel.
- Command-V pastes into a text field; the Paste button reads the clipboard through the app.

### The clipboard is read only on request

Turboist never monitors the clipboard. It reads it once when you press the Paste
button, press Command-V outside a text field, or use the open-with-paste
shortcut. Opening the panel alone reads nothing.

- An empty, image-only or unreadable clipboard leaves the panel open and the draft untouched, with a short notice.
- Text or a link pasted into an empty draft fills the title, description and link.
- If the draft already has content, the panel asks before replacing it: choose "Replace draft" to apply the clipboard or "Keep draft" to ignore it.
- The open-with-paste shortcut pastes once. Pressing it again does not duplicate the text.

### Destinations and submission

The destination defaults to Inbox unless a project rule matches. A destination
chosen by hand always wins. The picker includes up to three recent projects
(from recently opened projects and the projects of recently opened tasks),
recent tasks from this workspace, and projects with open work on Today. Choose a
recent task to add a subtask under it (requires a connection). Each non-empty
title line becomes one task. Command-Enter submits; a draft with no content is
not sent.

### Drag and drop

Drag text or a link from another app onto the panel. It is normalized and applied
with the same rules as a paste, including the replacement choice for a non-empty
draft. Dropping a link into an empty panel fills the link and starts a preview.

## Link previews

When the title is exactly one public `https://` link, the panel asks the server
for the page title and summary after you stop typing (about 600 ms). Typing,
pasting, dropping and sharing a link all use the same rule; prose around a link
does not trigger a preview.

Previews are used only when the server advertises `capabilities.linkPreview` and
link titles are enabled in Settings -> Inbox -> Link titles.

The reply fills the title and description only if you have not edited them, and
only while the draft still shows the requested link. The original link stays in
the description.

Saving never waits for a preview:

- a timeout, a disabled link-title setting, an unreadable page, an older server
  and an offline state all keep the link as typed;
- a reply for a link that has left the draft is discarded;
- a bare link saved without a preview is still enriched by the server after save
  when link titles are enabled;
- if you edit the description before the reply, your text is kept and the source
  link is added on its own line at save time when it is missing.

The panel has no preview spinner or error message. A failed preview is silent by
design.

## System Share

The app installs a Share extension, so Turboist appears in the macOS share sheet
of other applications. The extension has no network access and no credentials:
it writes one draft into the app's shared container, shows "Saved to Turboist.
Open Turboist to review it." and closes. It never opens Turboist and never
creates a task.

- Share a page from Safari or selected text from another app. URL, title and text are used in whatever combination the source supplies.
- Enable the extension once if it is off: System Settings -> General -> Login Items & Extensions -> Sharing, or Extensions -> Share Menu on older releases.

The captured draft appears in the Quick Add panel:

- When Turboist is not running, the envelope waits in the App Group container and is claimed on the next launch.
- When Turboist is running, the shell claims envelopes at startup and whenever the main window gains focus; the panel also claims them each time it opens.
- There is no folder watcher. A share made while the screen is locked, or while the app has no window that can take focus, may not be delivered until you open the panel or launch the app again. The capture is not lost.
- A share does not open the panel by itself.

The panel keeps an accepted share in a durable local queue, so it survives a
quit. If the panel already has a draft, the shared item waits and the notice
offers "Use shared item" or "Keep draft"; the active draft is never replaced
without that choice. A repeated envelope is ignored. The shared draft is only
saved when you submit it, and capture and handoff work offline.

The extension captures the shared fields only. Edits you make in the panel stay
in the window while it is open; after a quit the captured Share fields come back,
not those edits.

Local testing activated the extension through ShareKit and verified the app-side
handoff. The manual Safari and second-app path on a clean signed install, and the
System Settings state, are checked during release acceptance.

## Inbox and offline capture

A capture with no destination goes to Inbox. This is also the offline default: if
no project rule matched and you did not choose a project, the task is queued for
Inbox.

When the server is unreachable, the panel saves the capture locally and shows
"Saved offline. It will sync later." Queued captures are replayed while the app
is open; one window at a time drains the queue with a stored idempotency key, so
a task is not created twice. A capture with an explicit project (or a section
chosen in the main window's Quick Add) keeps that destination and replays to the
same project or section. A capture that cannot be queued shows "This capture
cannot be saved offline. Retry when connected." and the draft is kept.

Pending counts are shown in the app. Switching to another account never merges or
deletes the previous account's queue. Signing out discards the active account's
cache and queue only after confirmation.

## Backup and restore

Backup and restore are not available in the desktop app. Settings -> Backup &
Restore shows a note and hides the download, restore and include-settings
controls. Use the web or iOS app for backups.

## Panel draft durability

The panel window is hidden, not destroyed, so a draft survives Esc and closing
the panel. A quit ends the process:

- text typed into the panel is lost on quit;
- a Share that has not been submitted is restored from the durable queue, with its captured fields;
- a successful submission clears the draft, while a failed submission keeps it.
