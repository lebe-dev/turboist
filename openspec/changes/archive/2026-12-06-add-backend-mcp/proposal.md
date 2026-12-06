# Proposal

## Why

External MCP clients currently have to fetch the OpenAPI specification and construct raw HTTP requests manually to interact with Turboist. Adding native Model Context Protocol (MCP) support directly to the Go backend provides a first-class, authenticated, scope-aware tool interface that stays automatically synchronized with the entire API surface.

## What Changes

- Add a stateless Streamable HTTP MCP endpoint at `/mcp` on the Go backend (Fiber v3), built on the official `github.com/modelcontextprotocol/go-sdk`, gated by `MCP_ENABLED` (default `false`). When disabled, the catalog and handler are not built and the route is not mounted.
- Authenticate `/mcp` requests with the existing `SetupCheckMiddleware` and `APIAuthMiddleware` (`Authorization: Bearer <API token | JWT>`), preserving the existing security boundary where JWT-only account/security endpoints remain excluded from MCP.
- Auto-register 1-to-1 MCP tools for every `AuthAPI` operation declared in `internal/httpapi/handlers/openapi.go` (excluding `/api/v1/openapi.json`), using flattened JSON input schemas and deterministic `snake_case` tool names.
- Filter `tools/list` per authenticated caller based on the token's granted scopes and dispatch `tools/call` internally through the Fiber router so validation, scope enforcement, DTO serialization, and SSE invalidation publishing remain unified.
- Add a dedicated `get_token_permissions` MCP tool available to any authenticated caller that reports the current token's authentication method, token name (for API tokens), full-access flag, granted scopes, effective expanded scopes, and count of available tools without exposing missing scopes.
- Update backend documentation (`docs/architecture/backend.md` and `API.md` or a dedicated MCP guide) to cover `/mcp` usage and authentication.

## Capabilities

### New Capabilities
- `mcp`: Authenticated Streamable HTTP MCP server on the Go backend exposing full `AuthAPI` coverage as scope-filtered tools plus a token permissions introspection tool.

### Modified Capabilities

## Impact

- **Dependencies**: Adds `github.com/modelcontextprotocol/go-sdk` to `go.mod`.
- **Configuration**: `internal/config/config.go` reads `MCP_ENABLED` (boolean, default `false`) and rejects an unparsable value at startup. `cmd/turboist/main.go` builds the catalog and mounts `/mcp` only when it is true.
- **HTTP layer**:
  - `internal/httpapi/middleware.go`: Record API token metadata (ID and name) in request context alongside scopes.
  - `internal/httpapi/server.go`: Exclude `/mcp` from response compression (`skipCompression`) to avoid buffering Streamable HTTP responses.
  - `internal/httpapi/handlers/mount.go` & `cmd/turboist/main.go`: Mount `/mcp` before the SPA catch-all.
  - `internal/httpapi/handlers/openapi.go`: Ensure stable operation metadata / IDs for MCP tool generation.
- **New package**: `internal/mcpserver/` (or `internal/httpapi/mcp/`) containing tool catalog generation from `openapi.Operation`, schema reflection, internal Fiber dispatch, and the `get_token_permissions` tool.
- **Clients**: Backend-only change; no frontend, desktop, or Android changes required. Existing REST API and SSE contracts remain unchanged.
