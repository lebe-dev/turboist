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

var (
	ErrInvalidPlacement = errors.New("repo: invalid task placement")
	ErrCycle            = errors.New("repo: parent cycle")
)

type TaskRepo struct {
	db        *sql.DB
	labels    *TaskLabelsRepo
	relations *TaskRelationsRepo
}

func NewTaskRepo(db *sql.DB, labels *TaskLabelsRepo, relations *TaskRelationsRepo) *TaskRepo {
	return &TaskRepo{db: db, labels: labels, relations: relations}
}

// hydrateRelationSummaries batch-loads the relation rollup for a page of tasks.
// Called from Get and from the single list funnel, so every read path reports a
// blocked task as blocked without any caller opting in.
func (r *TaskRepo) hydrateRelationSummaries(ctx context.Context, tasks []model.Task, ids []int64) error {
	if r.relations == nil || len(ids) == 0 {
		return nil
	}
	summaries, err := r.relations.SummaryByTaskIDs(ctx, ids)
	if err != nil {
		return err
	}
	for i := range tasks {
		tasks[i].RelationSummary = summaries[tasks[i].ID]
	}
	return nil
}

const taskColumns = `id, title, description, inbox_id, context_id, project_id, section_id, parent_id,
		priority, status, due_at, due_has_time, deadline_at, deadline_has_time,
		day_part, plan_state, is_pinned, pinned_at, is_private, is_complex, recurrence_rule, completed_at, postpone_count, troiki_category, source_task_id, auto_sorted_at, auto_sort_undecided_at, created_at, updated_at`

// taskOrderBy is the unified sort for all task listings (see business-rules.md).
const taskOrderBy = `is_pinned DESC,
	CASE priority
		WHEN 'high' THEN 4
		WHEN 'medium' THEN 3
		WHEN 'low' THEN 2
		WHEN 'no-priority' THEN 1
	END DESC,
	pinned_at DESC,
	created_at DESC`

