# Design

## Context

Turboist is a single-binary Go 1.27 service built on Fiber v3 with an embedded SvelteKit SPA (`//go:embed all:frontend/build`). All HTTP routes are registered in `internal/httpapi/handlers/mount.go` and mirrored in `internal/httpapi/handlers/openapi.go` (`Operations()`), where `route_guard_test.go` enforces parity between mounted routes and the `Operations()` table. Every `openapi.Operation` already carries its HTTP method, path, summary, description, auth mode (`AuthNone`, `AuthAPI`, `AuthJWT`), required scopes (`[]string`), and Go types for `Query`, `Request`, and `Response`.

Mutations through `/api/v1/*` pass through `SetupCheckMiddleware`, `APIAuthMiddleware`, `IdempotencyMiddleware`, and `PublishMiddleware` (which emits coarse SSE invalidation events to connected UI clients). See `proposal.md` for motivation and `specs/mcp/spec.md` for behavioral requirements.

## Goals / Non-Goals

**Goals:**
- Provide a stateless Streamable HTTP MCP server at `/mcp` that works out of the box with standard Bearer-authenticated MCP clients and survives single-binary restarts cleanly.
- Keep MCP tools automatically synchronized with `Operations()` so adding or changing an `AuthAPI` endpoint automatically updates MCP schemas and dispatch.
- Preserve all existing REST invariants (validation, scope enforcement, DTO serialization, `Optional[T]` three-state PATCH semantics, and SSE invalidation publishing) without duplicating handler logic.
- Expose `get_token_permissions` without leaking missing scopes or secret token material.

**Non-Goals:**
- OAuth 2.1 authorization server / Dynamic Client Registration / `/.well-known/oauth-*` discovery.
- Stdio transport or a separate CLI proxy binary.
- Exposing `AuthJWT`-only endpoints (sessions, API tokens, passkeys, TOTP, backup/restore, calendar OAuth mutations) over MCP.
- Frontend, desktop, or Android UI changes.

## Decisions

### 1. Official Go MCP SDK in stateless Streamable HTTP mode via Fiber adaptor
- **Choice**: Use `github.com/modelcontextprotocol/go-sdk` (`mcp.NewStreamableHTTPHandler(..., &mcp.StreamableHTTPOptions{Stateless: true})`) mounted onto Fiber v3 at `/mcp` via `github.com/gofiber/fiber/v3/middleware/adaptor`.
- **Rationale**: The official SDK maintains protocol compliance (Streamable HTTP, JSON-RPC 2.0, `initialize`, `tools/list`, `tools/call`, `ping`) and supports per-request `mcp.Server` construction in `getServer func(*http.Request) *mcp.Server`. Stateless mode avoids in-memory session tracking, fits single-binary restarts, and ensures every request carries its own `Authorization: Bearer` header.
- **Alternatives considered**:
  - Custom JSON-RPC 2.0 handler directly on Fiber: avoids a dependency, but requires manually tracking MCP protocol revisions and Streamable HTTP edge cases.
  - Stateful Streamable HTTP sessions: adds session lifecycle/cleanup complexity with no benefit for Bearer-authenticated tool calls.

### 2. Per-request scoped MCP server view with shared prebuilt tool catalog
- **Choice**: At startup, build an immutable catalog of MCP tool descriptors (name, description, JSON Schema, path/query/body binding plan, required scopes) from `handlers.Operations()`. On each authenticated `/mcp` request, pass auth metadata (`authMethod`, `userID`, `tokenID`, `tokenName`, `scopes`, and the raw `Authorization` header) via `context.Context` into the SDK handler. The `getServer` factory builds a lightweight `mcp.Server` registering `get_token_permissions` plus only the catalog tools satisfied by the caller's scopes (all catalog tools for JWT or `*`).
- **Rationale**: Prebuilding JSON schemas once at startup keeps per-request overhead negligible while guaranteeing `tools/list` only advertises tools the token can actually call. Even if a client calls an unlisted tool name directly, the SDK returns a tool-not-found error or internal dispatch enforces `RequireScope` (`403 forbidden`).
- **Wait - unauthorized direct `tools/call` behavior**: To satisfy the spec scenario where calling an existing unauthorized tool returns `isError: true` with `forbidden` ("insufficient scope") rather than a generic "unknown tool", we have two clean options:
  - Register a custom `tools/list` middleware/filter on a shared server (or intercept `tools/call` for known-but-unauthorized tools) so `tools/list` hides unauthorized tools while `tools/call` on a known tool still executes the scope check (returning `isError: true` with the `forbidden` envelope).
  - Specifically, with `go-sdk`'s `Server.AddReceivingMiddleware` (or registering a server-level middleware on `tools/list`), a single `mcp.Server` can hold all tools and filter the `tools/list` response per request context! That is even cleaner and avoids rebuilding `mcp.Server` per request while guaranteeing direct `tools/call` hits the tool handler and returns `403 forbidden` as `isError: true`.

