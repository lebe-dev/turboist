# task-label-removal Specification

## Purpose

Lets a user detach a label from a task directly on the row where the task is shown, without opening the task detail page.

## Requirements

### Requirement: Remove control on every tag
Every label chip on a task row SHALL expose a remove control: on web and desktop it appears while the pointer is over the chip or the chip has keyboard focus, and on Android it opens from a tap on the chip. Activating the control SHALL remove that label from the task.

#### Scenario: Removing a tag on web and desktop
- **WHEN** the user points at a label chip on a task row on Today, Tomorrow, Week, a project, or the task detail page and activates its remove control
- **THEN** the label is removed from the task, the chip disappears from the row, and the change survives a reload

#### Scenario: Removing a tag on Android
- **WHEN** the user taps a label chip on a task row on Today, Tomorrow, Week, a project, or task details and confirms the "Remove tag" action
- **THEN** the label is removed from the task and the chip disappears from the row

#### Scenario: Remove control is keyboard reachable
- **WHEN** the user moves keyboard focus to a label chip on web or desktop
- **THEN** the remove control becomes visible and can be activated without a pointer

### Requirement: Removal is persisted as an explicit label set
Removing a label SHALL send the task's remaining label names as its complete label set, preserving every other label.

#### Scenario: Removing one of several tags
- **WHEN** a task carries three labels and the user removes the middle one
- **THEN** the task keeps the other two labels and the server stores exactly those two

### Requirement: Automatically applied labels stay removed
When the removed label is produced by an auto-label rule, the removal SHALL also be recorded as an intentional removal so the rule does not reapply it on the next title edit.

#### Scenario: Removing an auto-label
- **WHEN** a task carries an auto-applied label and the user removes it from a row
- **THEN** the label is gone, and editing the task title without reintroducing the rule's mask does not bring it back

### Requirement: Failed removal keeps the tag
When the server rejects the removal, the row SHALL keep the label and the user SHALL be told that the update failed.

#### Scenario: Server error on removal
- **WHEN** the user removes a label and the update request fails
- **THEN** the label remains on the task and an error notification is shown
