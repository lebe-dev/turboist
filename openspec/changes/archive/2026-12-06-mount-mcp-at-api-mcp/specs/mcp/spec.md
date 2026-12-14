# Spec Delta

## MODIFIED Requirements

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
