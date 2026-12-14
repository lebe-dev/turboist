# Proposal

## Why

Adding links through the Turboist web interface is inconvenient because `QuickAddDialog` does not fetch page metadata before saving, forcing the user to fill in the title and description manually or rely on the post-save background worker without seeing or editing the result. The backend preview endpoint (`POST /api/v1/link-preview`) and debounced preview scheduler already exist for the desktop quick-add panel, so unifying both surfaces around one shared implementation removes duplication and gives web and desktop the same link-capture experience.

## What Changes

- Move the debounced link-preview scheduler out of the desktop-only folder into a shared frontend utility and extend it to expose an in-flight loading state.
- Wire `QuickAddDialog` (used across web, the desktop main window, and PWA `/share`) to the shared link-preview scheduler so pasting or opening with a bare public `https://` URL automatically fills untouched title and description fields while preserving the source URL in the description.
- Gate client preview requests on `appSettings.linkTitles.enabled` in both `QuickAddDialog` and the desktop quick-add panel to avoid unnecessary `503` calls when link titles are turned off.
- Run `QuickAddDialog` auto-label and project suggestion matching against the full draft text (`title`, `description`, and source `url`) so domain-based rules continue to match after preview replaces the title.
- Show a lightweight, non-blocking loading indicator in both `QuickAddDialog` and the desktop quick-add panel while a preview request is in flight (useful on slow networks).

## Capabilities

### New Capabilities

- `quick-add-link-preview`: Shared pre-save link metadata preview, loading feedback, touched-field preservation, and suggestion matching across `QuickAddDialog` and the desktop quick-add panel.

### Modified Capabilities

None.

## Impact

- Frontend shared utilities: `frontend/src/lib/utils/linkPreview.ts` (moved from `frontend/src/lib/desktop/linkPreview.ts`) and its unit tests.
- Frontend web / main window UI: `frontend/src/lib/components/task/QuickAddDialog.svelte` and its tests.
- Frontend desktop quick-add panel: `frontend/src/lib/desktop/quickAddPanel.svelte.ts`, `frontend/src/routes/quick-add-panel/+page.svelte`, and their tests.
- Localization files: shared `en` and `ru` strings for the lightweight loading indicator.
- Backend: no changes required; reuses `POST /api/v1/link-preview` and the existing `linktitle` background fallback worker.
