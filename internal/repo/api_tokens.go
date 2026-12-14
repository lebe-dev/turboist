package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
)

type APITokenRepo struct {
	db *sql.DB
}

func NewAPITokenRepo(db *sql.DB) *APITokenRepo {
	return &APITokenRepo{db: db}
}

const apiTokenColumns = `id, user_id, name, token_hash, scopes, project_scope_mode, project_scope_type, created_at`

func scanAPIToken(ctx context.Context, op string, row interface{ Scan(...any) error }) (*model.APIToken, error) {
	var t model.APIToken
	var createdAt, scopesJSON, scopeMode string
	var scopeType sql.NullString
	if err := row.Scan(
		&t.ID, &t.UserID, &t.Name, &t.TokenHash, &scopesJSON,
		&scopeMode, &scopeType, &createdAt,
	); err != nil {
		return nil, err
	}
	parsed, err := model.ParseUTC(createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	t.CreatedAt = parsed
	if err := json.Unmarshal([]byte(scopesJSON), &t.Scopes); err != nil {
		slog.WarnContext(ctx, "invalid scopes JSON in api_tokens row",
			slog.String("op", op),
			slog.Int64("token_id", t.ID),
			slog.String("raw", scopesJSON),
			slog.Any("err", err),
		)
		return nil, fmt.Errorf("decode scopes: %w", err)
	}
	t.ProjectScope = model.ProjectScope{
		Mode:       model.ProjectScopeMode(scopeMode),
		ProjectIDs: []int64{},
	}
	if scopeType.Valid {
		pt := model.ProjectType(scopeType.String)
		t.ProjectScope.ProjectType = &pt
	}
	return &t, nil
}

func (r *APITokenRepo) loadProjectIDs(ctx context.Context, op string, tokenID int64) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT project_id FROM api_token_projects WHERE token_id = ? ORDER BY project_id ASC`, tokenID)
	if err != nil {
		return nil, fmt.Errorf("load api_token_projects: %w", err)
	}
	defer logging.LogClose(ctx, op+".projects", rows)
	ids := []int64{}
	for rows.Next() {
		var pid int64
		if err := rows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("scan api_token_project: %w", err)
		}
		ids = append(ids, pid)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *APITokenRepo) loadProjectIDsBatch(ctx context.Context, op string, tokenIDs []int64) (map[int64][]int64, error) {
	if len(tokenIDs) == 0 {
		return map[int64][]int64{}, nil
	}
	placeholders := make([]string, len(tokenIDs))
	args := make([]any, len(tokenIDs))
	for i, id := range tokenIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT token_id, project_id FROM api_token_projects WHERE token_id IN (%s) ORDER BY token_id ASC, project_id ASC`,
		strings.Join(placeholders, ","),
	)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load api_token_projects batch: %w", err)
	}
	defer logging.LogClose(ctx, op+".projects", rows)
	out := make(map[int64][]int64, len(tokenIDs))
	for rows.Next() {
		var tid, pid int64
		if err := rows.Scan(&tid, &pid); err != nil {
			return nil, fmt.Errorf("scan api_token_project: %w", err)
		}
		out[tid] = append(out[tid], pid)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *APITokenRepo) Create(ctx context.Context, userID int64, name, tokenHash string, scopes []string) (*model.APIToken, error) {
	return r.create(ctx, "repo.api_tokens.Create", userID, name, tokenHash, scopes, model.ProjectScope{Mode: model.ProjectScopeAll})
}

func (r *APITokenRepo) CreateWithProjectScope(ctx context.Context, userID int64, name, tokenHash string, scopes []string, projectScope model.ProjectScope) (*model.APIToken, error) {
	return r.create(ctx, "repo.api_tokens.CreateWithProjectScope", userID, name, tokenHash, scopes, projectScope)
}

func normalizeProjectScopeColumns(ps model.ProjectScope) (model.ProjectScopeMode, sql.NullString) {
	mode := ps.Mode
	if mode == "" {
		mode = model.ProjectScopeAll
	}
	var scopeType sql.NullString
	if mode == model.ProjectScopeProjectType && ps.ProjectType != nil {
		scopeType = sql.NullString{String: string(*ps.ProjectType), Valid: true}
	}
	return mode, scopeType
}

