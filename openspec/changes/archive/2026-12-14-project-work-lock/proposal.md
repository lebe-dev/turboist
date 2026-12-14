# Proposal

## Why

Users sometimes want to pause work on a specific project for a period of time (for example, to protect focus on other commitments or take a deliberate break) while still capturing new ideas and tasks into that project. Existing Today and Week focus locks restrict work globally across all projects except planned ones, so there is currently no per-project restriction that keeps a chosen project out of active scheduling and execution.

## What Changes

- Add a per-project irreversible work lock (`workLockedUntil`) that can be activated from the project page across web, desktop, and Android after explicit user confirmation.
- Cap the lock duration at 1 calendar month from the current moment in the server timezone, allow extending an active lock (still within the 1-month cap), and prevent lifting or shortening it early.
- While a project is work-locked, reject assigning any due date (`dueAt`) to its tasks, moving dated tasks into it, adding its tasks to the week plan (`planState = "week"`), reopening its dated tasks, and completing its open tasks (`HTTP 409 project_locked`). Creating and editing undated tasks, planning into `backlog`, clearing due dates, cancelling, deleting, and moving tasks out remain allowed.
- Compose project work locks with Today focus lock and Weekly project lock so an active project work lock always takes precedence even when `todayLockExempt` or `weekLockExempt` is set on the project.
- Display a lock indicator with a padlock icon and unlock date in the project header on web, desktop, and Android, surface inline hints in QuickAdd and task editing flows, and show actively locked projects read-only in Settings -> Restrictions.

## Capabilities

### New Capabilities
- `project-work-lock`: Per-project time-bounded work lock that prevents scheduling tasks onto any date, adding tasks to the week plan, and completing tasks while allowing undated task capture, with explicit confirmation, 1-month max duration, irreversibility until expiry, and cross-platform UI indicators.

### Modified Capabilities
- `restrictions-settings`: Display a read-only summary of currently work-locked projects in the active lock status section of Settings -> Restrictions across web, desktop, and Android.

## Impact

- **Backend (`internal/`)**: SQLite migration adding `work_locked_until` on `projects`, `model.Project` + DTOs + backup/export/restore + sync feed, new `service.ProjectLockService` wired into task create/update/move/plan/complete and inbox processing, new `POST /api/v1/projects/:id/lock` endpoint, OpenAPI spec and API docs.
- **Web and Desktop (`frontend/`)**: Project header lock badge and lock/extend confirmation dialog with presets and 1-month date cap, QuickAdd and TaskDetail inline hints and `project_locked` error handling, read-only active project locks in `RestrictionsSection.svelte`, i18n strings.
- **Android (`android/`)**: Room database migration adding `work_locked_until` to `ProjectEntity`, outbox operation and conflict reason (`PROJECT_LOCKED`), offline `ProjectLockGuard` in `ReplicaRules`, project screen header badge and lock confirmation sheet/dialog, QuickAdd/TaskDetail/TaskList hints, and read-only active project locks in `RestrictionsSection.kt`.
