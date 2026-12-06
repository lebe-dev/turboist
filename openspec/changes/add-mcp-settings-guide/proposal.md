# Proposal

## Why

Users creating API tokens on the Settings -> API page currently have no in-app instructions for connecting Model Context Protocol (MCP) clients to Turboist. Because the `/mcp` endpoint is opt-in (`MCP_ENABLED=true`) and uses Streamable HTTP with bearer authentication, users need a concise, self-contained connection guide right next to API token management.

## What Changes

- Expose `mcpEnabled` (`boolean`) in `GET /api/v1/config` so the frontend can reflect whether the server has `/mcp` mounted.
- Add a dedicated MCP section (`McpSection.svelte`) to the Settings -> API tab below the API tokens section.
- Show in the MCP section:
  - Server MCP status badge (enabled vs. disabled, noting `MCP_ENABLED=true` when disabled).
  - The Streamable HTTP endpoint URL (`{origin}/mcp`) with a copy button.
  - Brief instructions explaining that the client uses `POST /mcp` with `Authorization: Bearer <API token>` (referencing the API tokens section above for creating a scoped or full-access token).
  - A copyable JSON client configuration snippet for Streamable HTTP MCP clients.
- Add English and Russian localization strings for the new section.

## Capabilities

### New Capabilities

- `mcp-settings-guide`: In-app MCP connection guide on the Settings -> API page, backed by `mcpEnabled` in `GET /api/v1/config`.

### Modified Capabilities

<!-- None -->

## Impact

- Backend: `internal/httpapi/handlers/meta.go`, `cmd/turboist/main.go`, and `NewMetaHandler` test call sites (`internal/httpapi/server_smoke_test.go`, `internal/httpapi/handlers/handlers_logging_test.go`, `internal/httpapi/handlers/testhelper_test.go`).
- Frontend: `frontend/src/lib/api/types.ts`, `frontend/src/lib/components/settings/McpSection.svelte`, `frontend/src/lib/components/settings/McpSection.test.ts`, `frontend/src/routes/(app)/settings/+page.svelte`, `frontend/locales/en.json`, `frontend/locales/ru.json`.
