# Design

## Context

Turboist enforces two global irreversible focus locks: `service.TodayLockService` (`today_locked`) and `service.WeekLockService` (`week_locked`), both surfaced through Settings -> Restrictions and offline-checked on Android via `ReplicaRules`. See `proposal.md` for motivation and `specs/` for behavioral requirements.

This change adds a third, per-project restriction: an irreversible work lock stored on each project (`workLockedUntil`) that blocks assigning any due date, adding tasks to the week plan, and completing tasks for that project for up to one calendar month.

## Goals / Non-Goals

**Goals:**
- Mirror the proven `TodayLockService` and `WeekLockService` architecture with a dedicated `ProjectLockService` that runs alongside them on every task write and completion path.
- Keep `workLockedUntil` on `Project` so sync, backup/restore, project-scoped API tokens, web stores, and Android Room stay uniform.
- Enforce the exact same lock invariants on the backend and in Android's offline replica (`ReplicaRules` + `ProjectLockGuard`).
- Keep lock activation, extension, and status indication directly on the project page across web, desktop, and Android, with a read-only summary in Settings -> Restrictions.

**Non-Goals:**
- Automatically clearing or rescheduling tasks that already had a due date or `planState = "week"` before the lock was activated (they remain viewable and can have their date cleared or be moved out, while completion and rescheduling are blocked).
- Providing an override or early unlock mechanism from any UI or API endpoint.
- Blocking non-work operations such as creating undated tasks, editing task metadata, planning into `backlog`, cancelling, deleting, or moving tasks out of the project.

## Decisions

### 1. Data Model and Persistence
- **SQLite (`projects` table)**: Add nullable column `work_locked_until TEXT` (RFC3339 UTC timestamp) via a new migration.
- **Domain model (`internal/model/entities.go`)**: Add `WorkLockedUntil *time.Time` on `model.Project` (matching `PinnedAt *time.Time`), serialized as `workLockedUntil?: string | null` in DTOs (`internal/httpapi/dto/projects.go`), backup (`internal/service/backup_types.go`, `backup_export.go`, `backup_restore.go`), and sync payloads.
- **Why on `Project` instead of `UserSettings`**: Per-project metadata (`todayLockExempt`, `weekLockExempt`, `pinnedAt`) already lives on `projects`, syncs through project endpoints and Android `ProjectEntity`, and works cleanly with project-scoped API tokens.
- **`PATCH /api/v1/projects/:id`**: Does not accept or modify `workLockedUntil`, ensuring locks can only be created or extended through the dedicated validated lock endpoint.

### 2. Lock Duration, Timezone Normalization, and Validation
- **Endpoint**: `POST /api/v1/projects/:id/lock` (requires `projects:write` scope and project scope access if token is scoped).
- **Request payload**: `{ "until": "YYYY-MM-DD" }` (or RFC3339 timestamp normalized to 00:00 of the selected calendar date in the server timezone `loc`, stored in UTC). Using a calendar date (`YYYY-MM-DD`) in the request avoids client-server timezone drift and matches how "locked until Dec 25" means unlocked at `2026-12-25 00:00` in the server timezone.
- **Duration bounds**:
  - `until` MUST be strictly after `now` (`until.After(now)`).
  - `until` MUST NOT exceed one calendar month from `now` in server timezone `loc`: `maxUntil = startOfDay(now.In(loc).AddDate(0, 1, 0))` (or `now.In(loc).AddDate(0, 1, 0)`). Any timestamp beyond `maxUntil` returns HTTP `400 Bad Request`.
- **Irreversibility and extension**:
  - If the project is already actively locked (`existing != nil && now.Before(*existing)`):
    - If `until <= *existing`: reject with HTTP `409` or `400` (cannot shorten or lift an active lock).
    - If `until > *existing` and `until <= maxUntil`: update `work_locked_until = until` and publish the `projects` SSE scope.
  - Project status: only `open` projects can be locked (reject non-open projects with HTTP `409` or `400`).

### 3. Backend `ProjectLockService` and Enforcement Points
- `ProjectLockService` (`internal/service/project_lock.go`) mirrors `TodayLockService` and `WeekLockService`:
  - `Lock(ctx, projectID, untilDate)`: validates project exists and is open, normalizes `until` to server-timezone 00:00, validates `now < until <= maxUntil` and `until > currentUntil`, persists via `ProjectRepo.LockWorkUntil`, and returns the updated project (or `workLockedUntil`).
  - `ActiveUntil(ctx, projectID)`: loads project (or checks passed `*model.Project`) and returns `(until, true)` when `workLockedUntil != nil && now.Before(*workLockedUntil)`.
  - `Check(ctx, before, after)`:
    1. If `s == nil || after.Status != Open || after.ProjectID == nil`: allow.
    2. Check if `*after.ProjectID` is actively locked; if not, allow.
    3. If `after.PlanState == PlanStateWeek` and `(before == nil || before.PlanState != PlanStateWeek || !sameProject(before.ProjectID, after.ProjectID))`: **reject** with `ProjectLockedError`.
    4. If `after.DueAt != nil`:
       - Allow ONLY if `before != nil && before.Status == Open && sameProject(before.ProjectID, after.ProjectID) && sameTime(before.DueAt, after.DueAt)` (so editing title/description/labels/section of an already-dated task without touching its due date remains possible).
       - Otherwise **reject** with `ProjectLockedError` (covers creating a dated task, assigning a date to an undated task, changing a date to any other date, moving a dated task into the project, and reopening a dated task).
  - `CheckCompletion(ctx, task)`: if `task.Status == Open && task.ProjectID != nil` and that project is actively locked, **reject** with `ProjectLockedError`.
