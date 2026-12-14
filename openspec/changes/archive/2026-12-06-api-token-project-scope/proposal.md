# Proposal

## Why

Personal API tokens currently restrict access only by resource action scopes (such as `tasks:read` or `projects:write`), giving every token visibility across all projects and the Inbox. Adding project-level scoping allows issuing least-privilege tokens bound to a project type (`generic` or `software`) or to an explicit set of projects while keeping unrestricted access as the default.

## What Changes

- Add a mutually exclusive project access restriction to API tokens with three modes:
  - `all`: unrestricted access (default, backward-compatible with existing tokens).
  - `project_type`: dynamic access limited to projects matching a single project type (`generic` or `software`).
  - `projects`: access limited to an explicit list of project IDs (fail-closed if all referenced projects are later deleted).
- Enforce strict isolation across REST API endpoints for project-restricted tokens:
  - Filter project, section, task, search, stats, troiki, harpoon, and `/api/v1/config` list/aggregate payloads to allowed projects only.
  - Return `403 Forbidden` on direct access or mutation of disallowed projects, sections, or tasks, as well as tasks without a project (Inbox and context-only tasks).
  - Return `403 Forbidden` on Inbox endpoints (`/api/v1/inbox/*`, `/api/v1/inbox/processing/*`) and `/api/v1/sync/*`.
  - Enforce mutation boundaries: project creation is allowed under `project_type` only when the requested type matches and forbidden under `projects`; changing a project's type outside an allowed `project_type` is forbidden; creating tasks without a `projectId` or moving tasks outside allowed projects is forbidden; task relation writes require both tasks to be allowed, and reads hide disallowed peer details while preserving `relationSummary`.
  - Leave global metadata endpoints (`contexts`, `labels`, `task-templates`, `settings`, `app-settings`, `state`, `today/lock`, `calendars`, `link-preview`) governed by existing resource scopes, while filtering their project/task sub-endpoints and validating template instantiation target projects.
- Extend `POST /api/v1/api-tokens`, `GET /api/v1/api-tokens`, and add `PATCH /api/v1/api-tokens/:id` (plus OpenAPI spec) to accept, update, and return resource `scopes` and project scope fields (`projectScopeMode`, `projectType`, `projectIds`).
- Extend the MCP `get_token_permissions` tool to report the token's project scope restriction (`projectScopeMode`, `projectType`, `projectIds`) and ensure `fullAccess` reflects unrestricted project access as well as wildcard scopes.
- Update the Settings UI (`ApiTokensSection.svelte`) to let users configure project access when creating a token, display the project scope on existing tokens, and edit an existing token's resource scopes and project scope after creation.

## Capabilities

### New Capabilities
- `api-token-project-scope`: Per-token project visibility and mutation boundaries (`all`, `project_type`, `projects`), strict isolation across REST endpoints, and token management API/UI support (including updating token scopes and project scope after creation).

### Modified Capabilities
- `mcp`: Extend `get_token_permissions` output to include API token project scope restrictions and reflect project restrictions in `fullAccess`.

## Impact

- Database: new SQLite migration adding project scope columns on `api_tokens` and a join table for explicit project IDs.
- Backend: `internal/model`, `internal/auth`, `internal/repo`, `internal/httpapi` (middleware, OpenAPI, and handlers across projects, sections, tasks, views, search, contexts, labels, templates, troiki, harpoon, inbox, meta, sync, and api_tokens), and `internal/mcpserver`.
- Frontend: `frontend/src/lib/api/types.ts`, `frontend/src/lib/api/endpoints/api-tokens.ts`, `frontend/src/lib/components/settings/ApiTokensSection.svelte`, and i18n locale files (`en.json`, `ru.json`).
