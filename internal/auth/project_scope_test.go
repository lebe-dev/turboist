package auth

import (
	"context"
	"slices"
	"testing"

	"github.com/lebe-dev/turboist/internal/model"
)

func ptrProjectType(t model.ProjectType) *model.ProjectType {
	return &t
}

func TestValidateProjectScope_ValidAll(t *testing.T) {
	cases := []struct {
		name        string
		mode        model.ProjectScopeMode
		projectType *model.ProjectType
		projectIDs  []int64
	}{
		{name: "empty mode defaults to all", mode: ""},
		{name: "explicit all", mode: model.ProjectScopeAll},
		{name: "all with empty project type pointer", mode: model.ProjectScopeAll, projectType: ptrProjectType("")},
		{name: "all with empty project ids slice", mode: model.ProjectScopeAll, projectIDs: []int64{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateProjectScope(tc.mode, tc.projectType, tc.projectIDs)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Mode != model.ProjectScopeAll {
				t.Errorf("mode: got %q, want %q", got.Mode, model.ProjectScopeAll)
			}
			if got.ProjectType != nil {
				t.Errorf("project type: got %v, want nil", *got.ProjectType)
			}
			if got.ProjectIDs == nil || len(got.ProjectIDs) != 0 {
				t.Errorf("project ids: got %v, want non-nil empty slice", got.ProjectIDs)
			}
		})
	}
}

func TestValidateProjectScope_ValidProjectType(t *testing.T) {
	for _, pt := range []model.ProjectType{model.ProjectTypeGeneric, model.ProjectTypeSoftware} {
		t.Run(string(pt), func(t *testing.T) {
			in := pt
			got, err := ValidateProjectScope(model.ProjectScopeProjectType, &in, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Mode != model.ProjectScopeProjectType {
				t.Errorf("mode: got %q, want %q", got.Mode, model.ProjectScopeProjectType)
			}
			if got.ProjectType == nil || *got.ProjectType != pt {
				t.Errorf("project type: got %v, want %q", got.ProjectType, pt)
			}
			if got.ProjectIDs == nil || len(got.ProjectIDs) != 0 {
				t.Errorf("project ids: got %v, want non-nil empty slice", got.ProjectIDs)
			}

			// Mutating caller pointer must not affect returned scope.
			in = model.ProjectType("mutated")
			if *got.ProjectType != pt {
				t.Errorf("returned project type mutated to %q", *got.ProjectType)
			}
		})
	}
}

func TestValidateProjectScope_ValidProjects(t *testing.T) {
	in := []int64{30, 10, 20, 10, 30}
	got, err := ValidateProjectScope(model.ProjectScopeProjects, nil, in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Mode != model.ProjectScopeProjects {
		t.Errorf("mode: got %q, want %q", got.Mode, model.ProjectScopeProjects)
	}
	if got.ProjectType != nil {
		t.Errorf("project type: got %v, want nil", *got.ProjectType)
	}
	want := []int64{10, 20, 30}
	if !slices.Equal(got.ProjectIDs, want) {
		t.Errorf("project ids: got %v, want %v", got.ProjectIDs, want)
	}
	// Caller slice must remain untouched.
	if !slices.Equal(in, []int64{30, 10, 20, 10, 30}) {
		t.Errorf("caller slice was mutated: %v", in)
	}
}

func TestValidateProjectScope_Invalid(t *testing.T) {
	cases := []struct {
		name        string
		mode        model.ProjectScopeMode
		projectType *model.ProjectType
		projectIDs  []int64
	}{
		{
			name: "unknown mode",
			mode: model.ProjectScopeMode("invalid"),
		},
		{
			name:        "all with project type",
			mode:        model.ProjectScopeAll,
			projectType: ptrProjectType(model.ProjectTypeGeneric),
		},
		{
			name:       "all with project ids",
			mode:       model.ProjectScopeAll,
			projectIDs: []int64{1},
		},
		{
			name:        "default empty mode with project type",
			mode:        "",
			projectType: ptrProjectType(model.ProjectTypeSoftware),
		},
		{
			name:       "default empty mode with project ids",
			mode:       "",
			projectIDs: []int64{1},
		},
		{
			name: "project_type with nil type",
			mode: model.ProjectScopeProjectType,
		},
		{
			name:        "project_type with empty type",
			mode:        model.ProjectScopeProjectType,
			projectType: ptrProjectType(""),
		},
		{
			name:        "project_type with invalid type",
			mode:        model.ProjectScopeProjectType,
			projectType: ptrProjectType("work"),
		},
		{
			name:        "project_type with project ids",
			mode:        model.ProjectScopeProjectType,
			projectType: ptrProjectType(model.ProjectTypeGeneric),
			projectIDs:  []int64{1},
		},
		{
			name:        "projects with project type",
			mode:        model.ProjectScopeProjects,
			projectType: ptrProjectType(model.ProjectTypeSoftware),
			projectIDs:  []int64{1},
		},
		{
			name: "projects with nil ids",
			mode: model.ProjectScopeProjects,
		},
		{
			name:       "projects with empty ids",
			mode:       model.ProjectScopeProjects,
			projectIDs: []int64{},
		},
		{
			name:       "projects with zero id",
			mode:       model.ProjectScopeProjects,
			projectIDs: []int64{1, 0},
		},
		{
			name:       "projects with negative id",
			mode:       model.ProjectScopeProjects,
			projectIDs: []int64{-5, 2},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateProjectScope(tc.mode, tc.projectType, tc.projectIDs); err == nil {
				t.Fatalf("expected error, got nil")
			}
		})
	}
}

func TestProjectScopeContext(t *testing.T) {
	if _, ok := ProjectScopeFromContext(nil); ok { //nolint:staticcheck // testing nil context handling
		t.Error("expected false for nil context")
	}
	if _, ok := ProjectScopeFromContext(context.Background()); ok {
		t.Error("expected false for empty context")
	}

	scope := model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{1, 2, 3},
	}
	ctx := WithProjectScope(context.Background(), scope)
	got, ok := ProjectScopeFromContext(ctx)
	if !ok {
		t.Fatal("expected true for context with project scope")
	}
	if got.Mode != scope.Mode || !slices.Equal(got.ProjectIDs, scope.ProjectIDs) {
		t.Errorf("got %+v, want %+v", got, scope)
	}
}