- **Error mapping**: `ProjectLockedError` maps to HTTP `409 Conflict` with code `project_locked` and details `{ until, projectId }`.
- **Integration points**: Wire `ProjectLockService` into every path that already calls `TodayLockService` and `WeekLockService`:
  - `CreateTask`, `UpdateTask` (PATCH), `MoveTask`, `ReopenTask`, `PlanService.SetPlanState`, `CompleteService.Complete`, bulk move/complete handlers, and `inboxproc` (strip proposed `dueAt` when filing into a locked project).
- **Composition**: All three lock checks run independently; none short-circuits another, so an active project work lock blocks work even when `todayLockExempt` or `weekLockExempt` is true.

### 4. Web and Desktop Frontend (`frontend/`)
- **Types and helpers**: Add `workLockedUntil?: string | null` to `Project` in `src/lib/api/types.ts`, endpoint `projectsApi.lock(client, id, untilDate)`, and pure helpers in `src/lib/utils/projectLock.ts` (`isProjectLocked(project, now)`, `wouldProjectLockRefuse(project, draft, now)`, `maxProjectLockDate(now, tz)`).
- **Project page (`ProjectHeader.svelte` + `project/[id]/+page.svelte`)**:
  - When active: render a prominent badge in `ProjectHeader` with `LockSimpleIcon` showing `"Locked until <date>"` (localized).
  - Action in project header menu ("Lock project" when unlocked, "Extend lock" when already locked) opens `ProjectLockDialog.svelte` with quick presets (End of week, 7 days, 14 days, 30 days) + date input capped at `maxProjectLockDate`, plus explicit irreversible warning and confirmation button.
- **QuickAdd, TaskDetail, and task actions**:
  - Compose `projectLockConflict` alongside `todayLockConflict` and `weekLockConflict` in `QuickAddDialog.svelte` and `TaskDetail` / date pickers, disabling submission or showing an inline hint when drafting a dated task for a locked project.
  - Map `409 project_locked` in `describeError` (`src/lib/utils/taskActions.ts`) to a localized toast message.
- **Restrictions Settings (`RestrictionsSection.svelte`)**:
  - In the active lock status section, render a read-only list of projects where `isProjectLocked(project, nowStore.now)` is true, showing project color dot, title, and unlock date.

### 5. Android (`android/`)
- **Room DB & Sync**:
  - Bump `TurboistDatabase` version, add `work_locked_until TEXT` to `ProjectEntity`, add Room `Migration` + schema JSON + `MigrationTest`.
  - Add `workLockedUntil: Instant?` to `core/model/Project`, DTO mapping in `core/network`, `OutboxOpKind.PROJECT_LOCK`, and `UnsentReason.PROJECT_LOCKED`.
- **Offline Guard (`ReplicaRules.kt`)**:
  - Add `ProjectLockGuard` enforcing the same rules locally before queuing task creates, updates, moves, week-plan changes, and completions.
- **UI**:
  - `ProjectScreen.kt`: display padlock badge in project header when active; add "Lock project" / "Extend lock" menu action opening a bottom sheet/dialog with presets, date picker capped at 1 month, and irreversible confirmation step.
  - `QuickAddPresenter` / `QuickAddSheet` / `TaskDetailScreen` / `TaskListScreen`: show inline project-lock hint when drafting a dated task for a locked project and surface concise snackbar/toast for `PROJECT_LOCKED`.
  - `RestrictionsSection.kt`: display read-only list of actively work-locked projects in the status card.

## Risks / Trade-offs

- **Offline Android timezone mismatch** -> While offline, Android computes the 1-month cap and 00:00 unlock boundary using the device timezone; on sync, the server applies the authoritative server timezone and returns the canonical `workLockedUntil`.
- **Tasks already dated before locking** -> Existing dated tasks remain visible on Today/Week/Upcoming until the user clears their date or moves them out, but cannot be completed or rescheduled while the lock is active. Clear `project_locked` error feedback explains why completion is blocked.
- **Project-scoped API tokens** -> `POST /api/v1/projects/:id/lock` respects existing project-scope middleware so a token scoped to project A cannot lock project B.
