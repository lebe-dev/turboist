# Design

## Context

See `proposal.md` for motivation and scope.

Currently, API tokens are stored in `api_tokens` (`id`, `user_id`, `name`, `token_hash`, `scopes`, `created_at`) and authenticated in `APIAuthMiddleware` (`internal/httpapi/middleware.go`), which places `auth_method`, `auth_user_id`, `token_scopes`, `auth_token_id`, and `auth_token_name` into `fiber.Ctx` locals. Resource permissions are enforced per route by `RequireScope` / `RequireAllScopes`. Projects carry a `project_type` column (`generic` or `software`), and tasks carry a nullable `project_id`.

## Goals / Non-Goals

**Goals:**
- Represent mutually exclusive project scope modes (`all`, `project_type`, `projects`) cleanly in SQLite, domain models, REST API, OpenAPI, MCP introspection, and the Settings UI.
- Enforce strict isolation consistently across every project-bound and task-bound endpoint with accurate SQL pagination and aggregate counts.
- Guarantee fail-closed behavior when referenced projects are deleted.
- Preserve full backward compatibility for existing API tokens and callers that omit project scope fields on token creation.

**Non-Goals:**
- Rotating/regenerating an existing token's secret or renaming an existing token (secret and name remain immutable; editing is limited to resource scopes and project scope).
- Combining `project_type` and `projects` on a single token.
- Partial/filtered offline sync (`/api/v1/sync/*`) for project-restricted tokens.
- Filtering SSE invalidation broadcasts (`/api/v1/events`), which carry coarse invalidation scopes rather than task/project payloads.

## Decisions

### 1. Database schema: explicit mode columns + join table
Add migration `058_api_token_project_scope.sql`:
- `api_tokens.project_scope_mode TEXT NOT NULL DEFAULT 'all' CHECK (project_scope_mode IN ('all', 'project_type', 'projects'))`
- `api_tokens.project_scope_type TEXT CHECK (project_scope_type IS NULL OR project_scope_type IN ('generic', 'software'))`
- Join table `api_token_projects (token_id INTEGER NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE, PRIMARY KEY (token_id, project_id))` with an index on `project_id`.

*Rationale:* Storing explicit project IDs in a normalized join table with `ON DELETE CASCADE` keeps referential integrity intact and avoids stale IDs. Pairing it with an explicit `project_scope_mode` column guarantees fail-closed semantics: deleting every project referenced by a `projects`-mode token empties the join rows while keeping `project_scope_mode = 'projects'`, so the token can access zero projects rather than silently becoming unrestricted.

*Alternative considered:* Storing a JSON array of project IDs on `api_tokens`. Rejected because deleted projects would leave dangling IDs and complicate SQL filtering.

### 2. Value object `model.ProjectScope` and request context propagation
Introduce `model.ProjectScopeMode` (`all`, `project_type`, `projects`) and `model.ProjectScope` (`Mode`, `ProjectType *model.ProjectType`, `ProjectIDs []int64`) with validation in `internal/auth` alongside `ValidateScopes`.

`APIAuthMiddleware` attaches `apiToken.ProjectScope` to both `fiber.Ctx` locals and `c.Context()` (via a context helper, e.g. `auth.WithProjectScope` / `auth.ProjectScopeFromContext`). JWT sessions default to `ProjectScope{Mode: ProjectScopeAll}`.

*Rationale:* Placing `ProjectScope` on `context.Context` as well as `fiber.Ctx` lets repository queries and services read it cleanly without breaking every repository method signature, while keeping middleware and handler guards explicit.

### 3. SQL-level filtering for lists/aggregates + explicit guards for direct access and mutations
- **Route-level guard:** Add `httpapi.RequireUnrestrictedProjectScope()` middleware for `/api/v1/inbox/*`, `/api/v1/inbox/processing/*`, and `/api/v1/sync/*`, returning `403 Forbidden` (`"project access denied"`) whenever `scope.IsRestricted()` is true.
- **SQL predicate helper in `internal/repo`:** Build a single reusable SQL filter helper for `projects` (`p.project_type = ?` for `project_type`, `p.id IN (?, ...)` or `1 = 0` when empty for `projects`) and `tasks` (`t.project_id IS NOT NULL AND t.project_id IN (SELECT id FROM projects WHERE ...)`). Apply it in project, task, task-view, search, stats, context sub-list, label sub-list, troiki, harpoon, and `/config` queries.
- **Direct access and mutation checks:** For single-entity endpoints (`/projects/:id*`, `/sections/:id*`, `/tasks/:id*`, `/tasks/bulk/*`, `/tasks/group`, `/tasks/:id/relations*`, `/task-templates/:id/instantiate`, `/contexts/:id/projects`), verify the target project (and for moves/updates/relations, both source and destination projects) against `ProjectScope` before reading/mutating and return `403 Forbidden` on denial.
- **Task relations on read:** Keep `RelationSummary` computed from the full relation table so `BlockedByOpen` remains truthful, and filter the hydrated `Relations` slice to omit peers whose project is not allowed.

