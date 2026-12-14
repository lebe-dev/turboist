# Design

## Context

See proposal.md for motivation and the specs for observable behavior.

- Web and desktop share one SvelteKit client. Task rows render labels through `LabelChips.svelte`, which `TaskItem.svelte` places in the meta line. Rows mutate through a `ListMutator` and `updateTaskFields` in `lib/utils/taskActions.ts`. The task detail page renders its own removable chips.
- Android renders tags in `MetaLine` inside `TaskRow.kt`. Lists pass a `TaskListCallbacks` object, and the write path `TaskListActions.edit` accepts a `TaskEdit` with the complete label set; the sync layer already turns a reduced label set into `removedAutoLabels`.
- The quick switcher (`QuickSwitcher.svelte`) builds rows from remembered recents (`recentItems` store) and search results. Only search results currently carry a full task, so only they can resolve a project.
- Signing out runs `runLogout` from the sidebar; it confirms only when the offline outbox holds unsent operations.
- Task creation funnels through `TaskService.Create`, which applies auto-labels. Only the subtask handler currently pre-fills labels from the parent, and nothing fills labels from the project.

## Goals / Non-Goals

**Goals:** Put each behavior in the existing layer that already owns it: label chips in the row components, project identity in the recent-items snapshot, confirmation in the logout flow, and inheritance in the task creation service shared by REST and MCP.

**Non-Goals:** No new API endpoints, no database schema changes, no changes to Android touch behavior outside the tag row, and no change to label inheritance for templates, duplication, or grouping, which already send an explicit label set.

## Decisions

1. **Removal lives on the chip, not in a menu.** `LabelChips` gains an optional `onRemove` callback and an `X` control revealed by hover or focus on web/desktop. `TaskItem` supplies the callback when it has a `mutator`; standalone chips stay static. This keeps every list (Today, Tomorrow, Week, project, task subtasks) working through the same component.
   - The handler builds the remaining label names and calls `updateTaskFields` with `{ labels, removedAutoLabels }`. Label names listed in the app auto-label rules are also added to `removedAutoLabels`, matching the task detail page's rule so the row and the detail page cannot disagree.
   - Alternative rejected: a remove action in the row's context menu. It hides a frequent operation behind two clicks and does not match the requested affordance.

2. **Android uses a tap-to-open action.** Each tag is a `clickable` chip that opens a one-item menu with "Remove tag"; choosing it calls a new optional `onRemoveLabel(task, label)` callback carried through `TaskListCallbacks` and `TaskRow`. Hosts that already hold writable list actions pass it; hosts without a write path leave it null and keep static chips. The label write goes through the existing `edit` action with the remaining names, so auto-label suppression stays in the sync layer and applies offline.
   - Alternative rejected: an always-visible cross. On a phone the meta line already carries a date, project, and several tags, and a permanent cross on each tag crowds the row and invites accidental taps.

3. **Recent entries remember the project.** `RecentEntry` gains optional `projectId` and `projectTitle`; `taskToRecentEntry` records them and the switcher resolves the id against `projectsStore`, falling back to the stored title. `isEntry` treats the fields as optional, so entries written by an older build still load. Recents without project data show no project name until opened again.
   - Alternative rejected: fetching each recent task when the palette opens. It would add requests to a panel that is designed to open instantly, including offline.

4. **The logout confirmation becomes unconditional.** `runLogout` takes one `confirmLogout(unsent)` dependency and always calls it. The sidebar's existing dialog is reused: its title and description switch between the plain sign-out message and the unsent-changes message, so the user never sees two dialogs. Its resolver effect still treats dismissal as cancellation.

5. **Inheritance moves into `TaskService.Create`.** The service already loads the project for Troiki priority and can load the parent task by `ParentID`. When `explicitLabels` is nil it fills the base set from the parent's labels, or from the project's labels when there is no parent; a non-nil slice, including an empty one, is used as given. Auto-label application, `removedAutoLabels`, and the response hydration stay where they are, so REST and MCP inherit identically; the subtask handler drops its duplicate lookup.
   - Parent labels win even when empty: a subtask of an untagged parent stays untagged, matching today's subtask behavior.
   - Alternative rejected: inheriting in each handler. It would leave MCP and future callers to repeat the rule and was the reason project labels were lost in the first place.

## Risks / Trade-offs

- **Behavior change for API clients that omitted `labels`** → Their tasks now gain project or parent labels. Document it in `API.md` and cover it with handler tests; clients that want no labels can send `[]`.
- **Hover-only removal is invisible on touch-sized web layouts** → The control also appears on keyboard focus, and the task detail page keeps the same control, so touch users still have an explicit path.
- **Rows read project data from a client cache** → A project deleted after being remembered falls back to the stored title, and a renamed project resolves to its current name when present.
- **`removedAutoLabels` can grow on repeated removals** → The existing deduplication in the label application path keeps the set stable.

## Migration Plan

Ship frontend, Android, and backend together in the usual release. No database or wire-format migration is needed. Existing stored recent items load unchanged; the first open of each task adds its project snapshot. Rolling back is safe: older clients ignore the extra recent-entry fields, and an older server simply stops inheriting labels for omitted requests.

## Open Questions

None.