func scanTask(row interface{ Scan(...any) error }) (*model.Task, error) {
	var t model.Task
	var inboxID, contextID, projectID, sectionID, parentID, sourceTaskID sql.NullInt64
	var dueAt, deadlineAt, pinnedAt, completedAt, autoSortedAt, autoSortUndecidedAt sql.NullString
	var recurrenceRule, troikiCategory sql.NullString
	var dueHasTime, deadlineHasTime, isPinned, isPrivate, isComplex int
	var createdAt, updatedAt string
	if err := row.Scan(
		&t.ID, &t.Title, &t.Description,
		&inboxID, &contextID, &projectID, &sectionID, &parentID,
		&t.Priority, &t.Status,
		&dueAt, &dueHasTime, &deadlineAt, &deadlineHasTime,
		&t.DayPart, &t.PlanState,
		&isPinned, &pinnedAt, &isPrivate, &isComplex, &recurrenceRule, &completedAt,
		&t.PostponeCount,
		&troikiCategory,
		&sourceTaskID,
		&autoSortedAt,
		&autoSortUndecidedAt,
		&createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	if autoSortedAt.Valid {
		ts, err := model.ParseUTC(autoSortedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse auto_sorted_at: %w", err)
		}
		t.AutoSortedAt = &ts
	}
	if autoSortUndecidedAt.Valid {
		ts, err := model.ParseUTC(autoSortUndecidedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse auto_sort_undecided_at: %w", err)
		}
		t.AutoSortUndecidedAt = &ts
	}
	if sourceTaskID.Valid {
		v := sourceTaskID.Int64
		t.SourceTaskID = &v
	}
	t.IsPrivate = isPrivate == 1
	t.IsComplex = isComplex == 1
	if inboxID.Valid {
		v := inboxID.Int64
		t.InboxID = &v
	}
	if contextID.Valid {
		v := contextID.Int64
		t.ContextID = &v
	}
	if projectID.Valid {
		v := projectID.Int64
		t.ProjectID = &v
	}
	if sectionID.Valid {
		v := sectionID.Int64
		t.SectionID = &v
	}
	if parentID.Valid {
		v := parentID.Int64
		t.ParentID = &v
	}
	t.DueHasTime = dueHasTime == 1
	t.DeadlineHasTime = deadlineHasTime == 1
	t.IsPinned = isPinned == 1
	if dueAt.Valid {
		ts, err := model.ParseUTC(dueAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse due_at: %w", err)
		}
		t.DueAt = &ts
	}
	if deadlineAt.Valid {
		ts, err := model.ParseUTC(deadlineAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse deadline_at: %w", err)
		}
		t.DeadlineAt = &ts
	}
	if pinnedAt.Valid {
		ts, err := model.ParseUTC(pinnedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse pinned_at: %w", err)
		}
		t.PinnedAt = &ts
	}
	if completedAt.Valid {
		ts, err := model.ParseUTC(completedAt.String)
		if err != nil {
			return nil, fmt.Errorf("parse completed_at: %w", err)
		}
		t.CompletedAt = &ts
	}
	if recurrenceRule.Valid {
		v := recurrenceRule.String
		t.RecurrenceRule = &v
	}
	if troikiCategory.Valid {
		v := model.TroikiCategory(troikiCategory.String)
		t.TroikiCategory = &v
	}
	ts, err := model.ParseUTC(createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	t.CreatedAt = ts
	ts, err = model.ParseUTC(updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	t.UpdatedAt = ts
	return &t, nil
}

// Placement carries the optional ownership pointers of a task.
type Placement struct {
	InboxID   *int64
	ContextID *int64
	ProjectID *int64
	SectionID *int64
	ParentID  *int64
}

// Validate mirrors the CHECK constraints in 001_schema.sql.
func (p Placement) Validate() error {
	inboxSet := p.InboxID != nil
	ctxSet := p.ContextID != nil
	if inboxSet == ctxSet {
		return ErrInvalidPlacement
	}
	if inboxSet && (p.ProjectID != nil || p.SectionID != nil || p.ParentID != nil) {
		return ErrInvalidPlacement
	}
	if p.SectionID != nil && p.ProjectID == nil {
		return ErrInvalidPlacement
	}
	return nil
}

type CreateTask struct {
	Placement
	Title           string
	Description     string
	Priority        model.Priority
	DueAt           *time.Time
	DueHasTime      bool
	DeadlineAt      *time.Time
	DeadlineHasTime bool
	DayPart         model.DayPart
	PlanState       model.PlanState
	RecurrenceRule  *string
	IsComplex       bool
}

func (r *TaskRepo) Create(ctx context.Context, in CreateTask) (*model.Task, error) {
	const op = "repo.tasks.Create"
	logQuery(ctx, op, in.Placement)
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if in.Priority == "" {
		in.Priority = model.PriorityNone
	}
	if in.DayPart == "" {
		in.DayPart = model.DayPartNone
	}
	if in.PlanState == "" {
		in.PlanState = model.PlanStateNone
	}
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO tasks (title, description, inbox_id, context_id, project_id, section_id, parent_id,
			priority, status, due_at, due_has_time, deadline_at, deadline_has_time,
			day_part, plan_state, is_pinned, pinned_at, is_complex, recurrence_rule, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?, ?, ?, ?, 0, NULL, ?, ?, ?, ?)`,
		in.Title, in.Description,
		nullInt(in.InboxID), nullInt(in.ContextID), nullInt(in.ProjectID), nullInt(in.SectionID), nullInt(in.ParentID),
		string(in.Priority),
		nullTime(in.DueAt), boolInt(in.DueHasTime), nullTime(in.DeadlineAt), boolInt(in.DeadlineHasTime),
		string(in.DayPart), string(in.PlanState),
		boolInt(in.IsComplex),
		nullStr(in.RecurrenceRule),
		now, now,
	)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("insert task: %w", err))
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	return r.Get(ctx, id)
}

// CreateRecurrenceCompletion inserts a completed snapshot of a recurring task
// to record an individual completion event. The snapshot copies placement and
// descriptive fields (title, description, project/section/context, parent,
// priority, day-part, labels) and is marked completed with the supplied
// timestamp; recurrence is dropped so it doesn't recurse, and pin/plan state
// are reset since the snapshot is purely a history entry.
func (r *TaskRepo) CreateRecurrenceCompletion(ctx context.Context, base *model.Task, completedAt time.Time) (*model.Task, error) {
	const op = "repo.tasks.CreateRecurrenceCompletion"
	logQuery(ctx, op, base.ID, completedAt)
	now := model.FormatUTC(time.Now())
	completedStr := model.FormatUTC(completedAt)
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO tasks (title, description, inbox_id, context_id, project_id, section_id, parent_id,
			priority, status, due_at, due_has_time, deadline_at, deadline_has_time,
			day_part, plan_state, is_pinned, pinned_at, is_private, recurrence_rule,
			completed_at, source_task_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, NULL, ?, 'completed', NULL, 0, NULL, 0, ?, 'none', 0, NULL, ?, NULL, ?, ?, ?, ?)`,
		base.Title, base.Description,
		nullInt(base.InboxID), nullInt(base.ContextID), nullInt(base.ProjectID), nullInt(base.SectionID),
		string(base.Priority),
		string(base.DayPart),
		boolInt(base.IsPrivate),
		completedStr, base.ID, now, now,
	)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("insert recurrence completion: %w", err))
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if r.labels != nil && len(base.Labels) > 0 {
		labelIDs := make([]int64, 0, len(base.Labels))
		for _, l := range base.Labels {
			labelIDs = append(labelIDs, l.ID)
		}
		if err := r.labels.SetForTask(ctx, id, labelIDs); err != nil {
			return nil, logErr(ctx, op, fmt.Errorf("copy labels for recurrence completion: %w", err))
		}
	}
	return r.Get(ctx, id)
}

// HasRecurrenceCompletionOnDay reports whether a completion snapshot pointing
// at sourceID already exists with completed_at in [dayStart, dayEnd). Used by
// the complete service to keep recurring-task completion idempotent: a second
// Complete call within the same day must not produce a second snapshot.
func (r *TaskRepo) HasRecurrenceCompletionOnDay(ctx context.Context, sourceID int64, dayStart, dayEnd time.Time) (bool, error) {
	const op = "repo.tasks.HasRecurrenceCompletionOnDay"
	logQuery(ctx, op, sourceID, dayStart, dayEnd)
	var exists int
	err := r.db.QueryRowContext(ctx,
		`SELECT 1 FROM tasks
		 WHERE source_task_id = ? AND completed_at >= ? AND completed_at < ?
		 LIMIT 1`,
		sourceID, model.FormatUTC(dayStart), model.FormatUTC(dayEnd),
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, logErr(ctx, op, err)
	}
	return true, nil
}

// ExistingIDs returns which of ids name a task that exists. Callers keep the
// batch small (a screenful of candidates), so it is one IN list.
func (r *TaskRepo) ExistingIDs(ctx context.Context, ids []int64) (map[int64]struct{}, error) {
	const op = "repo.tasks.ExistingIDs"
	logQuery(ctx, op, ids)
	out := make(map[int64]struct{}, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id FROM tasks WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, logErr(ctx, op, err)
		}
		out[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, logErr(ctx, op, err)
	}
	return out, nil
}

func (r *TaskRepo) Get(ctx context.Context, id int64) (*model.Task, error) {
	const op = "repo.tasks.Get"
	logQuery(ctx, op, id)
	row := r.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, logErr(ctx, op, ErrNotFound)
	}
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	if r.labels != nil {
		hydrated, err := r.labels.LabelsByTaskIDs(ctx, []int64{t.ID})
		if err != nil {
			return nil, logErr(ctx, op, err)
		}
		t.Labels = hydrated[t.ID]
	}
	// A one-element slice so the batch loader is the only summary code path.
	one := []model.Task{*t}
	if err := r.hydrateRelationSummaries(ctx, one, []int64{t.ID}); err != nil {
		return nil, logErr(ctx, op, err)
	}
	t.RelationSummary = one[0].RelationSummary
	return t, nil
}

