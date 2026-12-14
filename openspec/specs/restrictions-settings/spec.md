# restrictions-settings Specification

## Purpose

Provides a single Restrictions section in Settings across all platforms to configure weekly lock behavior, view active lock status, and manage per-project Today and Week lock exemptions.

## Requirements

### Requirement: Dedicated Restrictions section in Settings
The system SHALL provide a dedicated Restrictions section in Settings across web, desktop, and Android (`restrictions` tab on web/desktop, `SettingsSection.RESTRICTIONS` on Android).

#### Scenario: User opens Restrictions in Settings
- **WHEN** the user navigates to Settings and selects the Restrictions section
- **THEN** the UI displays the weekly lock enable toggle, active lock status for Today and Week locks, and per-project exemption controls

### Requirement: Weekly lock feature toggle in Settings
The Restrictions section SHALL include a toggle bound to `weekLockEnabled` in user settings that controls whether the weekly lock button is available on the Planning screen.

#### Scenario: Enabling weekly lock feature in Settings
- **WHEN** the user enables the weekly lock toggle in Settings -> Restrictions
- **THEN** `weekLockEnabled` is persisted as true and the lock button becomes visible on the Planning screen

#### Scenario: Disabling weekly lock feature does not lift an active lock
- **WHEN** the user disables `weekLockEnabled` in Settings while a weekly lock is already active
- **THEN** the existing `weekLockUntil` remains enforced until it expires at the end of the week

### Requirement: Unified per-project lock exemptions in Settings
The Restrictions section SHALL allow toggling `todayLockExempt` and `weekLockExempt` independently for each project, and individual project settings views SHALL NOT display lock exemption toggles.

#### Scenario: Toggling per-project exemptions in Restrictions settings
- **WHEN** the user toggles `todayLockExempt` or `weekLockExempt` for a project inside Settings -> Restrictions
- **THEN** the project's exemption flag is updated and synced across clients

#### Scenario: Project settings UI omits lock exemption toggles
- **WHEN** the user opens a project's settings or edit menu on web, desktop, or Android
- **THEN** no Today lock or Week lock exemption toggle is shown there

### Requirement: Read-only active project work locks in Restrictions
The Restrictions section in Settings across web, desktop, and Android SHALL display a read-only list of projects with an active work lock and their unlock dates, while keeping project lock activation and extension on individual project pages.

#### Scenario: Actively locked projects appear in Restrictions settings
- **WHEN** one or more projects have an active work lock (`workLockedUntil` in the future) and the user opens Settings -> Restrictions
- **THEN** the UI lists each locked project with its unlock date without providing a control to lift or shorten the lock

#### Scenario: No locked projects shows an empty or omitted state
- **WHEN** no projects have an active work lock and the user opens Settings -> Restrictions
- **THEN** the Restrictions section does not show any active project work locks
