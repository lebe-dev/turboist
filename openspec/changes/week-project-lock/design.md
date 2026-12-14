# Design

## Context

Turboist already implements an irreversible daily focus lock via `service.TodayLockService` (`todayLockUntil` in `model.UserSettings`, `today_lock_exempt` on `projects`, `POST /api/v1/today/lock`, `GET /api/v1/today/lock`, HTTP 409 `today_locked`, web/desktop `todayLockStore` + `TodayLockButton`, and Android Room + `TodayLockGuard` + `TodayLockHint`). See `proposal.md` for motivation and `specs/` for behavioral requirements.

## Goals / Non-Goals

**Goals:**
- Mirror the proven `TodayLockService` architecture for `WeekLockService` so server and offline-capable clients enforce the exact same invariants.
- Keep `TodayLockService` and `WeekLockService` independent and composable: both run on every task write (`Create`, `Move`, `Update`/PATCH, `PlanService.SetPlanState`, `inboxproc`) and completion (`CompleteService.Complete`).
- Centralize all lock configuration and per-project exemptions in a single Settings -> Restrictions section across web/desktop and Android.

**Non-Goals:**
- Lifting an active week lock early from any UI or settings endpoint.
- Changing how `PlanService` counts weekly/backlog limits (`weeklyLimit`, `backlogLimit`).
- Introducing a shared/unified exemption flag; `todayLockExempt` and `weekLockExempt` remain separate booleans on `Project`.

## Decisions

### 1. Data Model & Persistence
- **UserSettings (`internal/model/settings.go`)**: Add `WeekLockEnabled bool` (`json:"weekLockEnabled"`) and `WeekLockUntil string` (`json:"weekLockUntil,omitempty"`).
  - `PATCH /api/v1/settings` accepts `weekLockEnabled` (like `troikiEnabled` / `bugButtonEnabled`), and rejects or ignores `weekLockUntil` (just as it ignores `todayLockUntil`).
  - `POST /api/v1/week/lock` is the only writer for `weekLockUntil`, computing `end` via existing `weekBounds(now, loc)` (next Monday 00:00 in server timezone).
- **Projects (`projects` table)**: Add `week_lock_exempt INTEGER NOT NULL DEFAULT 0` via a new SQLite migration and `WeekLockExempt bool` (`json:"weekLockExempt"`) on `model.Project`, DTOs, and `backup_types.go` / `backup_export.go` / `backup_restore.go`.
  - *Alternative considered*: Storing exempt project IDs in `UserSettings` as `[]int64`. Rejected because `todayLockExempt` is already a column on `projects`, synced via project endpoints and Android Room `ProjectEntity`, so keeping `weekLockExempt` on `Project` keeps sync, backup/restore, and project-scoped tokens consistent.

### 2. Backend `WeekLockService` & Enforcement Points
- `WeekLockService` (`internal/service/week_lock.go`) mirrors `TodayLockService`:
  - `Lock(ctx)`: sets `weekLockUntil` to next Monday 00:00 if not already active (idempotent if active).
  - `ActiveUntil(ctx)`: parses `weekLockUntil` and checks `now().Before(until)`.
  - `AllowedProjects(ctx)`: returns projects with at least one open task where `plan_state = 'week'` PLUS projects with `week_lock_exempt = 1` (using a new `TaskRepo.WeekProjectIDs` query).
  - `Check(ctx, before, after)`:
    1. If `after.Status != Open`: allow.
    2. If `after.PlanState == PlanStateWeek` and `(before == nil || before.PlanState != PlanStateWeek)`: **reject** with `WeekLockedError` (freezes week plan additions while allowing moves to `backlog` or `none`).
    3. If `after.DueAt != nil && after.DueAt.Before(until)`: allow only if `before != nil && before.Status == Open && before.DueAt != nil && before.DueAt.Before(until) && sameProject(before.ProjectID, after.ProjectID)`, OR `after.ProjectID` is in `AllowedProjects`. Otherwise **reject** with `WeekLockedError`.
  - `CheckCompletion(ctx, task)`: if active and task is open, allow only if `task.ProjectID != nil` and `*task.ProjectID` is in `AllowedProjects`.