*Rationale:* Filtering in SQL keeps `LIMIT`/`OFFSET` pagination, `total` counts, and sidebar/week/project/label statistics exact. Filtering in Go after querying would produce short pages and inaccurate counts.

### 4. MCP `AuthInfo` separation between wildcard scopes and full access
In `internal/mcpserver/auth.go`, add `ProjectScope model.ProjectScope` to `AuthInfo` (populated from `fiber.Ctx` in `internal/httpapi/handlers/mcp.go`).
- `HasScope(scope)` checks `a.Method == AuthMethodJWT || auth.HasScope(a.Scopes, scope)` so a wildcard token (`["*"]`) with a project restriction still sees and can invoke its resource-scoped tools.
- `FullAccess()` returns `true` only when `a.Method == AuthMethodJWT || (slices.Contains(a.Scopes, auth.ScopeWildcard) && !a.ProjectScope.IsRestricted())`.
- `get_token_permissions` includes `projectScopeMode`, `projectType` (nullable), and `projectIds` (sorted slice, empty when not in `projects` mode).

*Rationale:* A wildcard token restricted to `software` projects does not have full access to the account, so `fullAccess` must be `false`, while its resource scopes still authorize tool visibility in `tools/list`.

### 5. Frontend Settings UI
Extend `APIToken` and `APITokenWithSecret` types and `apiTokens.create()` in `frontend/src/lib/api/` to carry `projectScopeMode`, `projectType`, and `projectIds`.
In `ApiTokensSection.svelte`:
- Load projects (or reuse existing projects endpoint) when the section mounts so the user can pick specific projects when `Specific projects` mode is selected.
- Add a 3-way selector (`All projects`, `By project type`, `Specific projects`) with a conditional type picker (`generic` / `software`) or searchable/checkbox project multi-select.
- Disable submission until the selected mode has valid input (e.g., at least one project selected in `projects` mode).
- Display a concise badge on each token row showing its project scope (e.g. "All projects", "Software projects", "Generic projects", or project names / count, handling deleted projects gracefully).
- Provide an edit action on each token row to update its resource `scopes` and project scope (`projectScopeMode`, `projectType`, `projectIds`) via `PATCH /api/v1/api-tokens/:id`, pre-populated with the token's current values and validated before submission.

### 6. Mutable token permissions via `PATCH /api/v1/api-tokens/:id`
Add `PATCH /api/v1/api-tokens/:id` under the JWT-only `/api/v1/api-tokens` route group:
- **Partial-update payload:** Accepts optional `scopes` (`[]string`) and optional project scope fields (`projectScopeMode`, `projectType`, `projectIds`). At least one of `scopes` or `projectScopeMode` must be provided; providing `projectType` or `projectIds` without `projectScopeMode` is rejected with `422`.
- **Validation:** Reuses `auth.ValidateScopes` when `scopes` is provided and `auth.ValidateProjectScope` plus project ownership/existence checks when `projectScopeMode` is provided.
- **Persistence:** Executes in a single SQLite transaction in `internal/repo/api_tokens.go` to update `api_tokens.scopes`, `project_scope_mode`, `project_scope_type`, and replace `api_token_projects` rows (returning not-found -> `404` when the token does not exist for `user_id`).
- **Immediate enforcement:** `APIAuthMiddleware` loads the token row and `api_token_projects` on each request, so updated permissions take effect immediately across both REST API and MCP (`get_token_permissions`) without caching issues.

## Risks / Trade-offs

- [Missed endpoint leaks unfiltered projects or tasks] -> Audit every route registered in `internal/httpapi/handlers/mount.go` against the four endpoint groups and add integration tests covering list filtering, direct `403` denial, Inbox/Sync `403`, and mutation boundaries for both `project_type` and `projects` modes.
- [Context-based SQL filtering could be bypassed if a repo method forgets to apply it] -> Centralize the SQL clause helper in `internal/repo` and add a dedicated integration test suite covering every task view, search, stats, troiki, harpoon, meta/config, context, and label sub-endpoint.
- [All projects in a `projects`-mode token get deleted] -> Handled explicitly via `ON DELETE CASCADE` + `1 = 0` SQL predicate when `mode == 'projects'` and `len(projectIDs) == 0`; UI displays an "0 projects (no access)" indicator so the user knows the token is inactive and can revoke it.

## Migration Plan

1. Apply migration `058_api_token_project_scope.sql` automatically on startup via existing migration runner.
2. All existing rows in `api_tokens` receive `project_scope_mode = 'all'` and `project_scope_type = NULL` with no rows in `api_token_projects`, preserving existing behavior with zero downtime.
3. Rollback is straightforward before any restricted tokens are created; if rolled back after creation, restricted tokens would need to be revoked first to avoid widening their access.
