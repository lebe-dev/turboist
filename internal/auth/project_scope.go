package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/lebe-dev/turboist/internal/model"
)

// ValidateProjectScope validates and normalizes an API token project scope.
// An empty mode defaults to model.ProjectScopeAll.
func ValidateProjectScope(
	mode model.ProjectScopeMode,
	projectType *model.ProjectType,
	projectIDs []int64,
) (model.ProjectScope, error) {
	if mode == "" {
		mode = model.ProjectScopeAll
	}

	switch mode {
	case model.ProjectScopeAll:
		if projectType != nil && *projectType != "" {
			return model.ProjectScope{}, errors.New("project_type must be empty when project_scope_mode is 'all'")
		}
		if len(projectIDs) > 0 {
			return model.ProjectScope{}, errors.New("project_ids must be empty when project_scope_mode is 'all'")
		}
		return model.ProjectScope{
			Mode:       model.ProjectScopeAll,
			ProjectIDs: []int64{},
		}, nil

	case model.ProjectScopeProjectType:
		if projectType == nil || !projectType.IsValid() {
			return model.ProjectScope{}, errors.New("project_type must be 'generic' or 'software' when project_scope_mode is 'project_type'")
		}
		if len(projectIDs) > 0 {
			return model.ProjectScope{}, errors.New("project_ids must be empty when project_scope_mode is 'project_type'")
		}
		pt := *projectType
		return model.ProjectScope{
			Mode:        model.ProjectScopeProjectType,
			ProjectType: &pt,
			ProjectIDs:  []int64{},
		}, nil

	case model.ProjectScopeProjects:
		if projectType != nil && *projectType != "" {
			return model.ProjectScope{}, errors.New("project_type must be empty when project_scope_mode is 'projects'")
		}
		if len(projectIDs) == 0 {
			return model.ProjectScope{}, errors.New("project_ids must not be empty when project_scope_mode is 'projects'")
		}
		sorted := make([]int64, len(projectIDs))
		for i, id := range projectIDs {
			if id <= 0 {
				return model.ProjectScope{}, fmt.Errorf("project_ids must contain positive integers, got %d", id)
			}
			sorted[i] = id
		}
		slices.Sort(sorted)
		sorted = slices.Compact(sorted)
		return model.ProjectScope{
			Mode:       model.ProjectScopeProjects,
			ProjectIDs: sorted,
		}, nil

	default:
		return model.ProjectScope{}, fmt.Errorf("invalid project_scope_mode: %s", mode)
	}
}

// WithProjectScope attaches a token project scope to ctx.
func WithProjectScope(ctx context.Context, scope model.ProjectScope) context.Context {
	return model.WithProjectScope(ctx, scope)
}

// ProjectScopeFromContext returns the project scope stored by WithProjectScope.
func ProjectScopeFromContext(ctx context.Context) (model.ProjectScope, bool) {
	return model.ProjectScopeFromContext(ctx)
}