- **Error mapping**: `WeekLockedError` maps to HTTP `409 Conflict` with error code `week_locked` and details `{ until, projectId }`.
- **Composition with `TodayLockService`**: Every write/completion path calls both `TodayLockService` and `WeekLockService`. Neither service short-circuits the other, so the effective allowed set is the intersection of both rules.

### 3. API Endpoints
- `POST /api/v1/week/lock` (`settings:write`): activates the weekly lock and returns `{ lockedUntil }`.
- `GET /api/v1/week/lock` (`settings:read`): returns `{ active, lockedUntil, projectIds }`.
- Both endpoints are registered in OpenAPI (`internal/httpapi/handlers/openapi.go`) and exposed to MCP/API clients consistently with `/today/lock`.

### 4. Web / Desktop Frontend (`frontend/`)
- Add `weekLockStore` (`src/lib/stores/weekLock.svelte.ts`) and `wouldWeekLockRefuse` (`src/lib/utils/weekLock.ts`) mirroring `todayLockStore` and `wouldTodayLockRefuse`. Hydrate `weekLockUntil` from `/config` and `settingsStore`.
- Add `WeekLockButton` (`src/lib/components/app/WeekLockButton.svelte`) shown on `/next-week` when `settingsStore.weekLockEnabled` is true, using `ConfirmDestructiveDialog`.
- On `/next-week`: when `weekLockStore.isActive(nowStore.now)` is true, disable/guard "Plan for week" actions and show a concise lock banner.
- On `/week`: show a concise lock badge/banner when `weekLockStore.isActive(nowStore.now)` is true.
- In `QuickAddDialog` and `TaskDetail` / `taskActions.ts`: compose `todayLockConflict` and `weekLockConflict`, refresh `weekLockStore.allowedProjectIds`, show concise inline hints, and map `409 week_locked` errors to localized toast messages.
- In `settings/+page.svelte`: add the `restrictions` tab (`RestrictionsSection.svelte`) containing the `weekLockEnabled` switch, active status for Today & Week locks, and per-project `todayLockExempt` / `weekLockExempt` toggles. Remove the `todayLockExempt` toggle from project edit UI (`Projects` page / dialog).

### 5. Android (`android/`)
- Bump Room DB version in `TurboistDatabase` and add `week_lock_exempt` to `ProjectEntity` plus `week_lock_enabled` and `week_lock_until` to user settings entity/model, with a proper `Migration` and schema test.
- Add `OutboxOpKind.WEEK_LOCK` and `UnsentReason.WEEK_LOCKED` so offline lock activation and conflict reporting work like `TODAY_LOCK`.
- Update `ReplicaRules` / `TaskWriteRepo` / `ProjectWriteRepo` to enforce `WeekLockGuard` alongside `TodayLockGuard` locally before queuing writes.
- Add `SettingsSection.RESTRICTIONS` (`RestrictionsSection.kt`) with `weekLockEnabled` switch, active Today/Week lock status, and per-project `todayLockExempt` / `weekLockExempt` toggles; remove `todayLockExempt` toggle from `ProjectScreen.kt`.
- Add `WeekLockControl` + confirmation dialog to `NextWeekScreen`, active-lock banner to `WeekScreen` and `NextWeekScreen`, and inline hints/error toasts to `QuickAddPresenter`, `QuickAddSheet`, `TaskDetailScreen`, and `TaskListScreen`.

## Risks / Trade-offs

- **Offline Android week-lock accuracy** -> While offline, Android evaluates `WeekLockGuard` against the local Room replica (`planState = "week"` tasks + `weekLockExempt` projects). Server remains authoritative on sync and returns `409 week_locked` if stale.
- **Disabling `weekLockEnabled` mid-week** -> Disabling the toggle hides the Planning lock button, while any already-active `weekLockUntil` continues to be enforced until Monday 00:00 so the lock remains irreversible.
- **UI clutter in Restrictions project list** -> Workspace with many projects needs a clean compact list (project color dot + title + two compact switches for Today / Week exemption) with optional search/filter if needed.
