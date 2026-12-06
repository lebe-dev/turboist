package model

import "context"

type projectScopeContextKey struct{}

// WithProjectScope attaches a token project scope to ctx.
func WithProjectScope(ctx context.Context, scope ProjectScope) context.Context {
	return context.WithValue(ctx, projectScopeContextKey{}, scope)
}

// ProjectScopeFromContext returns the project scope stored by WithProjectScope.
func ProjectScopeFromContext(ctx context.Context) (ProjectScope, bool) {
	if ctx == nil {
		return ProjectScope{}, false
	}
	scope, ok := ctx.Value(projectScopeContextKey{}).(ProjectScope)
	return scope, ok
}
