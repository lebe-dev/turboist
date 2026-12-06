# Tasks

## 1. Dependencies and Auth Context Preparation

- [x] 1.1 Add `github.com/modelcontextprotocol/go-sdk` to `go.mod` / `go.sum` and verify `go build ./...` compiles cleanly on Go 1.27.
- [x] 1.2 Extend `APIAuthMiddleware` in `internal/httpapi/middleware.go` to store API token metadata (`tokenID`, `tokenName`) in Fiber locals with getters (`GetTokenID`, `GetTokenName`), and add unit tests in `internal/httpapi/middleware_test.go` verifying both API-token and JWT requests.
- [x] 1.3 Exclude `/mcp` from HTTP compression in `skipCompression` (`internal/httpapi/server.go`) and add a test in `internal/httpapi/compress_test.go` confirming `/mcp` responses are not compressed.

## 2. MCP Tool Catalog and Schema Reflection

- [x] 2.1 Implement MCP tool catalog generation from `handlers.Operations()` (filtering to `AuthAPI` operations and excluding `/api/v1/openapi.json`), deriving unique deterministic `snake_case` tool names and flattened JSON input schemas (path params + query struct + JSON body struct, with `Optional[T]` nullability and open-map body handling such as `PATCH /api/v1/state`). Verify with unit tests that every `AuthAPI` operation (except `/api/v1/openapi.json`) is present, every `AuthJWT` and `AuthNone` operation is excluded, tool names match `^[a-z0-9_]+$` without duplicates, and there are zero property-name collisions between path, query, and body fields.
- [x] 2.2 Implement internal request building and dispatch against the mounted `*fiber.App` handler (`fasthttp.RequestCtx`) that maps flattened tool arguments into path params, URL query params, and JSON body, forwards `Authorization` and `X-Request-ID` headers, formats `2xx` JSON responses (and `{"ok": true}` for `204 No Content`), and maps `4xx`/`5xx` responses to MCP `isError: true` tool results preserving the API error envelope. Verify with unit tests covering GET with path/query params, PATCH with three-state null fields, DELETE returning `204`, map-body PATCH, and `4xx`/`5xx` error envelopes.

## 3. MCP Server, Permissions Tool, and Fiber Mounting

- [x] 3.1 Implement the stateless Streamable HTTP MCP server (`internal/mcpserver/`) using `github.com/modelcontextprotocol/go-sdk`, including the `get_token_permissions` tool (returning `authMethod`, `tokenName`, `fullAccess`, `grantedScopes`, `effectiveScopes`, `availableToolsCount` without leaking missing scopes or secret token material) and per-request `tools/list` scope filtering while keeping `tools/call` scope enforcement intact. Verify with unit tests covering restricted API tokens, wildcard `*` API tokens, and JWT sessions.
- [x] 3.2 Mount `/mcp` on the Fiber app (protected by `SetupCheckMiddleware` and `APIAuthMiddleware`, registered before the SPA catch-all) in `internal/httpapi/handlers/mount.go` and `cmd/turboist/main.go`. Verify with end-to-end HTTP integration tests covering: `503 setup_required` before setup, `401 auth_invalid` / `401 auth_expired` on bad/expired credentials, `initialize` + `ping` + `tools/list` + `tools/call`, `get_token_permissions`, direct `tools/call` on an unauthorized scope returning `isError: true` with `forbidden`, domain errors (`409 task_blocked` / `409 today_locked`), and SSE invalidation publishing on task mutations through `/mcp`.
- [x] 3.3 Document `/mcp` transport, Bearer authentication, scope filtering, and `get_token_permissions` in `docs/architecture/backend.md` and `API.md` (keeping documentation concise and in English). Verify the documented example `curl` / MCP calls match the implemented endpoint behavior.

## 4. Full Verification

- [x] 4.1 Run `just test-backend`, `just lint-backend`, `just test`, and `just lint` and confirm all checks pass without regressions.

## 5. Environment Gate

- [x] 5.1 Add `MCP_ENABLED` (boolean, default `false`) to `Env`/`LoadEnv`, skip catalog construction and `/mcp` mounting when disabled, and fail startup on an unparsable value. Add config tests for default/false/true/invalid and a mount test proving a nil handler registers no `/mcp` route. Document `MCP_ENABLED` in `docs/configuration.md`, `.env.example`, `API.md`, and `docs/architecture/backend.md`.
- [x] 5.2 Re-run `just test-backend`, `just lint-backend`, `just test`, and `just lint` after the gate.
