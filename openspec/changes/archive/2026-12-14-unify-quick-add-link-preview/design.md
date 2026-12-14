# Design

## Context

See [proposal.md](proposal.md) for motivation.

Currently, `POST /api/v1/link-preview` and the post-save `linktitle` background worker already exist on the backend. On the frontend, the debounced scheduler (`frontend/src/lib/desktop/linkPreview.ts`) is platform-agnostic TypeScript with no Tauri dependencies, but is only wired into the desktop floating quick-add panel (`frontend/src/lib/desktop/quickAddPanel.svelte.ts` and `frontend/src/routes/quick-add-panel/+page.svelte`). The main `QuickAddDialog.svelte` (used on web, the desktop main window, and PWA `/share`) does not use link preview at all, and neither surface shows feedback while a preview request is in flight.

## Goals / Non-Goals

**Goals:**
- Share a single link-preview scheduler and metadata-application contract across `QuickAddDialog.svelte` and the desktop quick-add panel.
- Expose an in-flight loading state from the shared scheduler so both surfaces render a consistent, lightweight loading indicator on slow networks.
- Keep `QuickAddDialog.svelte` auto-label and project suggestions working for domain-based rules after preview moves the URL into the description.
- Gate preview requests on `linkTitles.enabled` on the client so disabled workspaces avoid unnecessary `503` calls.

**Non-Goals:**
- Changing the backend `/api/v1/link-preview` handler, timeout, or `linktitle` background worker.
- Adding link preview to `QuickSwitcher.svelte` or introducing a browser extension / bookmarklet.
- Previewing links pasted into the description field or previewing multi-line batch inputs.

## Decisions

### 1. Promote `linkPreview.ts` to `$lib/utils/linkPreview.ts`
- **Decision**: Move `frontend/src/lib/desktop/linkPreview.ts` (and its unit tests) to `frontend/src/lib/utils/linkPreview.ts` alongside `quickAddDraft.ts`, `linkTitles.ts`, and `linkCleanup.ts`, and update imports in `frontend/src/lib/desktop/`.
- **Rationale**: The module only depends on `$lib/api/types` and `$lib/utils/quickAddDraft`. Keeping one shared implementation avoids drift between web and desktop.
- **Alternative considered**: Re-exporting from `$lib/desktop/linkPreview.ts` for `QuickAddDialog.svelte` - rejected because `QuickAddDialog.svelte` is a general UI component and importing from `$lib/desktop/` obscures module boundaries.

### 2. Track in-flight loading state inside `createLinkPreviewScheduler`
- **Decision**: Add an optional `onLoadingChange?: (loading: boolean) => void` callback (and/or `isLoading()` getter) to `createLinkPreviewScheduler` that flips to `true` only when `issue()` actually starts the network request (after the 600ms debounce) and returns to `false` when that request finishes, fails, or is invalidated by `cancel()` / a new draft URL.
- **Rationale**: Centralizing loading-state transitions in the scheduler prevents stale requests from toggling the spinner off prematurely or leaving it stuck on `true` after `cancel()`. Waiting until after debounce avoids visual flicker while typing or pasting and immediately submitting.
- **Alternative considered**: Tracking a separate `loading` boolean in each caller around `linkPreview.preview()` - rejected because it duplicates epoch/cancellation guards across two consumers.

### 3. Gate preview on `linkTitles.enabled` in both surfaces
- **Decision**:
  - In `QuickAddDialog.svelte`: enable preview when `appSettingsStore.linkTitles.enabled` is `true` and `!isWrap`. (Web SPA is embedded in the backend binary, so `/api/v1/link-preview` is always present when the setting is on.)
  - In `routes/quick-add-panel/+page.svelte`: enable preview when `previewCapable && (workspace?.appSettings?.linkTitles?.enabled === true)`.
- **Rationale**: Prevents redundant `503 link_preview_unavailable` network calls while preserving desktop backward compatibility with older servers via `previewCapable`.

### 4. Draft state and touched tracking in `QuickAddDialog.svelte`
- **Decision**: Track `sourceUrl: string | null`, `touchedTitle: boolean`, and `touchedDescription: boolean` inside `QuickAddDialog.svelte`, reset them whenever the dialog opens/resets, mark `touchedDescription = true` on user edits to description, and apply preview replies using `applyQuickAddMetadata` with `{ title: false, description: touchedDescription }` (matching `quickAddPanel.svelte.ts`, since a bare link in the title is a placeholder rather than prose). On submit, when `touchedDescription` is `true`, pass the draft through `withSourceLinkInDescription`.
- **Rationale**: Mirrors the exact invariants already tested for the desktop panel without requiring a full rewrite of `QuickAddDialog.svelte`'s existing reactive fields.
- **Alternative considered**: Replacing `QuickAddDialog.svelte`'s state with `createQuickAddPanel` - rejected because `createQuickAddPanel` owns desktop-specific clipboard, window-hide, and durable Share-queue flows that do not belong in the modal dialog.

### 5. Use `quickAddSuggestionText` in `QuickAddDialog.svelte`
- **Decision**: Pass `quickAddSuggestionText({ title: titles, description, url: sourceUrl })` to `suggestAutoLabelNames` and `matchProjectSuggestions` in `QuickAddDialog.svelte`.
- **Rationale**: Once preview replaces a bare URL in `titles` with the page title, the URL lives in `description` and `sourceUrl`. Matching against `quickAddSuggestionText` keeps domain-based rules working identically to the desktop panel.

## Risks / Trade-offs

- [User pastes a link in `QuickAddDialog` and immediately swaps fields] -> `swapFields()` cancels the scheduler so an in-flight response cannot overwrite the swapped text.
- [Late preview response after dialog closes or resets] -> `onOpenChange(false)`, `reset()`, and `submit()` all call `previewer.cancel()`, advancing the scheduler epoch and clearing the loading indicator.
- [Loading indicator shifts form height on slow networks] -> Render a compact inline muted row / badge with minimal height or reserved slot inside the header/composer area so controls stay clickable and stable.
