# Tasks

## 1. Shared Link Preview Scheduler

- [ ] 1.1 Move `frontend/src/lib/desktop/linkPreview.ts` and `frontend/src/lib/desktop/linkPreview.test.ts` to `frontend/src/lib/utils/linkPreview.ts` and `frontend/src/lib/utils/linkPreview.test.ts`, update imports in `frontend/src/lib/desktop/`, and verify `just test-frontend` passes.
- [ ] 1.2 Extend `createLinkPreviewScheduler` in `frontend/src/lib/utils/linkPreview.ts` to track in-flight loading state (entering loading only after debounce when the HTTP request starts, clearing on response, failure, URL change, or `cancel()`) via an `onLoadingChange` callback, add unit tests covering loading lifecycle transitions in `frontend/src/lib/utils/linkPreview.test.ts`, and verify `just test-frontend` passes.
- [ ] 1.3 Add localized loading-indicator strings (e.g. `dialog.quickAdd.fetchingLinkPreview`) to `frontend/locales/en.json` and `frontend/locales/ru.json` and verify locale tests pass with `just test-frontend`.

## 2. Desktop Quick Add Panel Integration

- [ ] 2.1 Wire the scheduler's loading state into `frontend/src/lib/desktop/quickAddPanel.svelte.ts` (exposing `previewLoading`) and render the lightweight loading indicator in `frontend/src/routes/quick-add-panel/+page.svelte`; gate `preview.enabled` on `previewCapable && workspace?.appSettings?.linkTitles?.enabled === true`.
- [ ] 2.2 Add tests in `frontend/src/lib/desktop/quickAddPanelPreview.test.ts` and `frontend/src/routes/quick-add-panel/QuickAddPanel.test.ts` verifying loading state transitions, disabled-setting gating, and non-blocking submit, and verify `just test-frontend` passes.

## 3. QuickAddDialog Integration (Web, Desktop Main Window, PWA Share)

- [ ] 3.1 Wire `createLinkPreviewScheduler`, `applyQuickAddMetadata`, and `withSourceLinkInDescription` into `frontend/src/lib/components/task/QuickAddDialog.svelte`: gate on `appSettingsStore.linkTitles.enabled && !isWrap`, track `sourceUrl` and touched description state, trigger preview on input and on open when `defaultTitle` is a bare public `https://` URL, cancel on `swapFields`, `reset`, close, and `submit`, and render the lightweight loading indicator while in flight.
- [ ] 3.2 Update `detectedAutoLabels` and `suggestedProjects` in `frontend/src/lib/components/task/QuickAddDialog.svelte` to evaluate `quickAddSuggestionText({ title: titles, description, url: sourceUrl })` so domain-based rules match after title replacement.
- [ ] 3.3 Add unit and component tests in `frontend/src/lib/components/task/QuickAddDialog.test.ts` covering paste/input preview, prefilled `/share` bare link on open, loading indicator visibility, disabled-setting gating, touched description preservation with source URL appended on submit, cancel on submit/swap/close, and domain-based auto-label/project suggestions after preview; verify `just test-frontend` passes.

## 4. Verification

- [ ] 4.1 Run `just lint-frontend` and `just test-frontend` (and `just lint` / `just test` before finishing) and verify all checks pass cleanly.
