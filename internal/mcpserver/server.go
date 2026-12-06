package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/model"
)

// permissionsToolName always appears in tools/list and is always callable: a
// caller must be able to see what its credential allows.
const permissionsToolName = "get_token_permissions"

// methodListTools is the JSON-RPC method whose result is filtered per caller.
const methodListTools = "tools/list"

// permissionsInputSchema is the empty argument object of get_token_permissions.
var permissionsInputSchema = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)

// Handler serves the tool catalog over the Streamable HTTP transport. The
// catalog and dispatcher are shared; a fresh MCP server is built per request
// because what it advertises depends on the caller's credential.
type Handler struct {
	catalog    *Catalog
	dispatcher *Dispatcher
	tools      []Tool
	version    string
}

// NewHandler builds a handler over a catalog built once at startup and a
// dispatcher that reaches the mounted API.
func NewHandler(cat *Catalog, dispatcher *Dispatcher) *Handler {
	h := &Handler{catalog: cat, dispatcher: dispatcher, version: "dev"}
	if cat != nil {
		h.tools = cat.Tools()
	}
	return h
}

// WithVersion sets the version reported in the MCP initialize result.
func (h *Handler) WithVersion(version string) *Handler {
	if version != "" {
		h.version = version
	}
	return h
}

// Catalog returns the handler's tool catalog.
func (h *Handler) Catalog() *Catalog {
	return h.catalog
}

// ServerFor builds the MCP server exposed to one caller. Every catalog tool is
// registered, so a direct call of a tool the caller lacks a scope for still
// reaches the API and comes back as a 403 envelope; tools/list is narrowed to
// the tools that caller may use.
func (h *Handler) ServerFor(a AuthInfo) *mcp.Server {
	visible := h.visibleTools(a)

	srv := mcp.NewServer(&mcp.Implementation{Name: "turboist", Version: h.version}, nil)
	srv.AddReceivingMiddleware(filterToolsList(visible))

	srv.AddTool(&mcp.Tool{
		Name:        permissionsToolName,
		Description: "Report the permissions and tools this credential grants.\n\nAlways available.",
		InputSchema: permissionsInputSchema,
	}, h.permissionsHandler(a, len(visible)))

	for _, tool := range h.tools {
		srv.AddTool(&mcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		}, h.toolHandler(a, tool))
	}
	return srv
}

// permissionsHandler answers get_token_permissions. The output never names a
// missing scope or anything secret: no token id, hash or raw token.
func (h *Handler) permissionsHandler(a AuthInfo, availableTools int) mcp.ToolHandler {
	return func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		granted := []string{auth.ScopeWildcard}
		effective := slices.Clone(auth.ValidScopes)
		if a.Method != AuthMethodJWT {
			granted = sortedCopy(a.Scopes)
			if slices.Contains(a.Scopes, auth.ScopeWildcard) {
				effective = slices.Clone(auth.ValidScopes)
			} else {
				effective = sortedCopy(a.Scopes)
			}
		}

		scopeMode, projectType, projectIDs := resolveProjectScopeOutput(a)

		out := tokenPermissions{
			AuthMethod:          a.Method,
			TokenName:           a.TokenName,
			FullAccess:          a.FullAccess(),
			GrantedScopes:       granted,
			EffectiveScopes:     effective,
			ProjectScopeMode:    scopeMode,
			ProjectType:         projectType,
			ProjectIDs:          projectIDs,
			AvailableToolsCount: availableTools,
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return nil, fmt.Errorf("mcpserver: marshal permissions: %w", err)
		}
		return textResult(string(raw), false), nil
	}
}

func resolveProjectScopeOutput(a AuthInfo) (model.ProjectScopeMode, *model.ProjectType, []int64) {
	mode := a.ProjectScope.Mode
	if a.Method == AuthMethodJWT || mode == "" {
		return model.ProjectScopeAll, nil, []int64{}
	}
	var projectType *model.ProjectType
	if mode == model.ProjectScopeProjectType && a.ProjectScope.ProjectType != nil {
		pt := *a.ProjectScope.ProjectType
		projectType = &pt
	}
	projectIDs := []int64{}
	if mode == model.ProjectScopeProjects && len(a.ProjectScope.ProjectIDs) > 0 {
		projectIDs = slices.Clone(a.ProjectScope.ProjectIDs)
		slices.Sort(projectIDs)
	}
	return mode, projectType, projectIDs
}

