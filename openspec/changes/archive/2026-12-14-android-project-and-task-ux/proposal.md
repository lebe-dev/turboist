# Proposal

## Why

Completed and cancelled projects clutter the Android Projects screen, the Today bug shortcut defaults to the general Turboist project, and identical link buttons on task details make it hard to choose the right destination.

## What Changes

- Show completed and cancelled projects only in their respective Android Projects filters.
- Default the Android Today bug shortcut to `Turboist - Android` when that project is available and no destination was specified.
- Make buttons for distinct links in an Android task description visually distinguishable before opening them.

## Capabilities

### New Capabilities

- `android-project-filters`: Project visibility and filter counts on the Android Projects screen.
- `android-bug-shortcut`: Default destination for the Android Today bug shortcut.
- `android-task-description-links`: Distinguishable link buttons on Android task details.

### Modified Capabilities

None.

## Impact

The native Android app's Projects presenter, Quick Add presenter, and task detail UI are affected. Existing project and task records, sync contracts, and other clients require no changes.
