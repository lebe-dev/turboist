# Tasks

## 1. Domain Model, Validation, and Persistence

- [x] 1.1 Add `ProjectScopeMode` (`all`, `project_type`, `projects`) and `ProjectScope` on `model.APIToken` in `internal/model`, plus `ValidateProjectScope` and `context.Context` helpers (`WithProjectScope` / `ProjectScopeFromContext`) in `internal/auth`; verify with unit tests in `internal/auth` covering all valid and invalid mode/type/ID combinations.
- [x] 1.2 Add SQLite migration `internal/db/migrations/058_api_token_project_scope.sql` adding `project_scope_mode`, `project_scope_type`, and the `api_token_projects` join table with `ON DELETE CASCADE`; verify migration runs cleanly in `internal/db` tests and preserves `mode = "all"` for existing tokens.
- [x] 1.3 Update `internal/repo/api_tokens.go` to persist and load `ProjectScope` (including transactional insert into `api_token_projects` and cascade behavior when projects are deleted); verify with repository tests in `internal/repo/api_tokens_test.go` covering `all`, `project_type`, `projects`, and fail-closed deletion of all referenced projects.
- [x] 1.4 Add a repository method in `internal/repo/api_tokens.go` to transactionally update a token's `scopes` and `ProjectScope` (replacing `api_token_projects` rows and returning not-found for missing or other-user tokens); verify with unit tests in `internal/repo/api_tokens_test.go`.

## 2. Middleware, Token Management API, and OpenAPI

- [x] 2.1 Update `internal/httpapi/middleware.go` so `APIAuthMiddleware` stores `ProjectScope` on `fiber.Ctx` and `c.Context()`, add `GetProjectScope` and `RequireUnrestrictedProjectScope()` middleware, and verify with unit tests in `internal/httpapi/middleware_test.go`.
- [x] 2.2 Update `internal/httpapi/handlers/api_tokens.go` to accept, validate (including verifying referenced project IDs exist), and return `projectScopeMode`, `projectType`, and `projectIds` on `POST /api/v1/api-tokens` and `GET /api/v1/api-tokens`; verify with handler tests in `internal/httpapi/handlers/api_tokens_test.go`.
- [x] 2.3 Update OpenAPI schemas in `internal/httpapi/openapi/openapi.go` (and `API.md` if token payload is documented there) for the new token fields and verify with `go test ./internal/httpapi/...`.
- [x] 2.4 Add `PATCH /api/v1/api-tokens/:id` handler in `internal/httpapi/handlers/api_tokens.go` (supporting partial updates of `scopes` and/or project scope, validation, and `404`/`422`/`401` handling), register it in `internal/httpapi/openapi/openapi.go`, and verify with handler tests in `internal/httpapi/handlers/api_tokens_test.go`.

## 3. Repository SQL Filtering and Handler Isolation

- [x] 3.1 Add a shared SQL project-scope predicate helper in `internal/repo` and wire it into project, task, task-view, search, stats, context sub-list, label sub-list, troiki, harpoon, and meta/config queries so list and aggregate reads filter by `ProjectScopeFromContext(ctx)`; verify with repository tests covering `all`, `project_type`, `projects`, and empty `projects` (`1 = 0`).
- [x] 3.2 Apply `RequireUnrestrictedProjectScope()` to `/api/v1/inbox/*`, `/api/v1/inbox/processing/*`, and `/api/v1/sync/*` routes, and verify restricted tokens receive HTTP `403` while unrestricted tokens and JWT sessions continue to succeed.
- [x] 3.3 Enforce direct-access `403` and mutation boundary checks in `projects`, `sections`, `tasks`, `task_actions`, `task_bulk`, `task_relations`, `templates` (`instantiate`), `troiki`, and `harpoon` handlers (including project creation by type vs `projects` mode, project type changes, task creation/move/bulk/relations, and hiding disallowed peers in `relations` while preserving `relationSummary`); verify with handler tests.

## 4. MCP Permission Introspection

- [x] 4.1 Propagate `ProjectScope` into `mcpserver.AuthInfo` in `internal/mcpserver/auth.go` and `internal/httpapi/handlers/mcp.go`, separate wildcard scope checks from `FullAccess()`, and include `projectScopeMode`, `projectType`, and `projectIds` in `get_token_permissions` in `internal/mcpserver/server.go`; verify with tests in `internal/mcpserver` and `internal/httpapi/handlers/mcp_test.go`.

## 5. Frontend Settings UI

- [x] 5.1 Update `APIToken` / `APITokenWithSecret` types and `apiTokens.create` in `frontend/src/lib/api/types.ts` and `frontend/src/lib/api/endpoints/api-tokens.ts` to support `projectScopeMode`, `projectType`, and `projectIds`; verify with `just test-frontend` / typecheck.
- [x] 5.2 Update `frontend/src/lib/components/settings/ApiTokensSection.svelte` and locale files (`frontend/locales/en.json`, `frontend/locales/ru.json`) with the 3-mode project scope selector, validation, and per-token scope badge in the token list; verify with component tests in `frontend/src/lib/components/settings/ApiTokensSection.test.ts`.
- [x] 5.3 Add `apiTokens.update()` in `frontend/src/lib/api/endpoints/api-tokens.ts` (and request type in `frontend/src/lib/api/types.ts`), add an edit flow in `frontend/src/lib/components/settings/ApiTokensSection.svelte` with `en.json`/`ru.json` translations for updating an existing token's resource `scopes` and project scope, and verify with component tests in `frontend/src/lib/components/settings/ApiTokensSection.test.ts`.

## 6. End-to-End Integration and Verification

- [x] 6.1 Add an end-to-end integration test suite in `internal/httpapi/handlers/` exercising both `project_type` and `projects` tokens across all four endpoint groups (list filtering, direct `403`, inbox/sync `403`, global metadata access, mutation boundaries, dynamic new project visibility, and fail-closed deletion).
- [x] 6.2 Run `just test` and `just lint` and confirm all backend and frontend checks pass.
- [x] 6.3 Add integration test coverage verifying that updating a token via `PATCH /api/v1/api-tokens/:id` immediately updates its REST API isolation boundaries and MCP `get_token_permissions` output.
- [x] 6.4 Re-run `just test` and `just lint` after implementing the token update flow and confirm all backend and frontend checks pass.
