# Proposal

## Why

Weekly planning currently lets users pull tasks from any unplanned project into the current week (Mon-Sun) or complete off-plan work, diluting focus on what was intentionally committed for the week. Adding an irreversible weekly project lock - mirroring the existing Today focus lock - and consolidating all lock configuration into a dedicated Restrictions section in Settings keeps work scoped to planned projects across all platforms.

## What Changes

- Introduce a `weekLockEnabled` preference in user settings and a `weekLockUntil` timestamp (end of current week, next Monday 00:00 in server timezone, irreversible once activated).
- Add a separate `weekLockExempt` flag on projects (alongside `todayLockExempt`) for routine projects that can always be worked on regardless of weekly lock.
- Add backend enforcement (`WeekLockService`) and endpoints (`POST /api/v1/week/lock`, `GET /api/v1/week/lock`) that:
  - Derive allowed projects from open tasks with `planState = "week"` plus `weekLockExempt` projects (Inbox/projectless tasks are excluded).
  - Block setting `dueAt` within the current week (Mon-Sun, `< weekLockUntil`) or creating tasks dated in the current week for non-allowed projects.
  - Block adding any new tasks/projects into `planState = "week"` while the lock is active, while keeping backlog planning (`planState = "backlog"`) unrestricted.
  - Block completing tasks outside the allowed projects (`CheckCompletion`).
  - Compose with `TodayLockService` when both locks are active so both constraints apply simultaneously (narrowing allowed work to the intersection).
- Add a lock button with confirmation dialog on the Planning screen (`/next-week` on web/desktop, `NextWeekScreen` on Android) when `weekLockEnabled` is on.
- Add concise lock status badges, picker hints, disabled/blocked states, and error feedback on the Week screen, Planning screen, Today screen, QuickAdd, TaskDetail, and list actions across web/desktop and Android.
- Add a dedicated **Restrictions** section in Settings on web/desktop and Android as the single place to configure `weekLockEnabled`, inspect active Today/Week lock status, and toggle `weekLockExempt` and `todayLockExempt` per project; remove lock exemption toggles from individual project settings UI.

## Capabilities

### New Capabilities
- `week-project-lock`: Irreversible weekly project focus lock triggered from Planning, enforced on current-week scheduling, week planning, and completion, composed with Today lock, with cross-platform UI hints.
- `restrictions-settings`: Unified Settings section for focus restrictions (week lock toggle, active lock status, and per-project Today/Week lock exemptions), replacing per-project lock exemption controls.

### Modified Capabilities

## Impact

- **Backend (`internal/`)**: `model.UserSettings`, `model.Project`, SQLite migration for `week_lock_exempt` on `projects`, `WeekLockService`, integration into `TaskService`, `MoveService`, `PlanService`, `CompleteService`, `inboxproc`, HTTP handlers & OpenAPI spec, backup/restore export/import.
- **Web / Desktop (`frontend/`)**: `settingsStore`, `weekLockStore` (mirroring `todayLockStore`), new Restrictions settings tab, lock button & confirmation on `/next-week`, banner/badge on `/week`, QuickAdd & TaskDetail hints, removal of `todayLockExempt` toggle from project edit UI, localization (`en`, `ru`).
- **Android (`android/`)**: Room schema & migration for `weekLockExempt` and user settings fields, `WeekLock` guard in sync/write repos and outbox ops, `SettingsSection.RESTRICTIONS` UI, removal of `todayLockExempt` toggle from `ProjectScreen`, `NextWeekScreen` lock button + confirmation, `WeekScreen` / `QuickAdd` / `TaskDetail` / `TaskListScreen` hints and error messages, `strings_native.xml` (`en`, `ru`).