func insertTokenProjects(ctx context.Context, tx *sql.Tx, tokenID int64, projectIDs []int64) error {
	seen := make(map[int64]struct{}, len(projectIDs))
	for _, pid := range projectIDs {
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO api_token_projects (token_id, project_id) VALUES (?, ?)`,
			tokenID, pid); err != nil {
			return fmt.Errorf("insert api_token_project: %w", err)
		}
	}
	return nil
}

func (r *APITokenRepo) create(ctx context.Context, op string, userID int64, name, tokenHash string, scopes []string, projectScope model.ProjectScope) (*model.APIToken, error) {
	logQuery(ctx, op, userID)
	scopesJSON, err := json.Marshal(scopes)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("marshal scopes: %w", err))
	}
	mode, scopeType := normalizeProjectScopeColumns(projectScope)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("begin tx: %w", err))
	}
	defer func() { _ = tx.Rollback() }()

	now := model.FormatUTC(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO api_tokens (user_id, name, token_hash, scopes, project_scope_mode, project_scope_type, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, name, tokenHash, string(scopesJSON), string(mode), scopeType, now)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, logErr(ctx, op, ErrConflict)
		}
		return nil, logErr(ctx, op, fmt.Errorf("insert api_token: %w", err))
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("last insert id: %w", err))
	}

	if mode == model.ProjectScopeProjects {
		if err := insertTokenProjects(ctx, tx, id, projectScope.ProjectIDs); err != nil {
			return nil, logErr(ctx, op, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("commit api_token: %w", err))
	}
	return r.Get(ctx, id)
}

// APITokenPermissionsUpdate describes a partial update to a token's scopes
// and/or project scope.
type APITokenPermissionsUpdate struct {
	Scopes       *[]string
	ProjectScope *model.ProjectScope
}

// UpdatePermissions transactionally updates a token's scopes and/or project scope
// for the given owner, replacing api_token_projects rows when project scope changes.
func (r *APITokenRepo) UpdatePermissions(ctx context.Context, id, userID int64, u APITokenPermissionsUpdate) (*model.APIToken, error) {
	const op = "repo.api_tokens.UpdatePermissions"
	logQuery(ctx, op, id, userID)
	if u.Scopes == nil && u.ProjectScope == nil {
		return nil, logErr(ctx, op, errors.New("no permission fields to update"))
	}

	setClauses := make([]string, 0, 3)
	args := make([]any, 0, 5)

	if u.Scopes != nil {
		scopesJSON, err := json.Marshal(*u.Scopes)
		if err != nil {
			return nil, logErr(ctx, op, fmt.Errorf("marshal scopes: %w", err))
		}
		setClauses = append(setClauses, "scopes = ?")
		args = append(args, string(scopesJSON))
	}

	var mode model.ProjectScopeMode
	if u.ProjectScope != nil {
		var scopeType sql.NullString
		mode, scopeType = normalizeProjectScopeColumns(*u.ProjectScope)
		setClauses = append(setClauses, "project_scope_mode = ?", "project_scope_type = ?")
		args = append(args, string(mode), scopeType)
	}

	args = append(args, id, userID)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("begin tx: %w", err))
	}
	defer func() { _ = tx.Rollback() }()

	query := fmt.Sprintf(`UPDATE api_tokens SET %s WHERE id = ? AND user_id = ?`, strings.Join(setClauses, ", "))
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("update api_token: %w", err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if n == 0 {
		return nil, logErr(ctx, op, ErrNotFound)
	}

	if u.ProjectScope != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM api_token_projects WHERE token_id = ?`, id); err != nil {
			return nil, logErr(ctx, op, fmt.Errorf("clear api_token_projects: %w", err))
		}
		if mode == model.ProjectScopeProjects {
			if err := insertTokenProjects(ctx, tx, id, u.ProjectScope.ProjectIDs); err != nil {
				return nil, logErr(ctx, op, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("commit api_token update: %w", err))
	}
	return r.Get(ctx, id)
}

func (r *APITokenRepo) Get(ctx context.Context, id int64) (*model.APIToken, error) {
	const op = "repo.api_tokens.Get"
	logQuery(ctx, op, id)
	row := r.db.QueryRowContext(ctx,
		`SELECT `+apiTokenColumns+` FROM api_tokens WHERE id = ?`, id)
	t, err := scanAPIToken(ctx, op, row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if t.ProjectScope.Mode == model.ProjectScopeProjects {
		ids, err := r.loadProjectIDs(ctx, op, t.ID)
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		t.ProjectScope.ProjectIDs = ids
	}
	return t, nil
}

func (r *APITokenRepo) GetByTokenHash(ctx context.Context, tokenHash string) (*model.APIToken, error) {
	const op = "repo.api_tokens.GetByTokenHash"
	logQuery(ctx, op)
	row := r.db.QueryRowContext(ctx,
		`SELECT `+apiTokenColumns+` FROM api_tokens WHERE token_hash = ?`, tokenHash)
	t, err := scanAPIToken(ctx, op, row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if t.ProjectScope.Mode == model.ProjectScopeProjects {
		ids, err := r.loadProjectIDs(ctx, op, t.ID)
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		t.ProjectScope.ProjectIDs = ids
	}
	return t, nil
}

func (r *APITokenRepo) ListByUser(ctx context.Context, userID int64) ([]model.APIToken, error) {
	const op = "repo.api_tokens.ListByUser"
	logQuery(ctx, op, userID)
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+apiTokenColumns+` FROM api_tokens
		 WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("list api_tokens: %w", err))
	}
	defer logging.LogClose(ctx, op+".rows", rows)
	out := make([]model.APIToken, 0)
	var projectTokenIDs []int64
	for rows.Next() {
		t, err := scanAPIToken(ctx, op, rows)
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		if t.ProjectScope.Mode == model.ProjectScopeProjects {
			projectTokenIDs = append(projectTokenIDs, t.ID)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, logErr(ctx, op, err)
	}
	if len(projectTokenIDs) > 0 {
		byToken, err := r.loadProjectIDsBatch(ctx, op, projectTokenIDs)
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		for i := range out {
			if ids, ok := byToken[out[i].ID]; ok {
				out[i].ProjectScope.ProjectIDs = ids
			}
		}
	}
	return out, nil
}

func (r *APITokenRepo) Delete(ctx context.Context, id, userID int64) error {
	const op = "repo.api_tokens.Delete"
	logQuery(ctx, op, id, userID)
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("delete api_token: %w", err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return logErr(ctx, op, err)
	}
	if n == 0 {
		return logErr(ctx, op, ErrNotFound)
	}
	return nil
}
