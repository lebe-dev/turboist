# Design

## Context

See `proposal.md` for motivation. Currently, `MetaHandler` in `internal/httpapi/handlers/meta.go` exposes workspace bootstrap data and feature flags (such as `totpAvailable`) via `GET /api/v1/config`. On the frontend, `frontend/src/routes/(app)/settings/+page.svelte` renders only `<ApiTokensSection />` inside the `api` settings tab.

The backend MCP endpoint (`POST /mcp`) is opt-in via `MCP_ENABLED=true`, uses stateless Streamable HTTP (JSON-RPC 2.0), and accepts `Authorization: Bearer <token>` using either a personal API token or a JWT access token.

## Goals / Non-Goals

**Goals:**
- Expose `mcpEnabled` in `GET /api/v1/config` so the UI accurately reflects server configuration.
- Add `McpSection.svelte` below `ApiTokensSection` in the Settings -> API tab, matching the existing settings card layout.
- Resolve the displayed MCP URL from the active API base URL (falling back to `window.location.origin` when same-origin) so it is accurate in both web and desktop (Tauri) environments.
- Provide one-click copy buttons for both the endpoint URL and the JSON client configuration snippet.

**Non-Goals:**
- Runtime toggling of `MCP_ENABLED` from the UI (remains a server environment variable).
- Generating or embedding live secret tokens into the static configuration snippet (uses a `<YOUR_API_TOKEN>` placeholder).

## Decisions

- **Piggyback `mcpEnabled` on `GET /api/v1/config` (`MetaHandler`)**:
  - Pass `mcpEnabled bool` to `NewMetaHandler` alongside `totpAvailable` and `inboxProcessing`, and serialize it as `mcpEnabled` in `configResp`.
  - *Alternative considered*: a dedicated `/api/v1/mcp/status` endpoint. Rejected to avoid an extra request and stay consistent with `totpAvailable`.
- **Resolving the MCP URL on the frontend**:
  - Derive the base URL from `getApiBaseUrl()` / `window.location.origin` (stripping any trailing slash) and append `/mcp`, because `/mcp` is mounted at the server root outside `/api/v1`.
  - *Alternative considered*: hardcoding `window.location.origin + '/mcp'`. Rejected because desktop (Tauri) builds connect to a configured remote server URL rather than `tauri://localhost`.
- **Standard Streamable HTTP JSON snippet**:
  - Show a concise `mcpServers` JSON snippet with `"type": "http"`, `"url": "{origin}/mcp"`, and `"headers": { "Authorization": "Bearer <YOUR_API_TOKEN>" }`, plus a short note mentioning `POST /mcp`, Streamable HTTP transport, and token scopes.

## Risks / Trade-offs

- [Minor JSON key differences between MCP clients] -> Display the raw endpoint URL and `Authorization: Bearer <token>` header explicitly above the JSON snippet so users can copy either the URL or the full config.
