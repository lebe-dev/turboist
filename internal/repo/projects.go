package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
)

type ProjectRepo struct {
	db     *sql.DB
	labels *ProjectLabelsRepo
}

func NewProjectRepo(db *sql.DB, labels *ProjectLabelsRepo) *ProjectRepo {
	return &ProjectRepo{db: db, labels: labels}
}

func scanProject(row interface{ Scan(...any) error }) (*model.Project, error) {
	var p model.Project
	var pinned, priv, lockExempt, weekLockExempt int
	var pinnedAt, workLockedUntil, troikiCategory sql.NullString
	var createdAt, updatedAt string
	if err := row.Scan(&p.ID, &p.ContextID, &p.Title, &p.Description, &p.Color, &p.Status, &p.Type, &pinned, &pinnedAt, &priv, &lockExempt, &weekLockExempt, &workLockedUntil, &troikiCategory, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	p.IsPinned = pinned == 1
	p.IsPrivate = priv == 1
	p.TodayLockExempt = lockExempt == 1
	p.WeekLockExempt = weekLockExempt == 1
	if pinnedAt.Valid {
		t, err := model.ParseUTC(pinnedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse pinned_at: %w", err)
		}
		p.PinnedAt = &t
	}
	if workLockedUntil.Valid {
		t, err := model.ParseUTC(workLockedUntil.String)
		if err != nil {
			return nil, fmt.Errorf("parse work_locked_until: %w", err)
		}
		p.WorkLockedUntil = &t
	}
	if troikiCategory.Valid {
		c := model.TroikiCategory(troikiCategory.String)
		p.TroikiCategory = &c
	}
	t, err := model.ParseUTC(createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	p.CreatedAt = t
	t, err = model.ParseUTC(updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	p.UpdatedAt = t
	return &p, nil
}

const projectColumns = `id, context_id, title, description, color, status, project_type, is_pinned, pinned_at, is_private, today_lock_exempt, week_lock_exempt, work_locked_until, troiki_category, created_at, updated_at`

type CreateProject struct {
	ContextID   int64
	Title       string
	Description string
	Color       string
	Type        model.ProjectType
}

func (r *ProjectRepo) Create(ctx context.Context, in CreateProject) (*model.Project, error) {
	const op = "repo.projects.Create"
	logQuery(ctx, op, in.ContextID, string(in.Type))
	now := model.FormatUTC(time.Now())
	pt := in.Type
	if pt == "" {
		pt = model.ProjectTypeGeneric
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO projects (context_id, title, description, color, status, project_type, is_pinned, pinned_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'open', ?, 0, NULL, ?, ?)`,
		in.ContextID, in.Title, in.Description, in.Color, string(pt), now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, logErr(ctx, op, ErrConflict)
		}
		return nil, logErr(ctx, op, fmt.Errorf("insert project: %w", err))
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	return r.Get(ctx, id)
}

func (r *ProjectRepo) Get(ctx context.Context, id int64) (*model.Project, error) {
	const op = "repo.projects.Get"
	logQuery(ctx, op, id)
	row := r.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE id = ?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if r.labels != nil {
		hydrated, err := r.labels.LabelsByProjectIDs(ctx, []int64{p.ID})
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		p.Labels = hydrated[p.ID]
	}
	return p, nil
}

type ProjectListFilter struct {
	ContextID *int64
	Status    *model.ProjectStatus
}

func (r *ProjectRepo) List(ctx context.Context, filter ProjectListFilter, page Page) ([]model.Project, int, error) {
	const op = "repo.projects.List"
	logQuery(ctx, op, filter, page)
	page = page.Normalize()
	conds := []string{}
	args := []any{}
	if filter.ContextID != nil {
		conds = append(conds, "context_id = ?")
		args = append(args, *filter.ContextID)
	}
	if filter.Status != nil {
		conds = append(conds, "status = ?")
		args = append(args, string(*filter.Status))
	}
	if scopeCond, scopeArgs := projectScopeCond(ctx, ""); scopeCond != "" {
		conds = append(conds, scopeCond)
		args = append(args, scopeArgs...)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`+where, args...).Scan(&total); err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("count projects: %w", err))
	}

	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, page.Limit, page.Offset)
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects`+where+
			` ORDER BY is_pinned DESC, pinned_at DESC, created_at DESC LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("list projects: %w", err))
	}
	defer logging.LogClose(ctx, op+".rows", rows)

	out := make([]model.Project, 0)
	ids := make([]int64, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		out = append(out, *p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, logErr(ctx, op, err)
	}
	if r.labels != nil && len(ids) > 0 {
		hydrated, err := r.labels.LabelsByProjectIDs(ctx, ids)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		for i := range out {
			out[i].Labels = hydrated[out[i].ID]
		}
	}
	return out, total, nil
}

