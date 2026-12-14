# mcp-settings-guide Specification

## Purpose

Provides an in-app MCP connection guide on the Settings -> API page, showing server MCP availability, the Streamable HTTP endpoint, bearer authentication instructions, and a copyable client configuration snippet.

## Requirements

### Requirement: Server MCP availability in config
`GET /api/v1/config` SHALL include an `mcpEnabled` boolean field indicating whether the `/mcp` endpoint is mounted on the server (`MCP_ENABLED=true`).

#### Scenario: MCP enabled on server
- **WHEN** the server starts with `MCP_ENABLED=true` and an authenticated client requests `GET /api/v1/config`
- **THEN** the response JSON contains `"mcpEnabled": true`

#### Scenario: MCP disabled on server
- **WHEN** the server starts without `MCP_ENABLED` or with `MCP_ENABLED=false` and an authenticated client requests `GET /api/v1/config`
- **THEN** the response JSON contains `"mcpEnabled": false`

### Requirement: Dedicated MCP section on the API settings tab
The Settings -> API tab SHALL render a separate MCP section below the API tokens section with a heading, a brief description, and a server status indicator.

#### Scenario: MCP section displays enabled status
- **WHEN** the user opens Settings -> API and `config.mcpEnabled` is `true`
- **THEN** the MCP section displays an enabled status badge

#### Scenario: MCP section displays disabled status and setup hint
- **WHEN** the user opens Settings -> API and `config.mcpEnabled` is `false`
- **THEN** the MCP section displays a disabled status badge and a short note to set `MCP_ENABLED=true` on the server

### Requirement: MCP connection details and copyable configuration
The MCP section SHALL display the Streamable HTTP endpoint URL (`{origin}/mcp`), note that requests use `POST` with `Authorization: Bearer <token>` (using a token created above), and provide a copyable JSON client configuration snippet with copy actions.

#### Scenario: User views connection details
- **WHEN** the user opens the Settings -> API tab
- **THEN** the MCP section shows the resolved `{origin}/mcp` endpoint URL, the `Authorization: Bearer` authentication requirement, and a JSON client configuration snippet containing that URL and header

#### Scenario: User copies endpoint URL or config snippet
- **WHEN** the user clicks the copy button for the endpoint URL or the configuration snippet
- **THEN** the corresponding text is copied to the clipboard and a confirmation toast is displayed