### 3. Internal HTTP dispatch through the Fiber app
- **Choice**: API-backed MCP tools construct an `*http.Request` (method, interpolated path, encoded query string, JSON body, and the caller's `Authorization` header) and dispatch it directly against the mounted `*fiber.App` via `app.Test(req, fiber.TestConfig{Timeout: ...})` (or `fasthttp.RequestCtx` direct serve through `app.Handler()`).
- **Rationale**: Dispatching through `app.Handler()` reuses the exact `/api/v1/*` middleware stack (`APIAuthMiddleware`, `RequireScope`/`RequireAllScopes`, `PublishMiddleware`, error handler, DTO marshaling) with zero network hops and zero handler duplication. Using `app.Handler()` directly with a constructed `fasthttp.RequestCtx` (rather than `app.Test` which is named for tests and spawns a listener/pipe) is allocation-light, synchronous, and respects context cancellation/timeouts.
- **Alternatives considered**:
  - Calling `service.*` directly from MCP tool handlers: would duplicate input parsing, validation, DTO mapping, scope checks, and SSE `PublishMiddleware` logic across ~107 operations.
  - Loopback HTTP over `127.0.0.1`: breaks when bound to non-loopback or Unix sockets, adds TLS/port coupling, and incurs unnecessary TCP overhead.

### 4. Flattened input schema generation from `openapi.Operation`
- **Choice**: Reuse `github.com/swaggest/jsonschema-go` with the same `Optional[T]` and `json.RawMessage` mappings already in `internal/httpapi/openapi/openapi.go` to build one flat JSON Schema `object` per `AuthAPI` operation:
  - Path parameters (e.g., `:id`, `:relationId`) become required top-level `integer` (or `string` if listed in `StringParams`) properties.
  - Query struct fields (from `query:"..."` tags) become top-level properties.
  - Request struct fields (from `json:"..."` tags) become top-level properties.
  - Special case: if `Request` is an open map type (e.g., `PATCH /api/v1/state` with `map[string]any`) and has no path/query parameters, pass the input object directly as the JSON body (or wrap under `body` if combined with path/query params).
  - A unit test verifies zero property-name collisions between path, query, and body fields across all `AuthAPI` operations, and zero duplicate tool names.
- **Rationale**: Flattened arguments (`{"id": 42, "title": "..."}`) are far more ergonomic for MCP clients than nested `{path, query, body}` wrappers, and the collision unit test prevents silent shadowing when new endpoints are added.

### 5. Deterministic `snake_case` tool naming
- **Choice**: Derive tool names deterministically from `Operation` (e.g., `Method` + normalized path segments under `/api/v1/`, or an optional `MCPName` / `OperationID` override on `openapi.Operation` for cleaner verbs like `tasks_get`, `tasks_update`, `tasks_delete`, `tasks_complete`, `projects_list`, `inbox_capture`). Validate uniqueness and `^[a-z0-9_]+$` in unit tests.
- **Rationale**: Stable, readable `snake_case` names are compatible with all MCP clients (some enforce `^[a-zA-Z0-9_-]{1,64}$`).

### 6. Middleware & auth metadata enrichment
- **Choice**: Extend `APIAuthMiddleware` in `internal/httpapi/middleware.go` to also store `tokenID` and `tokenName` in `fiber.Ctx.Locals` (from the already-fetched `model.APIToken`, zero extra DB queries). Add `/mcp` to `skipCompression` in `internal/httpapi/server.go`. Mount `/mcp` on the Fiber app with `SetupCheckMiddleware` and `APIAuthMiddleware`, registered before the SPA catch-all.
- **Rationale**: Keeps `get_token_permissions` O(1) with no extra SQLite lookup and ensures Streamable HTTP responses are never buffered by the `compress` middleware.

### 7. Opt-in mounting through `MCP_ENABLED`
- **Choice**: Read `MCP_ENABLED` in `LoadEnv` (`strconv.ParseBool`, default `false`, empty means disabled, an unparsable value fails startup). `cmd/turboist/main.go` builds the catalog, dispatcher and handler only when the flag is true, and leaves `handlers.MCP` nil otherwise; `MountMCP` treats nil as "do not mount", so `/mcp` does not exist at all.
- **Rationale**: MCP exposes the whole API-token-accessible surface to external clients and consumes a public route namespace. Keeping it off by default avoids exposing an endpoint an operator did not ask for, matches the existing opt-in style of `INBOX_PROCESSING_ENABLED`, and removes the catalog build cost on instances that do not use MCP. A nil handler keeps the gate in one place instead of scattering environment checks through the routing code.

## Risks / Trade-offs

- **[Large tool list for wildcard tokens (~107 tools)]** -> `tools/list` is filtered by token scopes, so scoped API tokens only receive their subset; wildcard tokens explicitly opt into full API access.
- **[Opt-in flag confusion]** -> `/mcp` answers 404 when `MCP_ENABLED` is unset; the startup log states whether the endpoint is enabled, and the configuration reference documents the default.
- **[Property name collision when a future endpoint adds a body/query field matching a path param]** -> Enforced by a unit test over `Operations()` in `just test-backend`, catching collisions at test time before merge.
- **[`fasthttp.RequestCtx` internal dispatch quirks (e.g. request ID, logging, timeouts)]** -> Propagate `X-Request-ID` and `Authorization` headers onto the synthetic `fasthttp.RequestCtx`, and cover dispatch (including SSE `PublishMiddleware` firing, `204` responses, and `4xx`/`5xx` error envelopes) with integration tests.
- **[`go-sdk` API surface / Go 1.27 compatibility]** -> Verify `go-sdk` version and `AddReceivingMiddleware` / `StreamableHTTPHandler` behavior as the first implementation task before building the full catalog.