// GetWithRelations is Get plus the full relation list, for the single-task detail
// path. Lists deliberately do not pay for this join — they only need the summary.
func (r *TaskRepo) GetWithRelations(ctx context.Context, id int64) (*model.Task, error) {
	const op = "repo.tasks.GetWithRelations"
	t, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.relations == nil {
		return t, nil
	}
	rels, err := r.relations.ListForTask(ctx, id)
	if err != nil {
		return nil, logErr(ctx, op, err)
	}
	t.Relations = rels
	return t, nil
}

type TaskUpdate struct {
	Title           *string
	Description     *string
	Priority        *model.Priority
	DueAt           *time.Time
	DueAtClear      bool
	DueHasTime      *bool
	DeadlineAt      *time.Time
	DeadlineAtClear bool
	DeadlineHasTime *bool
	DayPart         *model.DayPart
	PlanState       *model.PlanState
	RecurrenceRule  *string
	RecurrenceClear bool
	Status          *model.TaskStatus
	CompletedAt     *time.Time

	IsPrivate *bool
	IsComplex *bool

	TroikiCategory      *model.TroikiCategory
	TroikiCategoryClear bool

	IncPostponeCount   bool
	ResetPostponeCount bool

	AutoSortedAt      *time.Time
	AutoSortedAtClear bool

	// AutoSortUndecidedAt marks the task as one the Inbox processor could not
	// file. A changed title or description clears the mark on its own.
	AutoSortUndecidedAt *time.Time
}

