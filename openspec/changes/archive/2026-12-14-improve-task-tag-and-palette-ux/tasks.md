# Tasks

## 1. Remove tags on web and desktop

- [x] 1.1 Add an optional `onRemove` callback and a hover/focus-revealed remove control to `frontend/src/lib/components/task/LabelChips.svelte`; verify with a component test that the control appears on hover/focus and calls the callback with the label.
- [x] 1.2 Add a `removeTaskLabel` helper in `frontend/src/lib/utils/taskActions.ts` that sends the remaining label names plus `removedAutoLabels` for automatic labels, and wire it through `TaskItem.svelte`; verify with a unit test covering manual labels, auto-labels, and the completed task case.
- [x] 1.3 Apply the same hover/focus behavior to the task detail page chips in `frontend/src/routes/(app)/task/[id]/+page.svelte` while keeping the existing toggle behavior; verify the task page test or manual check removes a tag without opening the picker.
- [x] 1.4 Add English and Russian strings for the remove control's accessible name; verify `just lint-frontend` passes.

## 2. Remove tags on Android

- [x] 2.1 Add a clickable tag chip with a "Remove tag" action to `TaskRow.kt` and an optional `onRemoveLabel(task, label)` callback; verify with a Compose or presenter test that tapping a chip exposes the action.
- [x] 2.2 Carry the callback through `TaskListCallbacks` and every in-scope host (Today, Tomorrow, Week, project, task details) and implement it as an `edit` call with the remaining label names; verify an Android test confirms the queued `TaskEdit` drops the label and preserves the rest.
- [x] 2.3 Add the "Remove tag" string resource and check that screens without a write path keep static chips; verify `just test-android` and `just lint-android` pass.

## 3. Show projects in the quick switcher

- [x] 3.1 Extend `RecentEntry` and `RecentTaskSnapshot` with optional project fields, update `taskToRecentEntry` and the entry validator, and keep older stored entries loading; verify with `recentItems` unit tests including a legacy payload.
- [x] 3.2 Render the owning project for recents and search results in `QuickSwitcher.svelte`, resolving the current project title with the stored title as fallback and showing the Inbox for inbox tasks; verify with `QuickSwitcher` tests for a recent task, a search result, and an inbox task.
- [x] 3.3 Remove the unused project-resolution path if the subtitle logic is replaced and confirm `just test-frontend` and `just lint-frontend` pass.

## 4. Confirm sign-out from the user menu

- [x] 4.1 Change `runLogout` to confirm unconditionally with the unsent count and update its unit tests for confirm, cancel, and unsent cases.
- [x] 4.2 Reuse the sidebar's `ConfirmDestructiveDialog` for a plain sign-out confirmation, switching the message when unsent changes exist, and add English and Russian strings; verify clicking "Log out" opens the dialog and cancelling keeps the session.
- [x] 4.3 Confirm the desktop shell reaches the same confirmation because it renders the same sidebar; verify with `just test-frontend`.

## 5. Inherit labels on API and MCP task creation

- [x] 5.1 Fill omitted labels in `TaskService.Create` from the parent task, or from the project when there is no parent, leaving explicit arrays untouched; verify new service tests for project inheritance, parent inheritance, empty parent, and explicit empty labels.
- [x] 5.2 Remove the duplicated parent-label lookup from the subtask handler and verify `just test-backend` still passes the existing subtask tests.
- [x] 5.3 Cover the REST project-task and subtask routes and an MCP tool call in handler tests; verify the created responses carry the inherited labels.
- [x] 5.4 Document the inheritance rule in `API.md` and regenerate `api/openapi.yaml` if request descriptions change; verify `just test-backend` including the OpenAPI freshness test.

## 6. Integration verification

- [x] 6.1 Run `just test` and `just lint` and verify all components pass with the four changes combined.
- [x] 6.2 Manually verify on web and desktop that a tag can be removed from Today, Tomorrow, Week, a project, and the task page, that the palette shows projects for recents, and that sign-out asks for confirmation.
- [x] 6.3 Manually verify on Android that tapping a tag removes it from Today, Tomorrow, Week, a project, and task details, and that the removed tag stays gone after sync.
