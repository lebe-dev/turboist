# Tasks

## 1. Backend Routing and Compression Bypass

- [x] 1.1 Change the route path in `MountMCP` (`internal/httpapi/handlers/mcp.go`) and the `Handlers.MCP` comment (`internal/httpapi/handlers/mount.go`) from `/mcp` to `/api/mcp`, and update `internal/httpapi/handlers/mcp_test.go` (including a check that `/mcp` is not mounted as MCP) and `internal/mcpserver/auth_test.go`; verify with `go test ./internal/httpapi/handlers/... ./internal/mcpserver/...`
- [x] 1.2 Change `mcpPath` in `internal/httpapi/server.go` from `/mcp` to `/api/mcp` and update `internal/httpapi/compress_test.go` to test `/api/mcp` compression bypass; verify with `go test ./internal/httpapi/...`

## 2. Configuration and Documentation

- [x] 2.1 Update MCP endpoint path references from `/mcp` to `/api/mcp` in `.env.example`, `API.md`, `docs/configuration.md`, and `docs/architecture/backend.md`, and verify no stale `/mcp` references remain in active source or docs
- [x] 2.2 Update MCP endpoint path references from `/mcp` to `/api/mcp` in `docs/mcp.md`, `frontend/src/lib/api/types.ts`, `frontend/src/lib/components/settings/McpSection.svelte`, and `frontend/src/lib/components/settings/McpSection.test.ts`, and verify with frontend tests (`yarn --cwd frontend test` or `just test-frontend`)

## 3. Verification

- [x] 3.1 Run `just test-backend` and `just lint-backend` and verify all backend tests and linters pass
