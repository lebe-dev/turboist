# api-token-project-scope Specification

## Purpose

Restricts personal API token visibility and mutations to a chosen project scope (`all`, a single `project_type`, or an explicit set of `projects`) with strict isolation across REST endpoints and token management UI.

## Requirements

### Requirement: Project scope modes on API tokens
API tokens SHALL support three mutually exclusive project scope modes: `all` (unrestricted, default when omitted), `project_type` (restricted to projects of type `generic` or `software`), and `projects` (restricted to an explicit non-empty list of existing project IDs).

#### Scenario: Create unrestricted token by default
- **WHEN** a user calls `POST /api/v1/api-tokens` without project scope fields or with `projectScopeMode: "all"`
- **THEN** the server creates the token with `projectScopeMode: "all"`, `projectType: null`, and `projectIds: []`, and returns these fields in the create and list responses

#### Scenario: Create token restricted by project type
- **WHEN** a user calls `POST /api/v1/api-tokens` with `projectScopeMode: "project_type"` and `projectType: "software"`
- **THEN** the server creates the token with `projectScopeMode: "project_type"`, `projectType: "software"`, and `projectIds: []`

#### Scenario: Create token restricted by explicit project IDs
- **WHEN** a user calls `POST /api/v1/api-tokens` with `projectScopeMode: "projects"` and `projectIds: [3, 12]` where both projects exist
- **THEN** the server creates the token with `projectScopeMode: "projects"`, `projectType: null`, and deduplicated `projectIds: [3, 12]`

#### Scenario: Reject invalid project scope combinations
- **WHEN** a user calls `POST /api/v1/api-tokens` with an unknown `projectScopeMode`, or `project_type` without a valid `projectType`, or `projects` with an empty or unknown project ID list, or conflicting fields across modes
- **THEN** the server rejects the request with HTTP `422` and does not create the token

### Requirement: Dynamic evaluation and fail-closed project deletion
Tokens in `project_type` mode SHALL evaluate allowed projects dynamically against each project's current type, and tokens in `projects` mode SHALL remain in `projects` mode with an empty allowlist if all referenced projects are deleted.

#### Scenario: New project of matching type becomes accessible
- **WHEN** a token has `projectScopeMode: "project_type"` and `projectType: "software"` and a new `software` project is created later
- **THEN** the token can access the new project without recreating the token

#### Scenario: Deleting all referenced projects fails closed
- **WHEN** a token has `projectScopeMode: "projects"` with `projectIds: [5]` and project `5` is deleted
- **THEN** the token remains in `projects` mode with `projectIds: []` and is denied access to all projects and tasks

### Requirement: Strict isolation on project, section, and task reads
For any token whose `projectScopeMode` is not `all`, list and aggregate endpoints SHALL return only allowed projects, their sections, and tasks belonging to allowed projects, while direct reads of disallowed projects, sections, or tasks (including tasks without a project) SHALL fail with HTTP `403`.

#### Scenario: List endpoints filter to allowed projects
- **WHEN** a token restricted to `projectType: "software"` calls `/api/v1/projects`, `/api/v1/projects/stats`, `/api/v1/tasks/today`, `/api/v1/tasks/week`, `/api/v1/tasks/backlog`, `/api/v1/tasks/pinned`, `/api/v1/tasks/completed`, `/api/v1/tasks/tomorrow`, `/api/v1/tasks/overdue`, `/api/v1/stats/sidebar`, `/api/v1/stats/week-summary`, `/api/v1/search`, `/api/v1/contexts/:id/projects`, `/api/v1/contexts/:id/tasks`, `/api/v1/labels/:id/projects`, `/api/v1/labels/:id/tasks`, `/api/v1/labels/stats`, `/api/v1/troiki`, `/api/v1/harpoon`, or `/api/v1/config`
- **THEN** every returned project, task, and aggregate count reflects only `software` projects and excludes `generic` projects and tasks without a project

#### Scenario: Direct read of disallowed project, section, or task is rejected
- **WHEN** a token restricted to `projectIds: [3]` requests `GET /api/v1/projects/9`, `GET /api/v1/projects/9/bundle`, `GET /api/v1/sections/:disallowedSectionId`, or `GET /api/v1/tasks/:inboxOrDisallowedTaskId`
- **THEN** the server responds with HTTP `403` and error code `forbidden`

#### Scenario: Task relations hide disallowed peer details while preserving summary
- **WHEN** a token restricted to `projectIds: [3]` reads a task in project `3` that has a relation to a task in project `9`
- **THEN** `relationSummary` still reflects the true blocking state, while relations pointing to tasks outside allowed projects are omitted from the `relations` list

### Requirement: Strict mutation boundaries for project-restricted tokens
For any token whose `projectScopeMode` is not `all`, write operations SHALL be rejected with HTTP `403` whenever the target or resulting project is not allowed by the token.

#### Scenario: Project creation under project_type mode
- **WHEN** a token with `projectScopeMode: "project_type"` and `projectType: "software"` calls `POST /api/v1/contexts/:id/projects`
- **THEN** the request succeeds if `projectType` is `"software"` and returns HTTP `403` if `projectType` is `"generic"` or omitted (defaulting to `"generic"`)

