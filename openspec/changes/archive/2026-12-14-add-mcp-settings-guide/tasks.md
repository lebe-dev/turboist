# Tasks

## 1. Backend Config Flag

- [x] 1.1 Add `mcpEnabled bool` to `MetaHandler` and `configResp` in `internal/httpapi/handlers/meta.go`, pass `env.MCPEnabled` from `cmd/turboist/main.go`, update existing `NewMetaHandler` test call sites, and add unit tests verifying `GET /api/v1/config` returns `"mcpEnabled": true` and `"mcpEnabled": false` (`just test-backend`).

## 2. Frontend MCP Settings Section

- [x] 2.1 Add `mcpEnabled: boolean` to `ConfigResponse` in `frontend/src/lib/api/types.ts` and add English and Russian translation keys under `settings.api.mcp` in `frontend/locales/en.json` and `frontend/locales/ru.json` (verify TypeScript typecheck and i18n compilation via `just test-frontend`).
- [x] 2.2 Create `frontend/src/lib/components/settings/McpSection.svelte` showing the MCP server status badge, the resolved `{origin}/mcp` Streamable HTTP endpoint URL, bearer authentication guidance, and a copyable JSON client configuration snippet with copy buttons, and render it below `<ApiTokensSection />` in `frontend/src/routes/(app)/settings/+page.svelte` (verify build/typecheck).
- [x] 2.3 Add `frontend/src/lib/components/settings/McpSection.test.ts` covering enabled/disabled status rendering, endpoint URL and JSON snippet content, and clipboard copy behavior, and verify all tests pass with `just test-frontend`.

## 3. Full Verification

- [x] 3.1 Run `just lint` and `just test` and confirm all checks pass with zero errors.
