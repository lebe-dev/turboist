# Spec Delta

## ADDED Requirements

### Requirement: Read-only active project work locks in Restrictions
The Restrictions section in Settings across web, desktop, and Android SHALL display a read-only list of projects with an active work lock and their unlock dates, while keeping project lock activation and extension on individual project pages.

#### Scenario: Actively locked projects appear in Restrictions settings
- **WHEN** one or more projects have an active work lock (`workLockedUntil` in the future) and the user opens Settings -> Restrictions
- **THEN** the UI lists each locked project with its unlock date without providing a control to lift or shorten the lock

#### Scenario: No locked projects shows an empty or omitted state
- **WHEN** no projects have an active work lock and the user opens Settings -> Restrictions
- **THEN** the Restrictions section does not show any active project work locks