func (r *TaskRepo) Update(ctx context.Context, id int64, u TaskUpdate) (*model.Task, error) {
	const op = "repo.tasks.Update"
	logQuery(ctx, op, id)
	sets := make([]string, 0, 8)
	args := make([]any, 0, 12)
	if u.AutoSortUndecidedAt != nil {
		sets = append(sets, "auto_sort_undecided_at = ?")
		args = append(args, model.FormatUTC(*u.AutoSortUndecidedAt))
	} else if u.Title != nil || u.Description != nil {
		// A reworded task deserves another look from the Inbox processor. SET
		// expressions read the row as it was, so this compares against the old text.
		cond := make([]string, 0, 2)
		if u.Title != nil {
			cond = append(cond, "title IS NOT ?")
			args = append(args, *u.Title)
		}
		if u.Description != nil {
			cond = append(cond, "description IS NOT ?")
			args = append(args, *u.Description)
		}
		sets = append(sets, "auto_sort_undecided_at = CASE WHEN "+strings.Join(cond, " OR ")+" THEN NULL ELSE auto_sort_undecided_at END")
	}
	if u.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *u.Title)
	}
	if u.Description != nil {
		sets = append(sets, "description = ?")
		args = append(args, *u.Description)
	}
	if u.Priority != nil {
		sets = append(sets, "priority = ?")
		args = append(args, string(*u.Priority))
	}
	if u.DueAtClear {
		sets = append(sets, "due_at = NULL", "due_has_time = 0")
	} else {
		if u.DueAt != nil {
			sets = append(sets, "due_at = ?")
			args = append(args, model.FormatUTC(*u.DueAt))
		}
		if u.DueHasTime != nil {
			sets = append(sets, "due_has_time = ?")
			args = append(args, boolInt(*u.DueHasTime))
		}
	}
	if u.DeadlineAtClear {
		sets = append(sets, "deadline_at = NULL", "deadline_has_time = 0")
	} else {
		if u.DeadlineAt != nil {
			sets = append(sets, "deadline_at = ?")
			args = append(args, model.FormatUTC(*u.DeadlineAt))
		}
		if u.DeadlineHasTime != nil {
			sets = append(sets, "deadline_has_time = ?")
			args = append(args, boolInt(*u.DeadlineHasTime))
		}
	}
	if u.DayPart != nil {
		sets = append(sets, "day_part = ?")
		args = append(args, string(*u.DayPart))
	}
	if u.PlanState != nil {
		sets = append(sets, "plan_state = ?")
		args = append(args, string(*u.PlanState))
	}
	if u.RecurrenceClear {
		sets = append(sets, "recurrence_rule = NULL")
	} else if u.RecurrenceRule != nil {
		sets = append(sets, "recurrence_rule = ?")
		args = append(args, *u.RecurrenceRule)
	}
	if u.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, string(*u.Status))
		if *u.Status == model.TaskStatusCompleted {
			completedAt := time.Now()
			if u.CompletedAt != nil {
				completedAt = *u.CompletedAt
			}
			sets = append(sets, "completed_at = ?")
			args = append(args, model.FormatUTC(completedAt))
		} else {
			sets = append(sets, "completed_at = NULL")
		}
	}
	if u.IncPostponeCount {
		sets = append(sets, "postpone_count = postpone_count + 1")
	}
	if u.ResetPostponeCount {
		sets = append(sets, "postpone_count = 0")
	}
	if u.IsPrivate != nil {
		sets = append(sets, "is_private = ?")
		pv := 0
		if *u.IsPrivate {
			pv = 1
		}
		args = append(args, pv)
	}
	if u.IsComplex != nil {
		sets = append(sets, "is_complex = ?")
		args = append(args, boolInt(*u.IsComplex))
	}
	if u.TroikiCategoryClear {
		sets = append(sets, "troiki_category = NULL", "troiki_capacity_granted = 0")
	} else if u.TroikiCategory != nil {
		sets = append(sets, "troiki_category = ?", "troiki_capacity_granted = 0")
		args = append(args, string(*u.TroikiCategory))
	}
	if u.AutoSortedAtClear {
		sets = append(sets, "auto_sorted_at = NULL")
	} else if u.AutoSortedAt != nil {
		sets = append(sets, "auto_sorted_at = ?")
		args = append(args, model.FormatUTC(*u.AutoSortedAt))
	}
	if len(sets) == 0 {
		return r.Get(ctx, id)
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, model.FormatUTC(time.Now()))
	args = append(args, id)

	res, err := r.db.ExecContext(ctx, `UPDATE tasks SET `+joinSets(sets)+` WHERE id = ?`, args...)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("update task: %w", err))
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

// CascadeDayPartToDescendants sets day_part to dp on every open descendant of
// parentID, at any depth. Used to keep a parent's phase-of-day grouping
// consistent with its subtasks when the parent is moved between day parts
// (see handler.Task.Patch).
func (r *TaskRepo) CascadeDayPartToDescendants(ctx context.Context, parentID int64, dp model.DayPart) error {
	const op = "repo.tasks.CascadeDayPartToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET day_part = ?, updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open'`,
		parentID, string(dp), now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade day part: %w", err))
	}
	return nil
}

// CascadeDueAtToDescendants sets the due date and its time flag on every open
// descendant of parentID, at any depth. Moving a parent to another day moves the
// work underneath it too, so the subtree does not keep showing up on the day the
// parent left. Completed and cancelled descendants are history and keep their
// dates; inbox descendants are skipped for the same reason as in the planning
// cascades.
func (r *TaskRepo) CascadeDueAtToDescendants(ctx context.Context, parentID int64, dueAt time.Time, dueHasTime bool) error {
	const op = "repo.tasks.CascadeDueAtToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET due_at = ?, due_has_time = ?, updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open' AND inbox_id IS NULL`,
		parentID, model.FormatUTC(dueAt), boolInt(dueHasTime), now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade due date: %w", err))
	}
	return nil
}

// CascadeBacklogToDescendants parks every open descendant of parentID in the
// backlog, at any depth, clearing the due date the same way PlanService does for
// the parent — a subtask left scheduled would keep surfacing in the day views for
// work that was explicitly postponed.
//
// Completed and cancelled descendants are left alone: they are history, not
// pending work. Inbox descendants are skipped too — the backlog lives in contexts,
// and moving them out is the parent's own placement decision (see
// PlanService.SetPlanState).
func (r *TaskRepo) CascadeBacklogToDescendants(ctx context.Context, parentID int64) error {
	const op = "repo.tasks.CascadeBacklogToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET plan_state = 'backlog', due_at = NULL, due_has_time = 0, updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open' AND inbox_id IS NULL`,
		parentID, now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade backlog: %w", err))
	}
	return nil
}