type ProjectUpdate struct {
	Title           *string
	Description     *string
	Color           *string
	ContextID       *int64
	IsPrivate       *bool
	TodayLockExempt *bool
	WeekLockExempt  *bool
	Type            *model.ProjectType

	TroikiCategory      *model.TroikiCategory
	TroikiCategoryClear bool
}

func (r *ProjectRepo) Update(ctx context.Context, id int64, u ProjectUpdate) (*model.Project, error) {
	const op = "repo.projects.Update"
	logQuery(ctx, op, id)
	sets := make([]string, 0, 4)
	args := make([]any, 0, 5)
	if u.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *u.Title)
	}
	if u.Description != nil {
		sets = append(sets, "description = ?")
		args = append(args, *u.Description)
	}
	if u.Color != nil {
		sets = append(sets, "color = ?")
		args = append(args, *u.Color)
	}
	if u.ContextID != nil {
		sets = append(sets, "context_id = ?")
		args = append(args, *u.ContextID)
	}
	if u.IsPrivate != nil {
		sets = append(sets, "is_private = ?")
		pv := 0
		if *u.IsPrivate {
			pv = 1
		}
		args = append(args, pv)
	}
	if u.TodayLockExempt != nil {
		sets = append(sets, "today_lock_exempt = ?")
		args = append(args, boolInt(*u.TodayLockExempt))
	}
	if u.WeekLockExempt != nil {
		sets = append(sets, "week_lock_exempt = ?")
		args = append(args, boolInt(*u.WeekLockExempt))
	}
	if u.Type != nil {
		sets = append(sets, "project_type = ?")
		args = append(args, string(*u.Type))
	}
	if u.TroikiCategoryClear {
		sets = append(sets, "troiki_category = NULL")
	} else if u.TroikiCategory != nil {
		sets = append(sets, "troiki_category = ?")
		args = append(args, string(*u.TroikiCategory))
	}
	if len(sets) == 0 {
		return r.Get(ctx, id)
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, model.FormatUTC(time.Now()))
	args = append(args, id)

	res, err := r.db.ExecContext(ctx, `UPDATE projects SET `+joinSets(sets)+` WHERE id = ?`, args...)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("update project: %w", err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if n == 0 {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	return r.Get(ctx, id)
}

// UpdateStatus changes the project status. Transitioning out of 'open' also
// clears troiki_category — a non-open project no longer occupies a Troiki slot,
// and reopening it must require an explicit re-assignment so capacity is
// re-checked against the current state of the slot. Archiving additionally
// unpins the project — an archived project must not linger at the top of
// pinned lists.
func (r *ProjectRepo) UpdateStatus(ctx context.Context, id int64, status model.ProjectStatus) error {
	const op = "repo.projects.UpdateStatus"
	logQuery(ctx, op, id, status)
	now := model.FormatUTC(time.Now())
	var res sql.Result
	var err error
	switch status {
	case model.ProjectStatusOpen:
		res, err = r.db.ExecContext(ctx,
			`UPDATE projects SET status = ?, updated_at = ? WHERE id = ?`,
			string(status), now, id)
	case model.ProjectStatusArchived:
		res, err = r.db.ExecContext(ctx,
			`UPDATE projects SET status = ?, troiki_category = NULL, is_pinned = 0, pinned_at = NULL, updated_at = ? WHERE id = ?`,
			string(status), now, id)
	default:
		res, err = r.db.ExecContext(ctx,
			`UPDATE projects SET status = ?, troiki_category = NULL, updated_at = ? WHERE id = ?`,
			string(status), now, id)
	}
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("update project status: %w", err))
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

func (r *ProjectRepo) SetPinned(ctx context.Context, id int64, pinned bool) error {
	const op = "repo.projects.SetPinned"
	logQuery(ctx, op, id, pinned)
	now := model.FormatUTC(time.Now())
	var res sql.Result
	var err error
	if pinned {
		res, err = r.db.ExecContext(ctx,
			`UPDATE projects SET is_pinned = 1, pinned_at = ?, updated_at = ? WHERE id = ?`, now, now, id)
	} else {
		res, err = r.db.ExecContext(ctx,
			`UPDATE projects SET is_pinned = 0, pinned_at = NULL, updated_at = ? WHERE id = ?`, now, id)
	}
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("set pinned: %w", err))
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

// ClearAllTroikiCategories unassigns every project from its Troiki category in
// a single UPDATE. Used by Troiki Reset.
func (r *ProjectRepo) ClearAllTroikiCategories(ctx context.Context) error {
	const op = "repo.projects.ClearAllTroikiCategories"
	logQuery(ctx, op)
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`UPDATE projects SET troiki_category = NULL, updated_at = ? WHERE troiki_category IS NOT NULL`,
		now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("clear all troiki categories: %w", err))
	}
	return nil
}

