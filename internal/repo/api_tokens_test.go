package repo

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/lebe-dev/turboist/internal/model"
)

func TestAPITokenRepo_CRUD(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	scopes := []string{"tasks:read", "tasks:write", "projects:read"}
	created, err := r.Create(ctx, 1, "n8n", "hash-1", scopes)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == 0 || created.UserID != 1 || created.Name != "n8n" || created.TokenHash != "hash-1" {
		t.Fatalf("unexpected created token: %+v", created)
	}
	if !reflect.DeepEqual(created.Scopes, scopes) {
		t.Fatalf("scopes after create: got %v, want %v", created.Scopes, scopes)
	}
	if created.CreatedAt.IsZero() {
		t.Fatalf("created_at must be set")
	}

	got, err := r.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ID != created.ID || got.Name != "n8n" {
		t.Fatalf("get mismatch: %+v", got)
	}
	if !reflect.DeepEqual(got.Scopes, scopes) {
		t.Errorf("scopes after get: got %v, want %v", got.Scopes, scopes)
	}

	byHash, err := r.GetByTokenHash(ctx, "hash-1")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	if byHash.ID != created.ID {
		t.Fatalf("get by hash mismatch: %+v", byHash)
	}
	if !reflect.DeepEqual(byHash.Scopes, scopes) {
		t.Errorf("scopes after GetByTokenHash: got %v, want %v", byHash.Scopes, scopes)
	}

	if _, err := r.Create(ctx, 1, "other", "hash-2", []string{"*"}); err != nil {
		t.Fatalf("create second: %v", err)
	}

	list, err := r.ListByUser(ctx, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list length: got %d, want 2", len(list))
	}
	for _, tok := range list {
		if len(tok.Scopes) == 0 {
			t.Errorf("listed token %d has empty scopes", tok.ID)
		}
	}

	if err := r.Delete(ctx, created.ID, 1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := r.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestAPITokenRepo_GetByTokenHash_NotFound(t *testing.T) {
	db := setupTestDB(t)
	r := NewAPITokenRepo(db)
	if _, err := r.GetByTokenHash(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestAPITokenRepo_Create_HashConflict(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	r := NewAPITokenRepo(db)
	ctx := context.Background()
	if _, err := r.Create(ctx, 1, "a", "same-hash", []string{"*"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := r.Create(ctx, 1, "b", "same-hash", []string{"*"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestAPITokenRepo_Delete_WrongUser(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	r := NewAPITokenRepo(db)
	ctx := context.Background()
	created, err := r.Create(ctx, 1, "n8n", "h", []string{"*"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := r.Delete(ctx, created.ID, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete with wrong user must return ErrNotFound, got %v", err)
	}
}

// Existing rows inserted before the 023 migration default to scopes='["*"]',
// so reading a freshly-migrated row with the column default must yield ["*"].
func TestAPITokenRepo_BackwardCompat_DefaultWildcard(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	// Bypass the repo's Create so we exercise the column DEFAULT, which is
	// what existing rows from before the migration effectively rely on.
	ctx := context.Background()
	insertWithDefaultScopes(t, db, ctx, 1, "legacy", "legacy-hash")

	r := NewAPITokenRepo(db)
	tok, err := r.GetByTokenHash(ctx, "legacy-hash")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	want := []string{"*"}
	if !reflect.DeepEqual(tok.Scopes, want) {
		t.Errorf("legacy scopes default: got %v, want %v", tok.Scopes, want)
	}
	if tok.ProjectScope.Mode != model.ProjectScopeAll {
		t.Errorf("legacy project scope mode: got %q, want %q", tok.ProjectScope.Mode, model.ProjectScopeAll)
	}
	if tok.ProjectScope.ProjectType != nil {
		t.Errorf("legacy project scope type: got %v, want nil", tok.ProjectScope.ProjectType)
	}
	if tok.ProjectScope.ProjectIDs == nil || len(tok.ProjectScope.ProjectIDs) != 0 {
		t.Errorf("legacy project scope IDs: got %#v, want non-nil empty slice", tok.ProjectScope.ProjectIDs)
	}
	if tok.ProjectScope.IsRestricted() {
		t.Errorf("legacy token must not be restricted")
	}
}

func seedProjectsForTokenTest(t *testing.T, db *sql.DB) (*ProjectRepo, []model.Project) {
	t.Helper()
	ctx := context.Background()
	if _, err := NewUserRepo(db).Create(ctx, "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	c, err := NewContextRepo(db).Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	pr := NewProjectRepo(db, NewProjectLabelsRepo(db))
	p1, err := pr.Create(ctx, CreateProject{ContextID: c.ID, Title: "alpha", Color: "blue", Type: model.ProjectTypeGeneric})
	if err != nil {
		t.Fatalf("seed p1: %v", err)
	}
	p2, err := pr.Create(ctx, CreateProject{ContextID: c.ID, Title: "beta", Color: "green", Type: model.ProjectTypeSoftware})
	if err != nil {
		t.Fatalf("seed p2: %v", err)
	}
	p3, err := pr.Create(ctx, CreateProject{ContextID: c.ID, Title: "gamma", Color: "red", Type: model.ProjectTypeSoftware})
	if err != nil {
		t.Fatalf("seed p3: %v", err)
	}
	return pr, []model.Project{*p1, *p2, *p3}
}

func TestAPITokenRepo_ProjectScope_All(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	created, err := r.CreateWithProjectScope(ctx, 1, "all-tok", "hash-all", []string{"*"}, model.ProjectScope{
		Mode: model.ProjectScopeAll,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	check := func(label string, tok model.APIToken) {
		t.Helper()
		if tok.ProjectScope.Mode != model.ProjectScopeAll {
			t.Errorf("%s: mode = %q, want %q", label, tok.ProjectScope.Mode, model.ProjectScopeAll)
		}
		if tok.ProjectScope.ProjectType != nil {
			t.Errorf("%s: project_type = %v, want nil", label, tok.ProjectScope.ProjectType)
		}
		if tok.ProjectScope.ProjectIDs == nil || len(tok.ProjectScope.ProjectIDs) != 0 {
			t.Errorf("%s: project_ids = %#v, want non-nil empty", label, tok.ProjectScope.ProjectIDs)
		}
		if tok.ProjectScope.IsRestricted() {
			t.Errorf("%s: IsRestricted() = true, want false", label)
		}
		if !tok.ProjectScope.AllowsProject(1, model.ProjectTypeGeneric) || !tok.ProjectScope.AllowsProject(2, model.ProjectTypeSoftware) {
			t.Errorf("%s: expected AllowsProject true for all types", label)
		}
	}

	check("create", *created)
	byHash, err := r.GetByTokenHash(ctx, "hash-all")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	check("GetByTokenHash", *byHash)
	list, err := r.ListByUser(ctx, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}
	check("ListByUser", list[0])
}

func TestAPITokenRepo_ProjectScope_ProjectType(t *testing.T) {
	db := setupTestDB(t)
	if _, err := NewUserRepo(db).Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	pt := model.ProjectTypeSoftware
	created, err := r.CreateWithProjectScope(ctx, 1, "sw-tok", "hash-sw", []string{"*"}, model.ProjectScope{
		Mode:        model.ProjectScopeProjectType,
		ProjectType: &pt,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	check := func(label string, tok model.APIToken) {
		t.Helper()
		if tok.ProjectScope.Mode != model.ProjectScopeProjectType {
			t.Errorf("%s: mode = %q, want %q", label, tok.ProjectScope.Mode, model.ProjectScopeProjectType)
		}
		if tok.ProjectScope.ProjectType == nil || *tok.ProjectScope.ProjectType != model.ProjectTypeSoftware {
			t.Errorf("%s: project_type = %v, want %q", label, tok.ProjectScope.ProjectType, model.ProjectTypeSoftware)
		}
		if tok.ProjectScope.ProjectIDs == nil || len(tok.ProjectScope.ProjectIDs) != 0 {
			t.Errorf("%s: project_ids = %#v, want non-nil empty", label, tok.ProjectScope.ProjectIDs)
		}
		if !tok.ProjectScope.IsRestricted() {
			t.Errorf("%s: IsRestricted() = false, want true", label)
		}
		if !tok.ProjectScope.AllowsProject(10, model.ProjectTypeSoftware) {
			t.Errorf("%s: expected software project to be allowed", label)
		}
		if tok.ProjectScope.AllowsProject(10, model.ProjectTypeGeneric) {
			t.Errorf("%s: expected generic project to be denied", label)
		}
	}

	check("create", *created)
	byHash, err := r.GetByTokenHash(ctx, "hash-sw")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	check("GetByTokenHash", *byHash)
	list, err := r.ListByUser(ctx, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}
	check("ListByUser", list[0])
}

func TestAPITokenRepo_ProjectScope_Projects(t *testing.T) {
	db := setupTestDB(t)
	_, projects := seedProjectsForTokenTest(t, db)
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	// Pass unsorted and duplicate IDs to verify sorted, deduplicated persistence.
	created, err := r.CreateWithProjectScope(ctx, 1, "proj-tok", "hash-proj", []string{"*"}, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{projects[2].ID, projects[0].ID, projects[2].ID},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	wantIDs := []int64{projects[0].ID, projects[2].ID}
	check := func(label string, tok model.APIToken) {
		t.Helper()
		if tok.ProjectScope.Mode != model.ProjectScopeProjects {
			t.Errorf("%s: mode = %q, want %q", label, tok.ProjectScope.Mode, model.ProjectScopeProjects)
		}
		if tok.ProjectScope.ProjectType != nil {
			t.Errorf("%s: project_type = %v, want nil", label, tok.ProjectScope.ProjectType)
		}
		if !reflect.DeepEqual(tok.ProjectScope.ProjectIDs, wantIDs) {
			t.Errorf("%s: project_ids = %v, want %v", label, tok.ProjectScope.ProjectIDs, wantIDs)
		}
		if !tok.ProjectScope.IsRestricted() {
			t.Errorf("%s: IsRestricted() = false, want true", label)
		}
		if !tok.ProjectScope.AllowsProject(projects[0].ID, model.ProjectTypeGeneric) {
			t.Errorf("%s: expected project %d allowed", label, projects[0].ID)
		}
		if tok.ProjectScope.AllowsProject(projects[1].ID, model.ProjectTypeSoftware) {
			t.Errorf("%s: expected project %d denied", label, projects[1].ID)
		}
	}

	check("create", *created)
	byHash, err := r.GetByTokenHash(ctx, "hash-proj")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	check("GetByTokenHash", *byHash)
	list, err := r.ListByUser(ctx, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}
	check("ListByUser", list[0])
}

func TestAPITokenRepo_ProjectScope_DeleteProjects_FailClosed(t *testing.T) {
	db := setupTestDB(t)
	pr, projects := seedProjectsForTokenTest(t, db)
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	created, err := r.CreateWithProjectScope(ctx, 1, "proj-tok", "hash-proj", []string{"*"}, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{projects[0].ID, projects[1].ID},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Delete one referenced project; the other remains.
	if err := pr.Delete(ctx, projects[0].ID); err != nil {
		t.Fatalf("delete p0: %v", err)
	}
	afterOne, err := r.GetByTokenHash(ctx, "hash-proj")
	if err != nil {
		t.Fatalf("get after one delete: %v", err)
	}
	if !reflect.DeepEqual(afterOne.ProjectScope.ProjectIDs, []int64{projects[1].ID}) {
		t.Fatalf("after deleting p0: got %v, want [%d]", afterOne.ProjectScope.ProjectIDs, projects[1].ID)
	}

	// Delete the remaining referenced project; token must stay in projects mode with empty IDs (fail-closed).
	if err := pr.Delete(ctx, projects[1].ID); err != nil {
		t.Fatalf("delete p1: %v", err)
	}

	checkFailClosed := func(label string, tok model.APIToken) {
		t.Helper()
		if tok.ProjectScope.Mode != model.ProjectScopeProjects {
			t.Errorf("%s: mode = %q, want %q", label, tok.ProjectScope.Mode, model.ProjectScopeProjects)
		}
		if tok.ProjectScope.ProjectIDs == nil || len(tok.ProjectScope.ProjectIDs) != 0 {
			t.Errorf("%s: project_ids = %#v, want non-nil empty slice", label, tok.ProjectScope.ProjectIDs)
		}
		if !tok.ProjectScope.IsRestricted() {
			t.Errorf("%s: IsRestricted() = false, want true", label)
		}
		for _, p := range projects {
			if tok.ProjectScope.AllowsProject(p.ID, p.Type) {
				t.Errorf("%s: AllowsProject(%d) = true, want false", label, p.ID)
			}
		}
	}

	got, err := r.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	checkFailClosed("Get", *got)

	byHash, err := r.GetByTokenHash(ctx, "hash-proj")
	if err != nil {
		t.Fatalf("get by hash: %v", err)
	}
	checkFailClosed("GetByTokenHash", *byHash)

	list, err := r.ListByUser(ctx, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}
	checkFailClosed("ListByUser", list[0])
}

func TestAPITokenRepo_ProjectScope_CreateTransactionalRollback(t *testing.T) {
	db := setupTestDB(t)
	_, projects := seedProjectsForTokenTest(t, db)
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	// Reference one valid project and one non-existent project ID to trigger FK failure.
	if _, err := r.CreateWithProjectScope(ctx, 1, "bad-tok", "hash-bad", []string{"*"}, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{projects[0].ID, 99999},
	}); err == nil {
		t.Fatalf("expected error for non-existent project ID")
	}

	if _, err := r.GetByTokenHash(ctx, "hash-bad"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected token insert to roll back, got err=%v", err)
	}
}

func TestAPITokenRepo_UpdatePermissions(t *testing.T) {
	db := setupTestDB(t)
	_, projects := seedProjectsForTokenTest(t, db)
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	created, err := r.CreateWithProjectScope(ctx, 1, "mutable", "hash-mut", []string{"tasks:read"}, model.ProjectScope{
		Mode: model.ProjectScopeAll,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Update only scopes: preserves project scope, name, token_hash.
	newScopes := []string{"tasks:read", "tasks:write"}
	updated, err := r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		Scopes: &newScopes,
	})
	if err != nil {
		t.Fatalf("update scopes only: %v", err)
	}
	if updated.ID != created.ID || updated.Name != created.Name || updated.TokenHash != created.TokenHash {
		t.Fatalf("immutable fields changed: got %+v, want id=%d name=%q hash=%q", updated, created.ID, created.Name, created.TokenHash)
	}
	if !reflect.DeepEqual(updated.Scopes, newScopes) {
		t.Errorf("scopes: got %v, want %v", updated.Scopes, newScopes)
	}
	if updated.ProjectScope.Mode != model.ProjectScopeAll {
		t.Errorf("mode after scopes-only update: got %q, want all", updated.ProjectScope.Mode)
	}

	// Update only project scope to project_type: preserves scopes.
	sw := model.ProjectTypeSoftware
	updated, err = r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		ProjectScope: &model.ProjectScope{
			Mode:        model.ProjectScopeProjectType,
			ProjectType: &sw,
		},
	})
	if err != nil {
		t.Fatalf("update project_type only: %v", err)
	}
	if !reflect.DeepEqual(updated.Scopes, newScopes) {
		t.Errorf("scopes after project-only update: got %v, want %v", updated.Scopes, newScopes)
	}
	if updated.ProjectScope.Mode != model.ProjectScopeProjectType || updated.ProjectScope.ProjectType == nil || *updated.ProjectScope.ProjectType != model.ProjectTypeSoftware {
		t.Errorf("projectScope: got %+v, want project_type=software", updated.ProjectScope)
	}

	// Update both scopes and project scope to explicit projects (unsorted, duplicate).
	finalScopes := []string{"*"}
	updated, err = r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		Scopes: &finalScopes,
		ProjectScope: &model.ProjectScope{
			Mode:       model.ProjectScopeProjects,
			ProjectIDs: []int64{projects[2].ID, projects[0].ID, projects[2].ID},
		},
	})
	if err != nil {
		t.Fatalf("update to projects: %v", err)
	}
	if !reflect.DeepEqual(updated.Scopes, finalScopes) {
		t.Errorf("scopes: got %v, want %v", updated.Scopes, finalScopes)
	}
	if updated.ProjectScope.Mode != model.ProjectScopeProjects || updated.ProjectScope.ProjectType != nil {
		t.Errorf("projectScope: got %+v, want projects with nil type", updated.ProjectScope)
	}
	if wantIDs := []int64{projects[0].ID, projects[2].ID}; !reflect.DeepEqual(updated.ProjectScope.ProjectIDs, wantIDs) {
		t.Errorf("projectIDs: got %v, want %v", updated.ProjectScope.ProjectIDs, wantIDs)
	}

	// Replace project IDs with a different set.
	updated, err = r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		ProjectScope: &model.ProjectScope{
			Mode:       model.ProjectScopeProjects,
			ProjectIDs: []int64{projects[1].ID},
		},
	})
	if err != nil {
		t.Fatalf("replace projects: %v", err)
	}
	if wantIDs := []int64{projects[1].ID}; !reflect.DeepEqual(updated.ProjectScope.ProjectIDs, wantIDs) {
		t.Errorf("replaced projectIDs: got %v, want %v", updated.ProjectScope.ProjectIDs, wantIDs)
	}

	// Switch back to all: clears api_token_projects rows.
	updated, err = r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		ProjectScope: &model.ProjectScope{Mode: model.ProjectScopeAll},
	})
	if err != nil {
		t.Fatalf("update back to all: %v", err)
	}
	if updated.ProjectScope.Mode != model.ProjectScopeAll || len(updated.ProjectScope.ProjectIDs) != 0 {
		t.Errorf("back to all: got %+v", updated.ProjectScope)
	}
	var joinCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_token_projects WHERE token_id = ?`, created.ID).Scan(&joinCount); err != nil {
		t.Fatalf("count join rows: %v", err)
	}
	if joinCount != 0 {
		t.Errorf("expected 0 join rows after switching to all, got %d", joinCount)
	}
}

func TestAPITokenRepo_UpdatePermissions_NotFoundAndRollback(t *testing.T) {
	db := setupTestDB(t)
	_, projects := seedProjectsForTokenTest(t, db)
	r := NewAPITokenRepo(db)
	ctx := context.Background()

	created, err := r.CreateWithProjectScope(ctx, 1, "owned", "hash-owned", []string{"tasks:read"}, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{projects[0].ID},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	scopes := []string{"*"}
	if _, err := r.UpdatePermissions(ctx, 99999, 1, APITokenPermissionsUpdate{Scopes: &scopes}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing token: got %v, want ErrNotFound", err)
	}
	if _, err := r.UpdatePermissions(ctx, created.ID, 999, APITokenPermissionsUpdate{Scopes: &scopes}); !errors.Is(err, ErrNotFound) {
		t.Errorf("other-user token: got %v, want ErrNotFound", err)
	}

	// Trigger FK rollback by including a non-existent project ID.
	if _, err := r.UpdatePermissions(ctx, created.ID, 1, APITokenPermissionsUpdate{
		Scopes: &scopes,
		ProjectScope: &model.ProjectScope{
			Mode:       model.ProjectScopeProjects,
			ProjectIDs: []int64{projects[1].ID, 99999},
		},
	}); err == nil {
		t.Fatalf("expected error for non-existent project ID")
	}

	// Verify original scopes and project IDs were preserved after rollback.
	after, err := r.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("get after rollback: %v", err)
	}
	if !reflect.DeepEqual(after.Scopes, []string{"tasks:read"}) {
		t.Errorf("scopes after rollback: got %v, want [tasks:read]", after.Scopes)
	}
	if !reflect.DeepEqual(after.ProjectScope.ProjectIDs, []int64{projects[0].ID}) {
		t.Errorf("projectIDs after rollback: got %v, want [%d]", after.ProjectScope.ProjectIDs, projects[0].ID)
	}
}

func insertWithDefaultScopes(t *testing.T, db *sql.DB, ctx context.Context, userID int64, name, hash string) {
	t.Helper()
	_, err := db.ExecContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		userID, name, hash, "2024-01-01T00:00:00.000Z")
	if err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
}
