# android-bug-shortcut Specification

## Purpose

Routes bug drafts opened from Android Today to the Android-specific Turboist project.

## Requirements

### Requirement: Android bug shortcut defaults to the Android project

The Android Today bug shortcut SHALL preselect the available Quick Add project named `Turboist - Android` when no destination was specified. The user SHALL be able to change the destination before saving.

#### Scenario: Both Turboist projects are available
- **WHEN** the user opens the Today bug shortcut with both `Turboist` and `Turboist - Android` available
- **THEN** the draft opens with `Turboist - Android` selected and retains the existing bug labels and priority behavior

#### Scenario: Android project is unavailable
- **WHEN** the user opens the Today bug shortcut without a destination and `Turboist - Android` is unavailable
- **THEN** the draft opens without a selected project and the user can choose one manually

#### Scenario: A destination was already specified
- **WHEN** a bug draft is opened with an explicit destination
- **THEN** the draft keeps that destination