// CascadeWeekToDescendants pulls every open descendant of parentID, at any depth,
// into the current week alongside its parent. Planning a parent for the week is a
// statement about the whole piece of work, so its subtasks must not stay behind in
// the backlog and show up there as separate, context-less rows.
//
// Unlike the backlog cascade this keeps due dates: a subtask scheduled for a
// concrete day inside the week is still valid planning, whereas a parked task has
// no day at all. Completed/cancelled descendants are left alone (history), and so
// are inbox ones — the week lives in contexts, and moving them out is the parent's
// own placement decision (see PlanService.SetPlanState).
func (r *TaskRepo) CascadeWeekToDescendants(ctx context.Context, parentID int64) error {
	const op = "repo.tasks.CascadeWeekToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET plan_state = 'week', updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open' AND inbox_id IS NULL
		   AND plan_state <> 'week'`,
		parentID, now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade week: %w", err))
	}
	return nil
}

// CascadeUnparkToDescendants takes every open descendant of parentID, at any
// depth, out of the backlog when the parent leaves it for the unplanned state. A
// subtask left parked would keep showing up in the backlog as a separate row,
// detached from work that is no longer postponed. Only backlog descendants are
// touched — a subtask already in the week stays there — and due dates are left
// alone: parking cleared them already. Completed/cancelled and inbox descendants
// are skipped for the same reasons as in CascadeBacklogToDescendants.
func (r *TaskRepo) CascadeUnparkToDescendants(ctx context.Context, parentID int64) error {
	const op = "repo.tasks.CascadeUnparkToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET plan_state = 'none', updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open' AND inbox_id IS NULL
		   AND plan_state = 'backlog'`,
		parentID, now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade unpark: %w", err))
	}
	return nil
}

// CascadeUnplanWeekToDescendants takes every open descendant of parentID, at any
// depth, out of the week when the parent leaves it for the unplanned state. A
// subtask left planned would keep showing as week work after the user dropped the
// plan for the whole piece.
//
// Only week descendants are touched - one already parked in the backlog stays
// there - and due dates are kept: the parent keeps its own, and a day the user
// picked is not undone by removing the week commitment. Completed/cancelled and
// inbox descendants are skipped for the same reasons as in
// CascadeBacklogToDescendants.
func (r *TaskRepo) CascadeUnplanWeekToDescendants(ctx context.Context, parentID int64) error {
	const op = "repo.tasks.CascadeUnplanWeekToDescendants"
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`WITH RECURSIVE descendants(id) AS (
			SELECT id FROM tasks WHERE parent_id = ?
			UNION ALL
			SELECT t.id FROM tasks t JOIN descendants d ON t.parent_id = d.id
		 )
		 UPDATE tasks SET plan_state = 'none', updated_at = ?
		 WHERE id IN (SELECT id FROM descendants) AND status = 'open' AND inbox_id IS NULL
		   AND plan_state = 'week'`,
		parentID, now)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("cascade unplan week: %w", err))
	}
	return nil
}

// OpenChildIDs returns the IDs of parentID's open direct subtasks. Used by
// CompleteService to cascade completion onto subtasks — one level at a time,
// since each subtask's own completion (via CompleteService.completeAt) recurses
// into its own children.
func (r *TaskRepo) OpenChildIDs(ctx context.Context, parentID int64) ([]int64, error) {
	const op = "repo.tasks.OpenChildIDs"
	rows, err := r.db.QueryContext(ctx,
		`SELECT id FROM tasks WHERE parent_id = ? AND status = 'open'`, parentID)
	if err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("open child ids: %w", err))
	}
	defer logging.LogClose(ctx, op+".rows", rows)
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, logErr(ctx, op, fmt.Errorf("scan: %w", err))
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, logErr(ctx, op, fmt.Errorf("rows: %w", err))
	}
	return ids, nil
}

// ResetTroikiGrantedByProject clears the troiki_capacity_granted flag on every
// task of the given project. Used when the project's Troiki category changes
// (or is cleared) so a future complete in a new category grants capacity again.
func (r *TaskRepo) ResetTroikiGrantedByProject(ctx context.Context, projectID int64) error {
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`UPDATE tasks SET troiki_capacity_granted = 0, updated_at = ?
		 WHERE project_id = ? AND troiki_capacity_granted = 1`,
		now, projectID)
	if err != nil {
		return fmt.Errorf("reset troiki granted by project: %w", err)
	}
	return nil
}

// ResetAllTroikiGranted clears the troiki_capacity_granted flag on every task
// in a single UPDATE. Used by Troiki Reset.
func (r *TaskRepo) ResetAllTroikiGranted(ctx context.Context) error {
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`UPDATE tasks SET troiki_capacity_granted = 0, updated_at = ?
		 WHERE troiki_capacity_granted = 1`,
		now)
	if err != nil {
		return fmt.Errorf("reset all troiki granted: %w", err)
	}
	return nil
}