#### Scenario: Project creation under projects mode is forbidden
- **WHEN** a token with `projectScopeMode: "projects"` calls `POST /api/v1/contexts/:id/projects`
- **THEN** the server responds with HTTP `403`

#### Scenario: Changing project type outside allowed type is forbidden
- **WHEN** a token with `projectScopeMode: "project_type"` and `projectType: "software"` calls `PATCH /api/v1/projects/:id` with `projectType: "generic"`
- **THEN** the server responds with HTTP `403` and leaves the project unchanged

#### Scenario: Task creation without project or move outside allowed projects is forbidden
- **WHEN** a project-restricted token creates a task without `projectId`, moves a task to a disallowed project or Inbox (`projectId: null`), executes bulk actions containing any disallowed task or target project, instantiates a template into a disallowed or missing project, or creates/deletes a task relation where either task is disallowed
- **THEN** the server responds with HTTP `403` without mutating state

### Requirement: Inbox and sync endpoints forbidden for project-restricted tokens
Any API token with `projectScopeMode` other than `all` SHALL be denied access with HTTP `403` on Inbox endpoints (`/api/v1/inbox/*`, `/api/v1/inbox/processing/*`) and Sync endpoints (`/api/v1/sync/*`).

#### Scenario: Restricted token calls inbox or sync endpoint
- **WHEN** a token with `projectScopeMode: "project_type"` or `"projects"` sends a request to `/api/v1/inbox`, `/api/v1/inbox/tasks`, `/api/v1/inbox/processing/*`, or `/api/v1/sync/*`
- **THEN** the server responds with HTTP `403` and error code `forbidden`

### Requirement: Global metadata endpoints remain resource-scope governed
Endpoints managing non-project entities (`contexts`, `labels`, `task-templates`, `settings`, `app-settings`, `state`, `today/lock`, `calendars`, `link-preview`) SHALL remain governed by resource scopes for project-restricted tokens, except where a sub-endpoint accesses or targets projects or tasks.

#### Scenario: Restricted token reads labels and contexts
- **WHEN** a token with `projectScopeMode: "project_type"`, `projectType: "software"`, and scopes `["contexts:read", "labels:read"]` calls `GET /api/v1/contexts` or `GET /api/v1/labels`
- **THEN** the request succeeds and returns the user's contexts or labels

### Requirement: Token project scope management in Settings UI
The Settings API Tokens UI SHALL allow selecting a project scope mode (`All projects`, `By project type`, or `Specific projects`) when creating a token, validate required mode inputs before submission, display each token's project scope restriction in the token list, and allow editing an existing token's resource `scopes` and project scope after creation.

#### Scenario: User creates a project-restricted token in Settings
- **WHEN** a user selects `By project type` and chooses `software`, or selects `Specific projects` and picks one or more projects, and submits the token creation form
- **THEN** the UI sends the corresponding `projectScopeMode` and `projectType` or `projectIds` to `POST /api/v1/api-tokens` and renders the resulting project scope indicator on the token row

#### Scenario: User edits an existing token's permissions in Settings
- **WHEN** a user opens the edit flow for an existing token in the token list, modifies its resource `scopes` and/or project scope (`All projects`, `By project type`, or `Specific projects`), and saves the changes
- **THEN** the UI validates the inputs, sends the updated fields to `PATCH /api/v1/api-tokens/:id`, and updates the token row's displayed scopes and project scope indicator

### Requirement: Updating API token permissions after creation
JWT-authenticated callers SHALL be able to update an existing API token's resource `scopes` and/or project scope (`projectScopeMode`, `projectType`, `projectIds`) via `PATCH /api/v1/api-tokens/:id` without rotating the token secret or modifying its `id` or `name`.

#### Scenario: Update resource scopes and project scope
- **WHEN** a JWT-authenticated user sends `PATCH /api/v1/api-tokens/:id` for one of their own tokens with valid `scopes` and/or a valid project scope (`all`, `project_type` with `projectType`, or `projects` with existing `projectIds`)
- **THEN** the server persists the updated permissions transactionally (replacing `api_token_projects` rows as needed), returns HTTP `200` with the updated token metadata, and subsequent REST API and MCP requests using that token immediately enforce the updated permissions

#### Scenario: Partial update preserves omitted permission fields
- **WHEN** a JWT-authenticated user sends `PATCH /api/v1/api-tokens/:id` with only `scopes` (omitting `projectScopeMode`, `projectType`, and `projectIds`) or only project scope fields (omitting `scopes`)
- **THEN** the server updates only the provided permission fields and preserves the existing values of the omitted fields

#### Scenario: Reject invalid updates, missing tokens, or API-token callers
- **WHEN** a caller sends `PATCH /api/v1/api-tokens/:id` with an empty update payload, invalid `scopes`, invalid project scope combinations, or unknown/non-owned `projectIds`
- **THEN** the server rejects the request with HTTP `422` without modifying the token
- **AND** when the token ID does not exist or belongs to another user, the server responds with HTTP `404`
- **AND** when the caller authenticates with an API token instead of a JWT session, the server responds with HTTP `401`
