# mcp Specification

## Purpose

Exposes Turboist's authenticated API surface over the Model Context Protocol (MCP) Streamable HTTP transport on the Go backend, with per-token scope filtering and token permission introspection.

## Requirements

### Requirement: Opt-in MCP endpoint
The `/api/mcp` endpoint SHALL be mounted only when the `MCP_ENABLED` environment variable parses as a true boolean. It defaults to `false`, an unparsable value SHALL fail startup, and when it is false the server SHALL NOT build the tool catalog or register the route.

#### Scenario: Disabled by default
- **WHEN** the server starts without `MCP_ENABLED` or with `MCP_ENABLED=false`
- **THEN** `POST /api/mcp` is not routed, the rest of the API behaves normally, and the startup log reports that MCP is disabled

#### Scenario: Enabled explicitly
- **WHEN** the server starts with `MCP_ENABLED=true`
- **THEN** the MCP endpoint is mounted and behaves as described in the requirements above

#### Scenario: Invalid value
- **WHEN** `MCP_ENABLED` contains a value that is not a boolean
- **THEN** startup fails with an `MCP_ENABLED must be a boolean` error

### Requirement: Stateless Streamable HTTP MCP endpoint
The backend SHALL expose an MCP Streamable HTTP endpoint at `/api/mcp` that handles MCP JSON-RPC 2.0 protocol requests without requiring persistent server-side session state across restarts, and SHALL NOT apply HTTP response compression to `/api/mcp` responses.

#### Scenario: MCP client initializes and pings the server
- **WHEN** an authenticated MCP client sends an `initialize` request followed by a `ping` request to `POST /api/mcp`
- **THEN** the server responds with valid JSON-RPC 2.0 results advertising tools capability without requiring a prior session cookie or in-memory session from an earlier process

#### Scenario: Server restart does not break stateless clients
- **WHEN** the backend process restarts and an authenticated MCP client sends a `tools/list` or `tools/call` request to `POST /api/mcp`
- **THEN** the server handles the request normally using the bearer credential on the request

### Requirement: Bearer authentication and setup guard on MCP
The `/api/mcp` endpoint SHALL enforce the first-run setup check before authentication and SHALL require a valid `Authorization: Bearer <token>` header accepting either a personal API token or a JWT session access token.

#### Scenario: Instance not yet set up
- **WHEN** a client sends a request to `/api/mcp` before first-run setup has created the user
- **THEN** the server responds with HTTP `503` and error code `setup_required`

#### Scenario: Missing or invalid bearer token
- **WHEN** a client sends a request to `/api/mcp` with no `Authorization` header, a malformed header, or an unknown/revoked token
- **THEN** the server responds with HTTP `401` and error code `auth_invalid`

#### Scenario: Expired JWT access token
- **WHEN** a client sends a request to `/api/mcp` with an expired JWT access token
- **THEN** the server responds with HTTP `401` and error code `auth_expired`

#### Scenario: Valid API token or JWT access token
- **WHEN** a client sends a request to `/api/mcp` with a valid API token or a valid JWT access token
- **THEN** the request is authenticated and processed in the context of that user and token

### Requirement: Token permissions introspection tool
The MCP server SHALL expose a `get_token_permissions` tool that is always visible to any authenticated caller regardless of token scopes and returns the caller's authentication method, token name (for API tokens), full-access indicator, granted scopes, effective expanded scopes, project scope restriction (`projectScopeMode`, `projectType`, `projectIds`), and count of available tools without revealing missing scopes or secret token material.

#### Scenario: Restricted API token inspects its permissions
- **WHEN** a client authenticated with an API token named `"Agent"` carrying scopes `["tasks:read", "tasks:write"]` and `projectScopeMode: "all"` invokes `get_token_permissions`
- **THEN** the tool returns `authMethod: "api_token"`, `tokenName: "Agent"`, `fullAccess: false`, `grantedScopes: ["tasks:read", "tasks:write"]`, `effectiveScopes: ["tasks:read", "tasks:write"]`, `projectScopeMode: "all"`, `projectType: null`, `projectIds: []`, and `availableToolsCount` matching the number of tools visible in `tools/list`
- **AND** the response does not contain the plaintext token, token hash, or a list of missing scopes

#### Scenario: Project-restricted wildcard API token inspects its permissions
- **WHEN** a client authenticated with an API token carrying `["*"]` and `projectScopeMode: "project_type"` with `projectType: "software"` invokes `get_token_permissions`
- **THEN** the tool returns `authMethod: "api_token"`, `fullAccess: false`, `grantedScopes: ["*"]`, `effectiveScopes` containing all defined concrete API scopes, `projectScopeMode: "project_type"`, `projectType: "software"`, and `projectIds: []`

