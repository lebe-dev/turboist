package handlers

import (
	"github.com/gofiber/fiber/v3"

	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/mcpserver"
)

// MountMCP mounts the stateless MCP endpoint. It sits outside /api/v1 because
// it has its own transport, but it runs the same setup check and API auth, and
// hands the resolved caller to the transport. The SPA catch-all must be
// registered after it.
func MountMCP(app *fiber.App, deps httpapi.Deps, handler *mcpserver.Handler) {
	if handler == nil {
		return
	}
	app.All("/api/mcp",
		httpapi.SetupCheckMiddleware(deps.UserRepo),
		httpapi.APIAuthMiddleware(deps.JWTIssuer, deps.APITokenRepo, deps.APITokenSalt),
		handler.FiberHandler(func(c fiber.Ctx) (mcpserver.AuthInfo, bool) {
			method := httpapi.GetAuthMethod(c)
			if method == "" {
				return mcpserver.AuthInfo{}, false
			}
			return mcpserver.AuthInfo{
				Method:        method,
				UserID:        httpapi.GetUserID(c),
				TokenID:       httpapi.GetTokenID(c),
				TokenName:     httpapi.GetTokenName(c),
				Scopes:        httpapi.GetTokenScopes(c),
				ProjectScope:  httpapi.GetProjectScope(c),
				Authorization: c.Get("Authorization"),
			}, true
		}),
	)
}
