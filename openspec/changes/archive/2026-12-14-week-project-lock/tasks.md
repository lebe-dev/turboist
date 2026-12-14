# Tasks

## 1. Backend Data Model, Migrations & Repository

- [x] 1.1 Add `week_lock_exempt` column to `projects` via a new SQLite migration, add `WeekLockExempt` to `model.Project` and project repository queries/updates, and verify with `go test ./internal/repo/...`.
- [x] 1.2 Add `WeekLockEnabled` and `WeekLockUntil` to `model.UserSettings`, add `LockWeekUntil` in `repo.UserRepo` and `WeekProjectIDs` in `repo.TaskRepo`, update backup export/restore (`backup_types.go`, `backup_export.go`, `backup_restore.go`), and verify with `go test ./internal/repo/... ./internal/service/...`.

## 2. Backend WeekLockService & HTTP API

- [x] 2.1 Implement `service.WeekLockService` (`Lock`, `ActiveUntil`, `AllowedProjects`, `Check`, `CheckCompletion`, `WeekLockedError`) mirroring `TodayLockService` and add comprehensive unit tests covering allowed projects, Mon-Sun boundary, week-plan freeze, backlog allowance, completion refusal, and composition with `TodayLockService` (`go test ./internal/service/...`).
- [x] 2.2 Wire `WeekLockService` into `TaskService`, `MoveService`, `PlanService`, `CompleteService`, `inboxproc`, and task PATCH handlers; map `WeekLockedError` to HTTP 409 `week_locked`; add `POST /api/v1/week/lock` and `GET /api/v1/week/lock` handlers, settings PATCH support for `weekLockEnabled` (ignoring `weekLockUntil`), project DTOs for `weekLockExempt`, and OpenAPI registration; verify with `just test-backend` and `just lint-backend`.

## 3. Web & Desktop Frontend (`frontend/`)

- [x] 3.1 Update API types/endpoints (`types.ts`, `settings.ts`, `projects.ts`, new `week.ts`), `settingsStore`, and add `weekLockStore` + `wouldWeekLockRefuse` utility with unit tests (`weekLock.svelte.test.ts`, `weekLock.test.ts`).
- [x] 3.2 Add the `restrictions` tab and `RestrictionsSection.svelte` in `settings/+page.svelte` (with `weekLockEnabled` toggle, active Today/Week lock status, and per-project `todayLockExempt` / `weekLockExempt` toggles), and remove the `todayLockExempt` toggle from project edit UI; add `en` and `ru` locale keys.
- [x] 3.3 Add `WeekLockButton.svelte` (shown when `weekLockEnabled` is true) with confirmation dialog and active-lock guard/banner on `/next-week`, active-lock badge/banner on `/week`, and concise inline hints + `week_locked` error handling in `QuickAddDialog`, `TaskDetail`, and `taskActions.ts`; verify with `just test-frontend` and `just lint-frontend`.

## 4. Android (`android/`)

- [x] 4.1 Bump `TurboistDatabase` schema version with migration for `week_lock_exempt` on projects and `week_lock_enabled` / `week_lock_until` on user settings, update network DTOs/mappings and model entities, and verify with Room migration & mapping tests.
- [x] 4.2 Add `OutboxOpKind.WEEK_LOCK` and `UnsentReason.WEEK_LOCKED`, implement `WeekLockGuard` in `ReplicaRules` / `TaskWriteRepo` / `ProjectWriteRepo` / `OpSender` alongside `TodayLockGuard`, and add unit tests (`WeekLockGuardTest`).
- [x] 4.3 Add `SettingsSection.RESTRICTIONS` (`RestrictionsSection.kt`) with `weekLockEnabled` toggle, active lock status, and per-project `todayLockExempt` / `weekLockExempt` switches, and remove the `todayLockExempt` toggle from `ProjectScreen.kt`; add `en` and `ru` strings in `strings_native.xml`.
- [x] 4.4 Add `WeekLockControl` + confirmation dialog and active-lock guard/banner to `NextWeekScreen`, active-lock banner to `WeekScreen`, and inline hints + `WEEK_LOCKED` feedback to `QuickAddPresenter`, `QuickAddSheet`, `TaskDetailScreen`, and `TaskListScreen`; verify with `just test-android` and `just lint-android`.

## 5. Integration & Documentation Verification

- [x] 5.1 Run `just test` and `just lint` across the full repository and update `docs/architecture/` and `API.md` if needed to reflect `WeekLockService` and the Restrictions settings section.
