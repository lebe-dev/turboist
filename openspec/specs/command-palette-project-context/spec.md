# command-palette-project-context Specification

## Purpose

Makes the quick switcher identify the project that owns each task, so two similarly named tasks can be told apart before opening them.

## Requirements

### Requirement: Task rows name their project
Every task shown in the quick switcher SHALL display the project that owns it, and a task held in the Inbox SHALL display the Inbox instead.

#### Scenario: Search result shows its project
- **WHEN** the user searches in the quick switcher and a task from the project "Garden" matches
- **THEN** the task row shows "Garden" beside the title

#### Scenario: Inbox task shows the Inbox
- **WHEN** the quick switcher lists a task with no project
- **THEN** the task row shows the Inbox label

### Requirement: Remembered tasks keep their project
The quick switcher SHALL display the project of a remembered recent task immediately on open, before any search request completes, by recording the project with the recent entry.

#### Scenario: Opening the palette with no query
- **WHEN** the user opens the quick switcher with an empty query and a recent task belongs to a project
- **THEN** that task's row already shows the project name without waiting for a search response

#### Scenario: Project renamed after the task was remembered
- **WHEN** a remembered task's project was renamed since the task was last opened
- **THEN** the row shows the current project name when the project still exists

### Requirement: Older remembered tasks remain usable
A remembered recent task saved without project information SHALL still appear in the quick switcher, without a project name, until it is opened again and remembered with its project.

#### Scenario: Legacy recent entry
- **WHEN** the quick switcher reads a recent task stored by an older version
- **THEN** the task is listed normally and is updated with its project the next time it is opened