// ReopenAndPinProjectPriority transitions a task back to 'open' and, when its
// parent project carries a troiki_category, pins priority to the
// category-derived priority — all in a single statement. The atomic read of
// projects.troiki_category alongside the task UPDATE eliminates the race where
// a concurrent SetCategory commits between a service-side project read and
// the task write, leaving the reopened task with a stale priority. When the
// project has no category (or the task has no project) the existing priority
// is preserved.
//
// Returns ErrNotFound if the task id does not exist.
func (r *TaskRepo) ReopenAndPinProjectPriority(ctx context.Context, id int64) (*model.Task, error) {
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`UPDATE tasks SET
		   status = 'open',
		   completed_at = NULL,
		   priority = COALESCE(
		     (SELECT CASE p.troiki_category
		        WHEN 'important' THEN 'high'
		        WHEN 'medium' THEN 'medium'
		        WHEN 'rest' THEN 'low'
		      END
		      FROM projects p
		      WHERE p.id = tasks.project_id AND p.troiki_category IS NOT NULL),
		     priority),
		   updated_at = ?
		 WHERE id = ?`, now, id)
	if err != nil {
		return nil, fmt.Errorf("reopen task: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		var exists int
		if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, id).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("reopen task: %w", err)
		}
	}
	return r.Get(ctx, id)
}

// UpdatePriorityByProject pins every open task of the project to `priority`
// in a single UPDATE — the Troiki service uses this to enforce the
// category-derived priority across all root tasks and subtasks of a project.
func (r *TaskRepo) UpdatePriorityByProject(ctx context.Context, projectID int64, priority model.Priority) error {
	now := model.FormatUTC(time.Now())
	_, err := r.db.ExecContext(ctx,
		`UPDATE tasks SET priority = ?, updated_at = ?
		 WHERE project_id = ? AND status = 'open'`,
		string(priority), now, projectID)
	if err != nil {
		return fmt.Errorf("update priority by project: %w", err)
	}
	return nil
}

// SetTroikiCategoryIfRoom atomically assigns the troiki_category to the task
// iff the task is still a root open task and the count of currently-open tasks
// in that category is below `capacity`. On success, troiki_capacity_granted is
// reset to 0 (consistent with Update's re-categorisation semantics). Returns:
//   - (true, nil)   when the assignment succeeded
//   - (false, nil)  when the slot is full or the task is no longer root+open
//     (caller surfaces ErrTroikiSlotFull / ErrTroikiNotRootTask after re-read)
//   - (false, ErrNotFound) when the task id does not exist
//
// The atomicity matters: a separate count + update pair lets two concurrent
// requests both observe room and both write, exceeding the cap; likewise a
// concurrent Move that reparents the task between read and write would leak a
// category onto a subtask without the parent_id guard in WHERE.
func (r *TaskRepo) SetTroikiCategoryIfRoom(ctx context.Context, id int64, cat model.TroikiCategory, capacity int) (bool, error) {
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`UPDATE tasks
		 SET troiki_category = ?, troiki_capacity_granted = 0, updated_at = ?
		 WHERE id = ?
		   AND parent_id IS NULL
		   AND status = 'open'
		   AND (SELECT COUNT(*) FROM tasks WHERE troiki_category = ? AND status = 'open') < ?`,
		string(cat), now, id, string(cat), capacity)
	if err != nil {
		return false, fmt.Errorf("set troiki category: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	// Either the task is missing or one of the guards (root+open or count <
	// capacity) rejected the write. The caller is expected to re-read via Get
	// to disambiguate — slot-full vs. concurrent state change look identical
	// from here.
	var exists int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, fmt.Errorf("set troiki category: %w", err)
	}
	return false, nil
}

