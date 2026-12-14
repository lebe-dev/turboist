# Tasks

## 1. Backend Persistence and ProjectLockService

- [x] 1.1 Add SQLite migration adding nullable `work_locked_until TEXT` to `projects`, update `model.Project`, `ProjectRepo` read/write/lock queries, and backup export/restore types; verify with `just test-backend` including migration and backup round-trip tests.
- [x] 1.2 Implement `service.ProjectLockService` (`Lock`, `ActiveUntil`, `Check`, `CheckCompletion`, `ProjectLockedError`) enforcing server-timezone 00:00 normalization, 1-calendar-month max duration, irreversibility with extension support, no `dueAt` scheduling, no `planState = "week"`, and no task completion; verify with dedicated `project_lock_test.go` unit tests via `just test-backend`.
- [x] 1.3 Wire `ProjectLockService` alongside `TodayLockService` and `WeekLockService` into task create, update, move, reopen, plan state, completion, bulk handlers, and `inboxproc` (stripping proposed due dates when filing into a locked project), ensuring active project locks override `todayLockExempt` and `weekLockExempt`; verify with service and handler integration tests via `just test-backend`.

## 2. Backend HTTP API, OpenAPI, and Documentation

- [x] 2.1 Add `workLockedUntil` to project DTOs and sync payloads, ensure `PATCH /api/v1/projects/:id` ignores or rejects modifying `workLockedUntil`, add `POST /api/v1/projects/:id/lock` with project-scope enforcement, and map `ProjectLockedError` to HTTP `409 project_locked` with `{ until, projectId }` details; verify with HTTP handler tests (`project_lock_test.go`) via `just test-backend`.
- [x] 2.2 Update OpenAPI specification (`api/openapi.yaml` / handler annotations), `API.md`, and architecture docs (`docs/architecture/backend.md`) to document `workLockedUntil`, `POST /api/v1/projects/:id/lock`, and `409 project_locked`; verify with `just lint-backend` and `just test-backend`.

## 3. Web and Desktop Frontend

- [x] 3.1 Add `workLockedUntil` to frontend API types (`types.ts`), add `projectsApi.lock`, implement `src/lib/utils/projectLock.ts` (`isProjectLocked`, `wouldProjectLockRefuse`, `maxProjectLockDate`), map `project_locked` in `describeError`, and add English and Russian localization strings; verify with unit tests via `just test-frontend`.
- [x] 3.2 Add the padlock status badge in `ProjectHeader.svelte` and the `ProjectLockDialog.svelte` confirmation modal (presets + date picker capped at 1 month + irreversible warning + lock/extend support) wired into `project/[id]/+page.svelte`; verify with component tests via `just test-frontend`.
- [x] 3.3 Integrate `projectLockConflict` inline hints and submission guards in `QuickAddDialog.svelte` and task detail/date editing flows, and add the read-only active project work locks list to `RestrictionsSection.svelte`; verify with `QuickAddDialog.test.ts` and `RestrictionsSection.test.ts` via `just test-frontend` and `just lint-frontend`.

## 4. Android Storage, Sync, and Offline Guard

- [x] 4.1 Bump `TurboistDatabase` schema version, add `work_locked_until` to `ProjectEntity`, write the Room `Migration`, update `core/model/Project` and `core/network` DTO mappings, and add `OutboxOpKind.PROJECT_LOCK` and `UnsentReason.PROJECT_LOCKED`; verify with `MigrationTest` and `MappingTest` via `just test-android`.
- [x] 4.2 Implement `ProjectLockGuard` in `ReplicaRules.kt` and wire it into `TaskWriteRepo`, `ProjectWriteRepo`, and `OpSender` to enforce scheduling, week-plan, and completion restrictions offline and queue lock/extend operations; verify with `ProjectLockGuardTest` via `just test-android`.

## 5. Android UI

- [x] 5.1 Update `ProjectScreen.kt` (and `ProjectBoardViewModel`) to display the padlock badge with unlock date in the project header when locked and provide the "Lock project" / "Extend lock" menu action with a confirmation sheet/dialog (presets, 1-month date cap, irreversible warning) and localized strings; verify with Android unit/UI tests via `just test-android`.
- [x] 5.2 Integrate project lock hints and `PROJECT_LOCKED` feedback in `QuickAddPresenter`, `QuickAddSheet`, `TaskDetailScreen`, and `TaskListScreen`, and add the read-only active project locks list to `RestrictionsSection.kt`; verify with `QuickAddSheetTest` and settings tests via `just test-android` and `just lint-android`.

## 6. Final Verification

- [x] 6.1 Run full verification across all components (`just lint` and `just test`) and confirm all suites pass cleanly.