func (r *ProjectRepo) LockWorkUntil(ctx context.Context, id int64, until time.Time) (*model.Project, error) {
	const op = "repo.projects.LockWorkUntil"
	logQuery(ctx, op, id, until)
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`UPDATE projects SET work_locked_until = ?, updated_at = ? WHERE id = ?`,
		model.FormatUTC(until), now, id)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("lock project work until: %w", err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if n == 0 {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	return r.Get(ctx, id)
}

func (r *ProjectRepo) Delete(ctx context.Context, id int64) error {
	const op = "repo.projects.Delete"
	logQuery(ctx, op, id)
	res, err := r.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("delete project: %w", err))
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

func (r *ProjectRepo) SetLabels(ctx context.Context, projectID int64, labelIDs []int64) error {
	if r.labels == nil {
		return nil
	}
	return r.labels.SetForProject(ctx, projectID, labelIDs)
}

// SetTroikiCategoryIfRoom atomically assigns the troiki_category to the project
// iff the project is open and the count of currently-open projects in that
// category is below `capacity`. Returns:
//   - (true, nil)   when the assignment succeeded
//   - (false, nil)  when the slot is full or the project is no longer open
//   - (false, ErrNotFound) when the project id does not exist
func (r *ProjectRepo) SetTroikiCategoryIfRoom(ctx context.Context, id int64, cat model.TroikiCategory, capacity int) (bool, error) {
	const op = "repo.projects.SetTroikiCategoryIfRoom"
	logQuery(ctx, op, id, cat, capacity)
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`UPDATE projects
		 SET troiki_category = ?, updated_at = ?
		 WHERE id = ?
		   AND status = 'open'
		   AND (SELECT COUNT(*) FROM projects WHERE troiki_category = ? AND status = 'open') < ?`,
		string(cat), now, id, string(cat), capacity)
	if err != nil {
		return false, logErr(ctx, op, fmt.Errorf("set project troiki category: %w", err))
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, logErr(ctx, op, err)
	}
	if n > 0 {
		return true, nil
	}
	var exists int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, logErr(ctx, op, ErrNotFound)
		}
		return false, logErr(ctx, op, fmt.Errorf("set project troiki category: %w", err))
	}
	return false, nil
}

