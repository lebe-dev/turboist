# Spec Delta

## MODIFIED Requirements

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
