# logout-confirmation Specification

## Purpose

Prevents accidental sign-outs from the user menu by asking for confirmation before the session is ended.

## Requirements

### Requirement: Signing out asks for confirmation
Signing out from the user menu in the web and desktop clients SHALL show a confirmation dialog first, and SHALL end the session only after the user confirms.

#### Scenario: Confirmed sign-out
- **WHEN** the user chooses sign out from the user menu and confirms the dialog
- **THEN** the session ends and the client returns to the login screen

#### Scenario: Cancelled sign-out
- **WHEN** the user chooses sign out from the user menu and dismisses the dialog
- **THEN** the session stays active and no local data is cleared

### Requirement: Unsent changes are named in the confirmation
When the offline outbox holds pending or failed changes, the confirmation SHALL state their count and that signing out discards them, replacing the separate unsent-changes dialog.

#### Scenario: Signing out with unsent changes
- **WHEN** the user signs out while the outbox holds two unsent changes
- **THEN** one confirmation dialog names the two changes, and confirming clears them and ends the session
