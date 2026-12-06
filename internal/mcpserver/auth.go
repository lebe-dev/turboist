package mcpserver

import (
	"context"
	"slices"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/model"
)

// Authentication methods carried by AuthInfo.
const (
	AuthMethodJWT      = "jwt"
	AuthMethodAPIToken = "api_token"
)

// AuthInfo is the caller identity of one MCP request, resolved by the HTTP
// layer and handed to the transport through the request context.
type AuthInfo struct {
	// Method is AuthMethodJWT or AuthMethodAPIToken.
	Method string
	UserID int64
	// TokenID and TokenName identify the API token. They are zero and empty
	// for JWT callers.
	TokenID   int64
	TokenName string
	// Scopes are the token scopes as stored. It is empty for JWT callers,
	// which have full access.
	Scopes []string
	// ProjectScope restricts which projects an API token can access.
	ProjectScope model.ProjectScope
	// Authorization is the raw Authorization header, forwarded to the API
	// request the tool dispatches.
	Authorization string
}

// FullAccess reports whether the caller has unrestricted access to every tool
// and project: a JWT session or an unrestricted API token holding the wildcard scope.
func (a AuthInfo) FullAccess() bool {
	return a.Method == AuthMethodJWT || (slices.Contains(a.Scopes, auth.ScopeWildcard) && !a.ProjectScope.IsRestricted())
}

// HasScope reports whether the caller holds the required scope.
func (a AuthInfo) HasScope(scope string) bool {
	return a.Method == AuthMethodJWT || auth.HasScope(a.Scopes, scope)
}

type authContextKey struct{}

// WithAuth attaches the caller identity to ctx.
func WithAuth(ctx context.Context, info AuthInfo) context.Context {
	return context.WithValue(ctx, authContextKey{}, info)
}

// AuthFromContext returns the caller identity stored by WithAuth.
func AuthFromContext(ctx context.Context) (AuthInfo, bool) {
	if ctx == nil {
		return AuthInfo{}, false
	}
	info, ok := ctx.Value(authContextKey{}).(AuthInfo)
	return info, ok
}
