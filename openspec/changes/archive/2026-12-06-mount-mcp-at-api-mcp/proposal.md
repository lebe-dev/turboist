# Proposal

## Why

Mounting the MCP endpoint at `/mcp` places an API endpoint at the server root alongside SPA routes rather than under `/api`, which complicates reverse-proxy routing and separates it from the rest of the server's API surface. Moving the endpoint to `/api/mcp` keeps all backend API endpoints under `/api/*` while remaining outside `/api/v1/*`.

## What Changes

- **BREAKING**: Change the MCP Streamable HTTP endpoint mount path from `/mcp` to `/api/mcp` (served at `POST /api/mcp` when `MCP_ENABLED=true`). The old `/mcp` route is no longer registered and falls through to the SPA catch-all (or 404 when no SPA is mounted).
- Update HTTP response compression exclusion (`skipCompression`) so `/api/mcp` bypasses compression instead of `/mcp`.
- Update backend unit/integration tests, frontend settings MCP guide (`McpSection.svelte`), `.env.example`, and documentation (`API.md`, `docs/configuration.md`, `docs/architecture/backend.md`, `docs/mcp.md`) to reference `/api/mcp`.

## Capabilities

### New Capabilities

<!-- None -->

### Modified Capabilities

- `mcp`: Update the MCP endpoint path from `/mcp` to `/api/mcp` across opt-in mounting, stateless Streamable HTTP transport and compression bypass, and bearer authentication / setup guard requirements.

## Impact

- **Backend**: `internal/httpapi/handlers/mcp.go`, `internal/httpapi/handlers/mount.go`, `internal/httpapi/server.go`, and tests in `internal/httpapi/compress_test.go`, `internal/httpapi/handlers/mcp_test.go`, `internal/mcpserver/auth_test.go`.
- **Frontend**: `frontend/src/lib/api/types.ts`, `frontend/src/lib/components/settings/McpSection.svelte`, `frontend/src/lib/components/settings/McpSection.test.ts`.
- **Documentation & Config**: `.env.example`, `API.md`, `docs/configuration.md`, `docs/architecture/backend.md`, `docs/mcp.md`.
- **External Clients**: Existing MCP clients configured with `{BASE_URL}/mcp` must update their URL to `{BASE_URL}/api/mcp`.
- **Related In-Flight Changes**: `openspec/changes/add-mcp-settings-guide` (if not yet merged/applied) references `/mcp` in its UI guidance and specs and will need to align with `/api/mcp`.
