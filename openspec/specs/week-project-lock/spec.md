# week-project-lock Specification

## Purpose

Restricts current-week scheduling, week-plan additions, and task completion to projects planned for the week or explicitly exempted, once the user locks the week from Planning.

## Requirements

### Requirement: Weekly lock activation from Planning
When `weekLockEnabled` is enabled in user settings, the system SHALL provide a lock control on the Planning screen (`/next-week` on web/desktop, `NextWeekScreen` on Android) that activates the weekly lock until the next Monday 00:00 in the server timezone after explicit user confirmation.

#### Scenario: Confirming weekly lock from Planning
- **WHEN** `weekLockEnabled` is true and the user triggers the lock control on the Planning screen and confirms the dialog
- **THEN** the system sets `weekLockUntil` to the next Monday 00:00 in the server timezone and persists the active lock state

#### Scenario: Repeated lock call while already active
- **WHEN** the lock endpoint is called while an active weekly lock has not yet expired
- **THEN** the system preserves the existing `weekLockUntil` timestamp and returns it without extending or lifting the lock

#### Scenario: Weekly lock cannot be lifted early
- **WHEN** a client attempts to clear or shorten `weekLockUntil` via settings update while the lock is active
- **THEN** the system ignores or rejects the modification and keeps the lock active until `weekLockUntil`

### Requirement: Allowed projects under active weekly lock
While the weekly lock is active, the system SHALL treat a project as allowed if it has at least one open task with `planState` equal to `week` or has `weekLockExempt` set to true; Inbox and projectless tasks SHALL NOT be allowed.

#### Scenario: Project with a week-planned task is allowed
- **WHEN** the weekly lock is active and a project has an open task with `planState` equal to `week`
- **THEN** that project is included in the allowed set for current-week scheduling and completion

#### Scenario: Exempt project is allowed without planned tasks
- **WHEN** the weekly lock is active and a project has `weekLockExempt` set to true
- **THEN** that project is included in the allowed set even if it has no tasks with `planState` equal to `week`

#### Scenario: Unplanned non-exempt project and Inbox are excluded
- **WHEN** the weekly lock is active and a project has no open `planState = "week"` tasks and `weekLockExempt` is false
- **THEN** that project and projectless Inbox tasks are excluded from the allowed set

### Requirement: Current-week scheduling restriction
While the weekly lock is active, the system SHALL reject any create or update that places an open task of a non-allowed project or Inbox onto a due date earlier than `weekLockUntil` (current week Mon-Sun), while allowing dates at or after `weekLockUntil`.

#### Scenario: Scheduling an unplanned project task into the current week is rejected
- **WHEN** the weekly lock is active and a user creates or updates a task in a non-allowed project with `dueAt` before `weekLockUntil`
- **THEN** the server rejects the write with HTTP 409 (`week_locked`) and clients surface a concise restriction message

#### Scenario: Scheduling an unplanned project task for next week or later succeeds
- **WHEN** the weekly lock is active and a user schedules a task in a non-allowed project with `dueAt` at or after `weekLockUntil` or with no due date
- **THEN** the system accepts the write normally

#### Scenario: Rescheduling an already current-week task within the current week
- **WHEN** the weekly lock is active and an open task already dated before `weekLockUntil` is edited or moved to another time/day before `weekLockUntil` without changing its project
- **THEN** the system allows the update

### Requirement: Week plan freeze and unrestricted backlog
While the weekly lock is active, the system SHALL reject adding tasks to `planState = "week"`, while continuing to allow adding or moving tasks into `planState = "backlog"`.

#### Scenario: Adding a task to the week plan while locked is rejected
- **WHEN** the weekly lock is active and a user attempts to set `planState` to `week` on a task that is not already in `week`
- **THEN** the system rejects the write with HTTP 409 (`week_locked`)

#### Scenario: Planning into the backlog remains allowed while locked
- **WHEN** the weekly lock is active and a user moves or plans tasks into `planState = "backlog"`
- **THEN** the system accepts the write normally

### Requirement: Completion restriction under active weekly lock
While the weekly lock is active, the system SHALL reject completing any open task that does not belong to an allowed project.

#### Scenario: Completing a task in an unplanned project is rejected
- **WHEN** the weekly lock is active and a user attempts to complete a task in a non-allowed project or Inbox
- **THEN** the server rejects the completion with HTTP 409 (`week_locked`) and clients display a concise restriction notice

#### Scenario: Completing a task in an allowed or exempt project succeeds
- **WHEN** the weekly lock is active and a user completes a task in a project that has open `planState = "week"` tasks or `weekLockExempt = true`
- **THEN** the system completes the task normally

### Requirement: Composition with Today focus lock
When both the weekly lock and the Today focus lock are active, the system SHALL enforce both constraints simultaneously so only operations permitted by both locks succeed.

#### Scenario: Today-exempt project blocked by weekly lock on Today
- **WHEN** both Today lock and weekly lock are active and a user schedules or completes a task on Today in a project with `todayLockExempt = true` that is neither week-planned nor `weekLockExempt`
- **THEN** the weekly lock rejects the operation with HTTP 409 (`week_locked`)

#### Scenario: Week-planned project not on Today blocked by Today lock
- **WHEN** both Today lock and weekly lock are active and a user creates a new task due Today in a week-planned project that has no open tasks on Today and is not `todayLockExempt`
- **THEN** the Today lock rejects the operation with HTTP 409 (`today_locked`)

### Requirement: Cross-platform UI hints and error feedback
Across web, desktop, and Android, the system SHALL surface concise indicators and inline hints whenever the weekly lock is active or blocks an action.

#### Scenario: Week screen and Planning screen indicate active lock
- **WHEN** the weekly lock is active and the user opens the Week screen or Planning screen
- **THEN** the UI displays a concise badge or banner stating that the week is locked to planned projects

#### Scenario: QuickAdd and pickers warn before refusal
- **WHEN** the weekly lock is active and the user drafts a task or selects a project/date within the current week for a non-allowed project in QuickAdd or TaskDetail
- **THEN** the UI shows a concise inline hint explaining the weekly restriction and prevents or explains the blocked submission
