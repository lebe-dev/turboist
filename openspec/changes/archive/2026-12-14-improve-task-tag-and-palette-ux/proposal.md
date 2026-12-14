# Proposal

## Why

Removing a tag from a task is clumsy: rows only display tags, so the tag has to be removed from the task detail page. The quick switcher hides the project a task belongs to when the list shows remembered recent tasks, signing out is immediate, and agents creating tasks through the API or MCP lose the project's or parent task's tags.

## What Changes

- Show a remove control on task tags in rows and remove the tag in place on Today, Tomorrow, Week, project, and task screens. Web and desktop reveal it on hover; Android opens a small "Remove tag" action when a tag is tapped.
- Show the owning project for every task row in the quick switcher, including remembered recent tasks and search results.
- Ask for confirmation before signing out from the user menu on web and desktop.
- Inherit labels on task creation through the API and MCP when `labels` is omitted: a subtask inherits its parent task's labels, otherwise the task inherits its project's labels. An explicit `labels` array, including an empty one, disables inheritance.

## Capabilities

### New Capabilities

- `task-label-removal`: In-place tag removal from task rows and task details across web, desktop, and Android.
- `command-palette-project-context`: The quick switcher names the project owning each task, including remembered recents.
- `logout-confirmation`: A confirmation step before signing out from the user menu.
- `task-label-inheritance`: Label inheritance rules for tasks created through the REST API and MCP.

### Modified Capabilities

None.

## Impact

- Frontend: `LabelChips`, `TaskItem`, the task detail page, the quick switcher, its recent-items store, the sidebar logout flow, and localization files.
- Android: task row tags, task list callbacks, and the tag removal write path.
- Backend: task creation service and its callers in the REST handlers; MCP changes follow automatically because MCP dispatches to the same API routes.
- Existing project creation through the web already sends labels explicitly, so its behavior is unchanged.