#### Scenario: Project-ID-restricted API token inspects its permissions
- **WHEN** a client authenticated with an API token carrying `projectScopeMode: "projects"` and `projectIds: [3, 12]` invokes `get_token_permissions`
- **THEN** the tool returns `projectScopeMode: "projects"`, `projectType: null`, `projectIds: [3, 12]`, and `fullAccess: false`

#### Scenario: Wildcard API token inspects its permissions
- **WHEN** a client authenticated with an API token carrying `["*"]` and `projectScopeMode: "all"` invokes `get_token_permissions`
- **THEN** the tool returns `authMethod: "api_token"`, `fullAccess: true`, `grantedScopes: ["*"]`, `effectiveScopes` containing all defined concrete API scopes, `projectScopeMode: "all"`, `projectType: null`, and `projectIds: []`

#### Scenario: JWT session inspects its permissions
- **WHEN** a client authenticated with a JWT access token invokes `get_token_permissions`
- **THEN** the tool returns `authMethod: "jwt"`, `fullAccess: true`, `grantedScopes: ["*"]`, `effectiveScopes` containing all defined concrete API scopes, `projectScopeMode: "all"`, `projectType: null`, and `projectIds: []`

### Requirement: Full API-token operation coverage as MCP tools
The MCP server SHALL expose a 1-to-1 MCP tool for every API-token-accessible REST operation (excluding the OpenAPI document endpoint `/api/v1/openapi.json`) with a unique deterministic `snake_case` name and a JSON Schema describing its path, query, and body parameters as a flattened input object, while excluding JWT-only account and security endpoints from MCP.

#### Scenario: Full-access token sees all API-token operations
- **WHEN** a client authenticated with a wildcard API token or JWT calls `tools/list`
- **THEN** the returned list contains `get_token_permissions` plus one tool for every API-token-accessible REST operation (excluding `/api/v1/openapi.json`)
- **AND** JWT-only endpoints such as API token management, session management, passkeys, TOTP, backup/restore, and calendar OAuth mutations are not exposed as MCP tools

#### Scenario: Flattened parameters invoke an API operation
- **WHEN** a client invokes a task update tool with flattened arguments combining the path parameter `id` and JSON body fields (such as `title` and `priority`)
- **THEN** the server routes the path parameter to the target URL and the body fields to the JSON request body and returns the updated task payload

### Requirement: Scope-based filtering of tools/list and enforcement on tools/call
The MCP server SHALL filter `tools/list` so an API token sees only tools whose required scopes are all satisfied by the token's granted scopes, and SHALL enforce scope checks on `tools/call` so direct invocation of an unauthorized tool is rejected.

#### Scenario: Restricted API token lists tools
- **WHEN** a client authenticated with an API token carrying only `["tasks:read"]` calls `tools/list`
- **THEN** the returned list contains `get_token_permissions` and only operations whose required scopes are covered by `tasks:read`
- **AND** write operations and operations requiring other resource scopes (including multi-scope operations requiring additional scopes) are omitted

#### Scenario: Restricted API token calls an unauthorized tool directly
- **WHEN** a client authenticated with an API token carrying only `["tasks:read"]` invokes a tool requiring `tasks:write` via `tools/call`
- **THEN** the tool call returns an MCP tool error (`isError: true`) carrying the `forbidden` error envelope (`"insufficient scope"`) without mutating state

### Requirement: Unified execution, error mapping, and real-time invalidation
Executing an API-backed MCP tool SHALL apply the same validation, business rules, DTO formatting, and real-time SSE invalidation publishing as the corresponding REST endpoint, returning JSON payloads on success (or `{"ok": true}` for `204 No Content`) and MCP tool errors (`isError: true`) preserving the API error envelope on `4xx`/`5xx` failures.

#### Scenario: Mutation via MCP publishes SSE invalidation
- **WHEN** an authenticated MCP client creates or completes a task via an MCP tool
- **THEN** the mutation persists using the same validation and service rules as the REST API
- **AND** subscribed SSE clients receive the corresponding invalidation scope event

#### Scenario: Domain or validation error returns structured MCP tool error
- **WHEN** an MCP client invokes a tool that triggers an API error such as `409 task_blocked`, `409 today_locked`, or `400 validation_failed`
- **THEN** the MCP response returns `isError: true` with the API error envelope containing `code`, `message`, and `details`

#### Scenario: No-content API response returns JSON confirmation
- **WHEN** an MCP client invokes a delete operation whose REST endpoint responds with HTTP `204 No Content`
- **THEN** the MCP tool succeeds (`isError: false`) and returns `{"ok": true}`