// ListByTroikiCategory returns all open projects for the given Troiki category
// along with their total count. Slot counts and the rendered list must agree,
// so this listing is intentionally not paginated.
func (r *ProjectRepo) ListByTroikiCategory(ctx context.Context, cat model.TroikiCategory) ([]model.Project, int, error) {
	const op = "repo.projects.ListByTroikiCategory"
	logQuery(ctx, op, cat)
	where := "troiki_category = ? AND status = 'open'"
	args := []any{string(cat)}
	if scopeCond, scopeArgs := projectScopeCond(ctx, ""); scopeCond != "" {
		where += " AND " + scopeCond
		args = append(args, scopeArgs...)
	}

	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM projects WHERE `+where,
		args...).Scan(&total); err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("count troiki projects: %w", err))
	}

	rows, err := r.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects
		 WHERE `+where+`
		 ORDER BY is_pinned DESC, pinned_at DESC, created_at DESC`,
		args...)
	if err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("list troiki projects: %w", err))
	}
	defer logging.LogClose(ctx, op+".rows", rows)

	out := make([]model.Project, 0, total)
	ids := make([]int64, 0, total)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		out = append(out, *p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, logErr(ctx, op, err)
	}
	if r.labels != nil && len(ids) > 0 {
		hydrated, err := r.labels.LabelsByProjectIDs(ctx, ids)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		for i := range out {
			out[i].Labels = hydrated[out[i].ID]
		}
	}
	return out, total, nil
}

func (r *ProjectRepo) CountOpenByTroikiCategory(ctx context.Context, cat model.TroikiCategory) (int, error) {
	const op = "repo.projects.CountOpenByTroikiCategory"
	logQuery(ctx, op, cat)
	where := "troiki_category = ? AND status = 'open'"
	args := []any{string(cat)}
	if scopeCond, scopeArgs := projectScopeCond(ctx, ""); scopeCond != "" {
		where += " AND " + scopeCond
		args = append(args, scopeArgs...)
	}
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM projects WHERE `+where,
		args...).Scan(&n); err != nil {
		return 0, logErr(ctx, op, err)
	}
	return n, nil
}

func (r *ProjectRepo) ListByLabel(ctx context.Context, labelID int64, page Page) ([]model.Project, int, error) {
	const op = "repo.projects.ListByLabel"
	logQuery(ctx, op, labelID, page)
	page = page.Normalize()
	where := "pl.label_id = ?"
	args := []any{labelID}
	if scopeCond, scopeArgs := projectScopeCond(ctx, "p"); scopeCond != "" {
		where += " AND " + scopeCond
		args = append(args, scopeArgs...)
	}
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM projects p
		 JOIN project_labels pl ON pl.project_id = p.id
		 WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("count projects by label: %w", err))
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, page.Limit, page.Offset)
	rows, err := r.db.QueryContext(ctx,
		`SELECT p.id, p.context_id, p.title, p.description, p.color, p.status, p.project_type,
		        p.is_pinned, p.pinned_at, p.is_private, p.today_lock_exempt, p.week_lock_exempt, p.work_locked_until, p.troiki_category, p.created_at, p.updated_at
		 FROM projects p
		 JOIN project_labels pl ON pl.project_id = p.id
		 WHERE `+where+`
		 ORDER BY p.is_pinned DESC, p.pinned_at DESC, p.created_at DESC
		 LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return nil, 0, logErr(ctx, op, fmt.Errorf("list projects by label: %w", err))
	}
	defer logging.LogClose(ctx, op+".rows", rows)
	out := make([]model.Project, 0)
	ids := make([]int64, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		out = append(out, *p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, logErr(ctx, op, err)
	}
	if r.labels != nil && len(ids) > 0 {
		hydrated, err := r.labels.LabelsByProjectIDs(ctx, ids)
		if err != nil {
			return nil, 0, logErr(ctx, op, err)
		}
		for i := range out {
			out[i].Labels = hydrated[out[i].ID]
		}
	}
	return out, total, nil
}