// toolHandler dispatches one catalog tool through the mounted API.
func (h *Handler) toolHandler(a AuthInfo, tool Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := make(map[string]json.RawMessage)
		if req.Params != nil && len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, fmt.Errorf("mcpserver: decode arguments for %q: %w", tool.Name, err)
			}
		}
		res, err := h.dispatcher.Dispatch(ctx, Call{
			Tool:          tool,
			Args:          args,
			Authorization: a.Authorization,
			RequestID:     requestID(req),
		})
		if err != nil {
			return nil, err
		}
		return textResult(string(res.Body), res.IsError), nil
	}
}

// HTTPHandler serves the MCP transport over net/http. authFor resolves the
// caller when the request does not already carry an AuthInfo in its context.
// A request without a caller yields no server, which the transport answers
// with 400; the Fiber route rejects unauthenticated requests before this.
func (h *Handler) HTTPHandler(authFor func(*http.Request) (AuthInfo, bool)) http.Handler {
	getServer := func(r *http.Request) *mcp.Server {
		info, ok := authFromRequest(r)
		if !ok && authFor != nil {
			info, ok = authFor(r)
		}
		if !ok {
			return nil
		}
		return h.ServerFor(info)
	}
	return mcp.NewStreamableHTTPHandler(getServer, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
}

// FiberHandler bridges the transport into Fiber. The caller identity resolved
// from the Fiber context is stored there so the net/http transport, running on
// the same request, can retrieve it.
func (h *Handler) FiberHandler(authFor func(fiber.Ctx) (AuthInfo, bool)) fiber.Handler {
	next := adaptor.HTTPHandlerWithContext(h.HTTPHandler(nil))
	return func(c fiber.Ctx) error {
		if authFor != nil {
			if info, ok := authFor(c); ok {
				c.SetContext(WithAuth(c.Context(), info))
			}
		}
		return next(c)
	}
}

// visibleTools lists the tool names a caller may see. get_token_permissions is
// always part of the set.
func (h *Handler) visibleTools(a AuthInfo) map[string]struct{} {
	visible := make(map[string]struct{}, len(h.tools)+1)
	visible[permissionsToolName] = struct{}{}
	for _, tool := range h.tools {
		if toolVisible(a, tool) {
			visible[tool.Name] = struct{}{}
		}
	}
	return visible
}

func toolVisible(a AuthInfo, tool Tool) bool {
	for _, scope := range tool.Scopes {
		if !a.HasScope(scope) {
			return false
		}
	}
	return true
}

// filterToolsList drops the tools a caller may not use from tools/list. Calls
// are not filtered: a known tool dispatches and the API answers the scope
// refusal, which is clearer to the client than a missing tool.
func filterToolsList(visible map[string]struct{}) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if err != nil || method != methodListTools {
				return res, err
			}
			list, ok := res.(*mcp.ListToolsResult)
			if !ok {
				return res, nil
			}
			kept := make([]*mcp.Tool, 0, len(list.Tools))
			for _, tool := range list.Tools {
				if _, ok := visible[tool.Name]; ok {
					kept = append(kept, tool)
				}
			}
			list.Tools = kept
			return list, nil
		}
	}
}

func authFromRequest(r *http.Request) (AuthInfo, bool) {
	if ctx, ok := adaptor.LocalContextFromHTTPRequest(r); ok {
		if info, ok := AuthFromContext(ctx); ok {
			return info, true
		}
	}
	if r != nil {
		if info, ok := AuthFromContext(r.Context()); ok {
			return info, true
		}
	}
	return AuthInfo{}, false
}

func requestID(req *mcp.CallToolRequest) string {
	if req == nil || req.Extra == nil || req.Extra.Header == nil {
		return ""
	}
	return req.Extra.Header.Get("X-Request-ID")
}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
		IsError: isError,
	}
}

func sortedCopy(values []string) []string {
	out := slices.Clone(values)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return out
}

// tokenPermissions is the get_token_permissions output.
type tokenPermissions struct {
	AuthMethod          string                 `json:"authMethod"`
	TokenName           string                 `json:"tokenName"`
	FullAccess          bool                   `json:"fullAccess"`
	GrantedScopes       []string               `json:"grantedScopes"`
	EffectiveScopes     []string               `json:"effectiveScopes"`
	ProjectScopeMode    model.ProjectScopeMode `json:"projectScopeMode"`
	ProjectType         *model.ProjectType     `json:"projectType"`
	ProjectIDs          []int64                `json:"projectIds"`
	AvailableToolsCount int                    `json:"availableToolsCount"`
}
