# project-work-lock Specification

## Purpose

Restricts scheduling, weekly planning, and task completion for a specific project for an irreversible time period of up to one month, while still allowing undated task capture into that project.

## Requirements

### Requirement: Project work lock activation with confirmation
The system SHALL allow activating a work lock on an open project from the project page across web, desktop, and Android by choosing an unlock date and explicitly confirming the action in a confirmation dialog that warns the lock cannot be lifted early.

#### Scenario: Confirming project work lock from the project page
- **WHEN** the user triggers the lock action on an open project page, selects a valid unlock date, and confirms the confirmation dialog
- **THEN** the system persists `workLockedUntil` as 00:00 of the selected date in the server timezone and activates the work lock for that project

#### Scenario: Cancelling the confirmation dialog leaves project unlocked
- **WHEN** the user opens the project work lock dialog and cancels or dismisses it without confirming
- **THEN** the system makes no changes and the project remains unlocked

### Requirement: Maximum lock duration of one calendar month
The system SHALL reject any project work lock activation or extension whose unlock timestamp is not in the future or exceeds one calendar month from the current moment in the server timezone, and client date pickers SHALL cap selectable dates to this range.

#### Scenario: Locking for a duration within one month succeeds
- **WHEN** a client requests locking a project until a future date within one calendar month of the current time in the server timezone
- **THEN** the system accepts the request and persists `workLockedUntil`

#### Scenario: Locking for more than one month is rejected
- **WHEN** a client requests locking or extending a project with an unlock date more than one calendar month from the current time in the server timezone
- **THEN** the server rejects the request with HTTP 400 and clients prevent selecting dates beyond the one-month limit

#### Scenario: Locking with a past or current timestamp is rejected
- **WHEN** a client requests locking a project with an unlock timestamp at or before the current time
- **THEN** the server rejects the request with HTTP 400

### Requirement: Irreversible lock with extension support
While a project work lock is active (`now < workLockedUntil`), the system SHALL reject lifting or shortening `workLockedUntil`, while allowing extending it to a later timestamp within the one-month cap after explicit confirmation.

#### Scenario: Attempting to clear or shorten an active project lock is rejected
- **WHEN** a client attempts to clear `workLockedUntil` or set it to an earlier timestamp while the lock is active
- **THEN** the system rejects or ignores the modification and keeps the existing `workLockedUntil` active until expiry

#### Scenario: Extending an active project lock succeeds
- **WHEN** a client requests a later unlock date within one calendar month of the current time for an already locked project and confirms the dialog
- **THEN** the system updates `workLockedUntil` to the later timestamp

### Requirement: Date scheduling restriction on locked projects
While a project work lock is active, the system SHALL reject creating, updating, moving, or reopening an open task in that project with any due date (`dueAt != null`), while allowing undated task creation, editing undated tasks, clearing an existing due date, cancelling, deleting, and moving tasks out of the project.

#### Scenario: Creating a task with any due date in a locked project is rejected
- **WHEN** a project work lock is active and a user creates a task in that project with any due date (today, within the lock period, or after the lock period)
- **THEN** the server rejects the write with HTTP 409 (`project_locked`)

#### Scenario: Creating an undated task in a locked project succeeds
- **WHEN** a project work lock is active and a user creates a task in that project with no due date
- **THEN** the system accepts the write normally

#### Scenario: Assigning or changing a due date on an existing task in a locked project is rejected
- **WHEN** a project work lock is active and a user assigns a due date to an undated task or changes the due date of a task in that project to another date
- **THEN** the server rejects the write with HTTP 409 (`project_locked`)

#### Scenario: Clearing the due date of a task in a locked project succeeds
- **WHEN** a project work lock is active and a user clears `dueAt` to null on an existing task in that project
- **THEN** the system accepts the write normally

#### Scenario: Moving a dated task into a locked project is rejected
- **WHEN** a project work lock is active and a user moves an open task with a due date into that project
- **THEN** the server rejects the move with HTTP 409 (`project_locked`)

#### Scenario: Automatic inbox filing into a locked project omits the due date
- **WHEN** a project work lock is active and the inbox processor files a task into that project with a proposed due date
- **THEN** the system strips the proposed due date and files the undated task into the project

### Requirement: Week plan restriction on locked projects
While a project work lock is active, the system SHALL reject setting `planState` to `week` on any task of that project, while continuing to allow `planState` equal to `backlog` or `none`.

#### Scenario: Adding a locked project task to the week plan is rejected
- **WHEN** a project work lock is active and a user attempts to set `planState` to `week` on a task in that project
- **THEN** the server rejects the write with HTTP 409 (`project_locked`)

#### Scenario: Planning a locked project task into the backlog succeeds
- **WHEN** a project work lock is active and a user sets `planState` to `backlog` on a task in that project
- **THEN** the system accepts the write normally

### Requirement: Completion restriction on locked projects
While a project work lock is active, the system SHALL reject completing any open task belonging to that project.

#### Scenario: Completing a task in a locked project is rejected
- **WHEN** a project work lock is active and a user attempts to complete an open task in that project
- **THEN** the server rejects the completion with HTTP 409 (`project_locked`) and clients display a concise restriction notice

#### Scenario: Cancelling or deleting a task in a locked project succeeds
- **WHEN** a project work lock is active and a user cancels or deletes an open task in that project
- **THEN** the system accepts the operation normally

### Requirement: Composition with Today and Weekly focus locks
When a project work lock is active alongside the Today focus lock or Weekly project lock, the system SHALL enforce all active locks simultaneously so a locked project cannot be scheduled or completed even if `todayLockExempt` or `weekLockExempt` is enabled on that project.

#### Scenario: Locked project marked exempt from Today lock is still blocked
- **WHEN** a project has both an active project work lock and `todayLockExempt = true` and a user tries to schedule a task for today or complete a task in that project
- **THEN** the project work lock rejects the operation with HTTP 409 (`project_locked`)

#### Scenario: Locked project marked exempt from Week lock is still blocked
- **WHEN** a project has both an active project work lock and `weekLockExempt = true` and a user tries to schedule, week-plan, or complete a task in that project
- **THEN** the project work lock rejects the operation with HTTP 409 (`project_locked`)

### Requirement: Cross-platform project header indicator and inline hints
Across web, desktop, and Android, the system SHALL display a lock badge with a padlock icon and unlock date in the project header whenever a project work lock is active, and SHALL show concise inline hints in QuickAdd and task editing flows when a draft would be refused by the lock.

#### Scenario: Project page header shows active lock status
- **WHEN** a project work lock is active and the user opens that project's page on web, desktop, or Android
- **THEN** the project header displays a padlock indicator stating that the project is locked until its unlock date

#### Scenario: QuickAdd warns when drafting a dated task for a locked project
- **WHEN** a project work lock is active and the user selects that project with a due date in QuickAdd on web, desktop, or Android
- **THEN** the UI shows a concise inline hint explaining that the project is locked until its unlock date and prevents submitting the dated task