// ReopenIfTroikiRoom atomically transitions a non-open task back to 'open'
// iff the count of currently-open tasks in `cat` is below `capacity`. Without
// this, two concurrent uncompletes (or an uncomplete racing a SetCategory) can
// both observe room and both commit, leaving the slot over capacity.
//
// Returns:
//   - (true, nil)   when the reopen succeeded
//   - (false, nil)  when the slot is at capacity
//   - (false, ErrNotFound) when the task id does not exist
func (r *TaskRepo) ReopenIfTroikiRoom(ctx context.Context, id int64, cat model.TroikiCategory, capacity int) (bool, error) {
	now := model.FormatUTC(time.Now())
	res, err := r.db.ExecContext(ctx,
		`UPDATE tasks
		 SET status = 'open', completed_at = NULL, updated_at = ?
		 WHERE id = ?
		   AND status != 'open'
		   AND (SELECT COUNT(*) FROM tasks WHERE troiki_category = ? AND status = 'open') < ?`,
		now, id, string(cat), capacity)
	if err != nil {
		return false, fmt.Errorf("reopen if troiki room: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	var exists int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, fmt.Errorf("reopen if troiki room: %w", err)
	}
	return false, nil
}

// GrantAndBumpTroikiCapacity atomically flips the task's capacity-granted flag
// and bumps the user's capacity counter for the target category in a single
// transaction. Without this, a crash between flag flip and counter bump would
// permanently lose the grant (the flag blocks any retry).
//
// targetCol must be "troiki_medium_capacity" or "troiki_rest_capacity".
// Returns true iff the grant was performed (flag transitioned 0→1).
func (r *TaskRepo) GrantAndBumpTroikiCapacity(ctx context.Context, taskID, userID int64, targetCol string) (bool, error) {
	if targetCol != "troiki_medium_capacity" && targetCol != "troiki_rest_capacity" {
		return false, fmt.Errorf("grant+bump troiki capacity: unsupported target column %q", targetCol)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("grant+bump troiki capacity: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE tasks SET troiki_capacity_granted = 1 WHERE id = ? AND troiki_capacity_granted = 0`, taskID)
	if err != nil {
		return false, fmt.Errorf("grant+bump troiki capacity: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, tx.Commit()
	}

	now := model.FormatUTC(time.Now())
	ures, err := tx.ExecContext(ctx,
		`UPDATE users SET `+targetCol+` = `+targetCol+` + 1, updated_at = ? WHERE id = ?`, now, userID)
	if err != nil {
		return false, fmt.Errorf("grant+bump troiki capacity: %w", err)
	}
	un, err := ures.RowsAffected()
	if err != nil {
		return false, err
	}
	if un == 0 {
		return false, ErrNotFound
	}
	return true, tx.Commit()
}

func (r *TaskRepo) SetPinned(ctx context.Context, id int64, pinned bool) error {
	now := model.FormatUTC(time.Now())
	var res sql.Result
	var err error
	if pinned {
		res, err = r.db.ExecContext(ctx,
			`UPDATE tasks SET is_pinned = 1, pinned_at = ?, updated_at = ? WHERE id = ?`, now, now, id)
	} else {
		res, err = r.db.ExecContext(ctx,
			`UPDATE tasks SET is_pinned = 0, pinned_at = NULL, updated_at = ? WHERE id = ?`, now, id)
	}
	if err != nil {
		return fmt.Errorf("set pinned: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *TaskRepo) Delete(ctx context.Context, id int64) error {
	const op = "repo.tasks.Delete"
	logQuery(ctx, op, id)
	res, err := r.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return logErr(ctx, op, fmt.Errorf("delete task: %w", err))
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

// Move relocates a task only — descendants keep their current
// inbox/context/project/section and only stay linked via parent_id, so a
// moved task's subtree may end up spanning two projects. Cycles (target ∈
// subtree of taskID) are rejected with ErrCycle. Subtasks in inbox are
// rejected by Placement.Validate (parent_id forbidden alongside inbox_id).
//
// Every move clears auto_sorted_at: once a task has been relocated by hand, its
// placement is the user's decision rather than the Inbox processor's. The
// processor itself sets the marker again right after its own move. A move also
// clears auto_sort_undecided_at, so a task that comes back to the Inbox is
// looked at afresh.
func (r *TaskRepo) Move(ctx context.Context, taskID int64, target Placement) error {
	const op = "repo.tasks.Move"
	logQuery(ctx, op, taskID, target)
	if err := target.Validate(); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if target.ParentID != nil {
		if err := assertNoCycle(ctx, tx, taskID, *target.ParentID); err != nil {
			return err
		}
	}

	now := model.FormatUTC(time.Now())
	// Move the task itself: it adopts new inbox/context/project/section/parent.
	// When becoming a subtask, drop any Troiki category and reset its grant flag —
	// only root tasks may carry a category.
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET inbox_id = ?, context_id = ?, project_id = ?, section_id = ?, parent_id = ?,
			troiki_category = CASE WHEN ? IS NULL THEN troiki_category ELSE NULL END,
			troiki_capacity_granted = CASE WHEN ? IS NULL THEN troiki_capacity_granted ELSE 0 END,
			auto_sorted_at = NULL,
			auto_sort_undecided_at = NULL,
			updated_at = ?
		 WHERE id = ?`,
		nullInt(target.InboxID), nullInt(target.ContextID), nullInt(target.ProjectID), nullInt(target.SectionID),
		nullInt(target.ParentID), nullInt(target.ParentID), nullInt(target.ParentID), now, taskID,
	); err != nil {
		return fmt.Errorf("move task: %w", err)
	}

	return tx.Commit()
}

// assertNoCycle walks parent_id from candidateParent upward; if it encounters
// taskID, the move would create a cycle.
func assertNoCycle(ctx context.Context, tx *sql.Tx, taskID, candidateParent int64) error {
	cur := candidateParent
	for range 1000 {
		if cur == taskID {
			return ErrCycle
		}
		var pid sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT parent_id FROM tasks WHERE id = ?`, cur).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("walk parents: %w", err)
		}
		if !pid.Valid {
			return nil
		}
		cur = pid.Int64
	}
	return ErrCycle
}

func collectDescendants(ctx context.Context, tx *sql.Tx, root int64) ([]int64, error) {
	frontier := []int64{root}
	out := []int64{}
	for len(frontier) > 0 {
		placeholders := make([]string, len(frontier))
		args := make([]any, len(frontier))
		for i, v := range frontier {
			placeholders[i] = "?"
			args[i] = v
		}
		rows, err := tx.QueryContext(ctx,
			`SELECT id FROM tasks WHERE parent_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("collect descendants: %w", err)
		}
		next := []int64{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				logging.LogClose(ctx, "repo.tasks.collectDescendants.rows", rows)
				return nil, err
			}
			next = append(next, id)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out = append(out, next...)
		frontier = next
	}
	return out, nil
}

// --- counters (limit checks) ---

func (r *TaskRepo) CountWeek(ctx context.Context) (int, error) {
	q := `SELECT COUNT(*) FROM tasks t WHERE t.plan_state = 'week' AND t.status = 'open'` + topLevelOnly
	if scopeCond, scopeArgs := taskProjectScopeCond(ctx, "t"); scopeCond != "" {
		return r.scalarCount(ctx, q+" AND "+scopeCond, scopeArgs...)
	}
	return r.scalarCount(ctx, q)
}

func (r *TaskRepo) CountBacklog(ctx context.Context) (int, error) {
	q := `SELECT COUNT(*) FROM tasks t WHERE t.plan_state = 'backlog' AND t.status = 'open'` + topLevelOnly
	if scopeCond, scopeArgs := taskProjectScopeCond(ctx, "t"); scopeCond != "" {
		return r.scalarCount(ctx, q+" AND "+scopeCond, scopeArgs...)
	}
	return r.scalarCount(ctx, q)
}

func (r *TaskRepo) CountInbox(ctx context.Context) (int, error) {
	q := `SELECT COUNT(*) FROM tasks WHERE inbox_id IS NOT NULL AND status = 'open'`
	if scopeCond, scopeArgs := taskProjectScopeCond(ctx, ""); scopeCond != "" {
		return r.scalarCount(ctx, q+" AND "+scopeCond, scopeArgs...)
	}
	return r.scalarCount(ctx, q)
}

// CountOverdue counts open tasks whose due_at falls before todayStart. Mirrors
// the ListOverdue window, used by the weekly summary to report carried-over work.
func (r *TaskRepo) CountOverdue(ctx context.Context, todayStart time.Time) (int, error) {
	q := `SELECT COUNT(*) FROM tasks WHERE status = 'open' AND due_at IS NOT NULL AND due_at < ?`
	args := []any{model.FormatUTC(todayStart)}
	if scopeCond, scopeArgs := taskProjectScopeCond(ctx, ""); scopeCond != "" {
		q += " AND " + scopeCond
		args = append(args, scopeArgs...)
	}
	return r.scalarCount(ctx, q, args...)
}

func (r *TaskRepo) CountPinnedTasks(ctx context.Context) (int, error) {
	q := `SELECT COUNT(*) FROM tasks WHERE is_pinned = 1`
	if scopeCond, scopeArgs := taskProjectScopeCond(ctx, ""); scopeCond != "" {
		return r.scalarCount(ctx, q+" AND "+scopeCond, scopeArgs...)
	}
	return r.scalarCount(ctx, q)
}

func (r *TaskRepo) CountPinnedProjects(ctx context.Context) (int, error) {
	q := `SELECT COUNT(*) FROM projects WHERE is_pinned = 1`
	if scopeCond, scopeArgs := projectScopeCond(ctx, ""); scopeCond != "" {
		return r.scalarCount(ctx, q+" AND "+scopeCond, scopeArgs...)
	}
	return r.scalarCount(ctx, q)
}

// TodayProjectIDs returns the distinct projects that have an open task due
// before end — the projects the Today screen shows (today plus overdue). The
// task excludeTaskID is left out, so a write can ask "which projects are on
// Today without the task I am changing"; pass 0 to leave nothing out. Tasks
// with no project (the inbox, a bare context) contribute nothing. Projects marked
// today_lock_exempt are always part of the answer, so the focus lock lets work in.
func (r *TaskRepo) TodayProjectIDs(ctx context.Context, end time.Time, excludeTaskID int64) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT project_id FROM tasks
		  WHERE status = 'open' AND project_id IS NOT NULL
		    AND due_at IS NOT NULL AND due_at < ? AND id <> ?
		  UNION
		 SELECT id FROM projects WHERE today_lock_exempt = 1
		  ORDER BY 1`,
		model.FormatUTC(end), excludeTaskID)
	if err != nil {
		return nil, fmt.Errorf("today project ids: %w", err)
	}
	defer logging.LogClose(ctx, "repo.tasks.TodayProjectIDs", rows)
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("today project ids: scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// WeekProjectIDs returns the distinct projects that have an open task with
// plan_state = 'week', plus projects marked week_lock_exempt.
func (r *TaskRepo) WeekProjectIDs(ctx context.Context) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT project_id FROM tasks
		  WHERE status = 'open' AND project_id IS NOT NULL AND plan_state = 'week'
		  UNION
		 SELECT id FROM projects WHERE week_lock_exempt = 1
		  ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("week project ids: %w", err)
	}
	defer logging.LogClose(ctx, "repo.tasks.WeekProjectIDs", rows)
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("week project ids: scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *TaskRepo) scalarCount(ctx context.Context, q string, args ...any) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// --- helpers ---

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullTime(p *time.Time) any {
	if p == nil {
		return nil
	}
	return model.FormatUTC(*p)
}

func nullStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
