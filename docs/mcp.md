# MCP

Turboist can expose its API as tools for Model Context Protocol (MCP) clients.
The endpoint is opt-in and served at `POST {BASE_URL}/api/mcp` over the Streamable
HTTP transport.

## Enable the endpoint

Set `MCP_ENABLED=true` in the server environment and restart the server:

```sh
# .env
MCP_ENABLED=true
```

When enabled, `GET /api/config` reports `"mcpEnabled": true` and
**Settings -> API** shows the MCP server as enabled. Without the variable, or
with `MCP_ENABLED=false`, `/api/mcp` is not routed. Any other value is a startup
error.

The endpoint lives at the server root, not under `/api/v1`, so the standard
reverse-proxy configuration in [Installation](install.md) already covers it.

## Create an API token

Open **Settings -> API -> API tokens** and create a token. A full-access token
(`*`) sees every tool; a scoped token sees only the tools its scopes cover.
The plaintext token is shown once.

MCP also accepts a JWT access token, but it expires after 15 minutes. Use an
API token for a long-lived client.

## Connect a client

Use the instance URL plus `/api/mcp`:

```json
{
  "mcpServers": {
    "turboist": {
      "type": "http",
      "url": "https://todo.example.com/api/mcp",
      "headers": {
        "Authorization": "Bearer <YOUR_API_TOKEN>"
      }
    }
  }
}
```

Different clients name the transport differently. Use the URL and headers
above and pick the Streamable HTTP transport in the client.

Every request carries these headers:

```text
Authorization: Bearer <API token>
Content-Type: application/json
Accept: application/json, text/event-stream
```

The transport is stateless: each `POST` is one JSON-RPC 2.0 message, there is
no `Mcp-Session-Id` and no initialize handshake is required. Responses are
always `application/json`; `GET` and `DELETE` answer `405`.

To check the connection with curl:

```sh
BASE="https://todo.example.com"
TOKEN="your-api-token"

curl -sS "$BASE/api/mcp" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}'
```

## Tools

Each API-token-accessible REST operation becomes one tool. Its name is the
method and path in snake_case after `/api/v1`: `GET /api/v1/tasks/today`
becomes `get_tasks_today`. Arguments are flat - path parameters, query
parameters and body fields sit in the same object:

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": {
    "name": "post_tasks_id_complete",
    "arguments": { "id": 42 }
  }
}
```

JWT-only operations (API tokens, sessions, passkeys, TOTP, backup and restore,
event tickets, calendar OAuth) are not exposed.

- `tools/list` is filtered by the token scopes. A JWT session or a `*` token
  sees the whole catalog.
- Calling a tool the token lacks a scope for still reaches the API and returns
  an MCP tool error with `403 forbidden` and `insufficient scope`.
- `get_token_permissions` is always available and reports the auth method,
  token name, full-access flag, granted and effective scopes and the number of
  visible tools.

Tool results follow the API status. A `2xx` body becomes the text content,
`204 No Content` becomes `{"ok":true}`, and `4xx` or `5xx` sets
`"isError": true` while keeping the API error envelope. Validation, business
rules and real-time invalidation are the same as over REST.

Before first-run setup the endpoint answers `503 setup_required`. Missing,
unknown or revoked credentials answer `401 auth_invalid`; an expired JWT
answers `401 auth_expired`.

## Reference

The protocol details and error examples are in the
[MCP section of the API reference](../API.md#model-context-protocol-mcp).
Scopes are listed in [API tokens and scopes](../API.md#scopes).
