package repo

import (
	"context"
	"strings"

	"github.com/lebe-dev/turboist/internal/model"
)

func tablePrefix(alias string) string {
	if alias == "" {
		return ""
	}
	return alias + "."
}

func inInt64Placeholders(ids []int64) (string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	return "(" + strings.Join(placeholders, ",") + ")", args
}

// projectScopeCond returns a SQL predicate (without leading AND/WHERE) and
// bound arguments restricting rows from the projects table according to the
// project scope in ctx. Returns "", nil when scope is absent or unrestricted.
func projectScopeCond(ctx context.Context, alias string) (string, []any) {
	scope, ok := model.ProjectScopeFromContext(ctx)
	if !ok || !scope.IsRestricted() {
		return "", nil
	}
	prefix := tablePrefix(alias)
	switch scope.Mode {
	case model.ProjectScopeProjectType:
		if scope.ProjectType == nil || !scope.ProjectType.IsValid() {
			return "1 = 0", nil
		}
		return prefix + "project_type = ?", []any{string(*scope.ProjectType)}
	case model.ProjectScopeProjects:
		if len(scope.ProjectIDs) == 0 {
			return "1 = 0", nil
		}
		inClause, args := inInt64Placeholders(scope.ProjectIDs)
		return prefix + "id IN " + inClause, args
	default:
		return "1 = 0", nil
	}
}

// taskProjectScopeCond returns a SQL predicate (without leading AND/WHERE) and
// bound arguments restricting rows with a nullable project_id column according
// to the project scope in ctx. Returns "", nil when scope is absent or
// unrestricted.
func taskProjectScopeCond(ctx context.Context, alias string) (string, []any) {
	scope, ok := model.ProjectScopeFromContext(ctx)
	if !ok || !scope.IsRestricted() {
		return "", nil
	}
	prefix := tablePrefix(alias)
	switch scope.Mode {
	case model.ProjectScopeProjectType:
		if scope.ProjectType == nil || !scope.ProjectType.IsValid() {
			return "1 = 0", nil
		}
		return prefix + "project_id IS NOT NULL AND " + prefix + "project_id IN (SELECT id FROM projects WHERE project_type = ?)",
			[]any{string(*scope.ProjectType)}
	case model.ProjectScopeProjects:
		if len(scope.ProjectIDs) == 0 {
			return "1 = 0", nil
		}
		inClause, args := inInt64Placeholders(scope.ProjectIDs)
		return prefix + "project_id IS NOT NULL AND " + prefix + "project_id IN " + inClause, args
	default:
		return "1 = 0", nil
	}
}
