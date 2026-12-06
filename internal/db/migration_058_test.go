package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func openAt057WithUserAndToken(t *testing.T) *sql.DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "m058.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	migrateTo(t, d, 57)

	const ts = "2024-01-01T00:00:00.000Z"
	if _, err := d.Exec(
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (1, 'admin', 'h', ?, ?)`,
		ts, ts,
	); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := d.Exec(
		`INSERT INTO api_tokens (id, user_id, name, token_hash, created_at) VALUES (1, 1, 'legacy', 'hash1', ?)`,
		ts,
	); err != nil {
		t.Fatalf("seed api_token: %v", err)
	}
	return d
}

func TestMigration058_PreservesAllModeAndConstraintsAndCascade(t *testing.T) {
	d := openAt057WithUserAndToken(t)
	migrateTo(t, d, 58)

	var mode string
	var scopeType sql.NullString
	if err := d.QueryRow(`SELECT project_scope_mode, project_scope_type FROM api_tokens WHERE id = 1`).Scan(&mode, &scopeType); err != nil {
		t.Fatalf("query existing token: %v", err)
	}
	if mode != "all" {
		t.Errorf("existing token project_scope_mode: got %q, want %q", mode, "all")
	}
	if scopeType.Valid {
		t.Errorf("existing token project_scope_type: got %q, want NULL", scopeType.String)
	}

	const ts = "2024-01-01T00:00:00.000Z"
	if _, err := d.Exec(
		`INSERT INTO api_tokens (user_id, name, token_hash, created_at, project_scope_mode) VALUES (1, 'bad', 'h2', ?, 'invalid')`,
		ts,
	); err == nil {
		t.Errorf("expected CHECK constraint to reject invalid project_scope_mode")
	}
	if _, err := d.Exec(
		`INSERT INTO api_tokens (user_id, name, token_hash, created_at, project_scope_mode, project_scope_type) VALUES (1, 'bad2', 'h3', ?, 'project_type', 'invalid')`,
		ts,
	); err == nil {
		t.Errorf("expected CHECK constraint to reject invalid project_scope_type")
	}

	if _, err := d.Exec(
		`INSERT INTO api_tokens (id, user_id, name, token_hash, created_at, project_scope_mode, project_scope_type) VALUES (2, 1, 'scoped-type', 'h4', ?, 'project_type', 'software')`,
		ts,
	); err != nil {
		t.Fatalf("insert project_type token: %v", err)
	}
	if _, err := d.Exec(
		`INSERT INTO api_tokens (id, user_id, name, token_hash, created_at, project_scope_mode) VALUES (3, 1, 'scoped-projects', 'h5', ?, 'projects')`,
		ts,
	); err != nil {
		t.Fatalf("insert projects token: %v", err)
	}

	if _, err := d.Exec(
		`INSERT INTO contexts (id, name, color, created_at, updated_at) VALUES (1, 'work', 'blue', ?, ?)`,
		ts, ts,
	); err != nil {
		t.Fatalf("insert context: %v", err)
	}
	if _, err := d.Exec(
		`INSERT INTO projects (id, context_id, title, description, color, status, is_pinned, created_at, updated_at)
		 VALUES (10, 1, 'p1', '', 'blue', 'open', 0, ?, ?), (11, 1, 'p2', '', 'blue', 'open', 0, ?, ?)`,
		ts, ts, ts, ts,
	); err != nil {
		t.Fatalf("insert projects: %v", err)
	}
	if _, err := d.Exec(`INSERT INTO api_token_projects (token_id, project_id) VALUES (3, 10), (3, 11)`); err != nil {
		t.Fatalf("insert api_token_projects: %v", err)
	}

	// Deleting project 10 cascades to api_token_projects.
	if _, err := d.Exec(`DELETE FROM projects WHERE id = 10`); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	var count int
	if err := d.QueryRow(`SELECT COUNT(*) FROM api_token_projects WHERE token_id = 3`).Scan(&count); err != nil {
		t.Fatalf("count api_token_projects: %v", err)
	}
	if count != 1 {
		t.Errorf("after project delete: got %d rows, want 1", count)
	}

	// Deleting token 3 cascades to api_token_projects.
	if _, err := d.Exec(`DELETE FROM api_tokens WHERE id = 3`); err != nil {
		t.Fatalf("delete token: %v", err)
	}
	if err := d.QueryRow(`SELECT COUNT(*) FROM api_token_projects WHERE token_id = 3`).Scan(&count); err != nil {
		t.Fatalf("count api_token_projects after token delete: %v", err)
	}
	if count != 0 {
		t.Errorf("after token delete: got %d rows, want 0", count)
	}

	var idx int
	if err := d.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_api_token_projects_project_id'`).Scan(&idx); err != nil {
		t.Fatalf("query index: %v", err)
	}
	if idx != 1 {
		t.Errorf("idx_api_token_projects_project_id: got %d, want 1", idx)
	}
}

func TestMigration058_UpAndDown(t *testing.T) {
	d := openAt057WithUserAndToken(t)
	migrateTo(t, d, 58)
	migrateTo(t, d, 57)

	var colCount int
	if err := d.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('api_tokens') WHERE name IN ('project_scope_mode', 'project_scope_type')`,
	).Scan(&colCount); err != nil {
		t.Fatalf("probe columns: %v", err)
	}
	if colCount != 0 {
		t.Errorf("after down: got %d scope columns, want 0", colCount)
	}

	var tblCount int
	if err := d.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='api_token_projects'`,
	).Scan(&tblCount); err != nil {
		t.Fatalf("probe table: %v", err)
	}
	if tblCount != 0 {
		t.Errorf("after down: api_token_projects still exists")
	}
}
