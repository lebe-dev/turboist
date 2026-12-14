# android-project-filters Specification

## Purpose

Keeps completed and cancelled projects out of general browsing while making each status easy to find on Android.

## Requirements

### Requirement: Completed and cancelled projects use dedicated filters

The Android Projects screen SHALL show completed projects only in the Completed filter and cancelled projects only in the Cancelled filter. Search within the screen SHALL respect the selected filter, and each filter's count SHALL reflect its project membership before search.

#### Scenario: General and type filters exclude completed and cancelled projects
- **WHEN** the user opens All or selects Generic or Software
- **THEN** completed and cancelled projects are excluded from the project list and the corresponding filter counts
- **AND** open and archived projects remain eligible under the existing type rules

#### Scenario: Each status filter shows its own projects
- **WHEN** the user selects Completed, Cancelled, or Archived
- **THEN** only projects with the selected status are eligible to appear

#### Scenario: Search respects project status
- **WHEN** a search term matches the title of a completed or cancelled project
- **THEN** the matching project appears in search results only while its own status filter is selected
