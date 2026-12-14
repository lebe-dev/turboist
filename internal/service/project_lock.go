package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

var (
	// ErrProjectLockInvalidUntil reports a lock request whose unlock date is not in the future.
	ErrProjectLockInvalidUntil = errors.New("project lock: unlock date must be in the future")
	// ErrProjectLockExceedsMaxDuration reports a lock request exceeding one calendar month.
	ErrProjectLockExceedsMaxDuration = errors.New("project lock: unlock date cannot exceed one calendar month")
	// ErrProjectLockCannotShorten reports an attempt to shorten or keep the same active lock end.
	ErrProjectLockCannotShorten = errors.New("project lock: cannot shorten an active project lock")
	// ErrProjectLockNotOpen reports an attempt to lock a project that is not open.
	ErrProjectLockNotOpen = errors.New("project lock: only open projects can be locked")
)

// ProjectLockedError reports a write or completion refused by a project's work lock.
type ProjectLockedError struct {
	Until     time.Time
	ProjectID int64
}

func (e *ProjectLockedError) Error() string {
	return "project_locked: Project is locked until " + model.FormatUTC(e.Until)
}

// ProjectPlacement holds the task fields evaluated by ProjectLockService.Check.
type ProjectPlacement struct {
	TaskID    int64
	ProjectID *int64
	DueAt     *time.Time
	PlanState model.PlanState
	Status    model.TaskStatus
}

// ProjectPlacementOf reads the project-lock-relevant fields off an existing task.
func ProjectPlacementOf(t *model.Task) ProjectPlacement {
	return ProjectPlacement{
		TaskID:    t.ID,
		ProjectID: t.ProjectID,
		DueAt:     t.DueAt,
		PlanState: t.PlanState,
		Status:    t.Status,
	}
}

// ProjectLockService owns per-project work locks.
//
// While a project's work lock is active (now < workLockedUntil), tasks in that
// project cannot be assigned a due date, moved in with a due date, reopened
// with a due date, added to planState = "week", or completed. Undated capture,
// metadata edits without changing dueAt, clearing dueAt, backlog planning,
// cancelling, deleting, and moving tasks out remain allowed.
type ProjectLockService struct {
	projects *repo.ProjectRepo
	loc      *time.Location
	now      func() time.Time
}

// NewProjectLockService constructs the service; loc is the server timezone used
// to normalize unlock dates to 00:00 and enforce the one-month cap.
func NewProjectLockService(projects *repo.ProjectRepo, loc *time.Location) *ProjectLockService {
	if loc == nil {
		loc = time.UTC
	}
	return &ProjectLockService{projects: projects, loc: loc, now: time.Now}
}

// WithClock replaces the clock for tests. Returns the service for chaining.
func (s *ProjectLockService) WithClock(now func() time.Time) *ProjectLockService {
	s.now = now
	return s
}

// Location returns the server timezone used to interpret unlock dates.
func (s *ProjectLockService) Location() *time.Location {
	if s == nil || s.loc == nil {
		return time.UTC
	}
	return s.loc
}

// Lock activates or extends a work lock on an open project until 00:00 of the
// selected calendar date in the server timezone.
func (s *ProjectLockService) Lock(ctx context.Context, projectID int64, until time.Time) (*model.Project, error) {
	const op = "service.ProjectLockService.Lock"
	log := logging.FromContext(ctx)

	p, err := s.projects.Get(ctx, projectID)
	if err != nil {
		logRepoErr(ctx, op+": get project", err, slog.Int64("project_id", projectID))
		return nil, err
	}
	if p.Status != model.ProjectStatusOpen {
		return nil, ErrProjectLockNotOpen
	}

	now := s.now()
	localUntil := until.In(s.loc)
	normalized := time.Date(localUntil.Year(), localUntil.Month(), localUntil.Day(), 0, 0, 0, 0, s.loc).UTC()

	if !normalized.After(now) {
		return nil, ErrProjectLockInvalidUntil
	}
	nowLocal := now.In(s.loc)
	maxLocal := nowLocal.AddDate(0, 1, 0)
	maxUntil := time.Date(maxLocal.Year(), maxLocal.Month(), maxLocal.Day(), 0, 0, 0, 0, s.loc).UTC()
	if normalized.After(maxUntil) {
		return nil, ErrProjectLockExceedsMaxDuration
	}
	if p.WorkLockedUntil != nil && now.Before(*p.WorkLockedUntil) && !normalized.After(*p.WorkLockedUntil) {
		return nil, ErrProjectLockCannotShorten
	}

	updated, err := s.projects.LockWorkUntil(ctx, projectID, normalized)
	if err != nil {
		logRepoErr(ctx, op+": lock project", err, slog.Int64("project_id", projectID))
		return nil, err
	}
	log.InfoContext(ctx, "project work lock updated",
		slog.String("op", op),
		slog.Int64("project_id", projectID),
		slog.String("until", model.FormatUTC(normalized)))
	return updated, nil
}

// ActiveUntil returns the active lock end timestamp for projectID, or false when
// the project is not currently work-locked.
func (s *ProjectLockService) ActiveUntil(ctx context.Context, projectID int64) (time.Time, bool, error) {
	if s == nil {
		return time.Time{}, false, nil
	}
	p, err := s.projects.Get(ctx, projectID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("project lock: load project: %w", err)
	}
	if p.WorkLockedUntil == nil || !s.now().Before(*p.WorkLockedUntil) {
		return time.Time{}, false, nil
	}
	return *p.WorkLockedUntil, true, nil
}

// Check refuses writes that schedule a due date or set planState = "week" on an
// open task of an actively work-locked project. A nil service checks nothing.
func (s *ProjectLockService) Check(ctx context.Context, before *model.Task, after ProjectPlacement) error {
	const op = "service.ProjectLockService.Check"
	if s == nil || after.Status != model.TaskStatusOpen || after.ProjectID == nil {
		return nil
	}
	until, active, err := s.ActiveUntil(ctx, *after.ProjectID)
	if err != nil || !active {
		return err
	}
	if after.PlanState == model.PlanStateWeek &&
		(before == nil || before.Status != model.TaskStatusOpen || before.PlanState != model.PlanStateWeek || !sameProject(before.ProjectID, after.ProjectID)) {
		refused := &ProjectLockedError{Until: until, ProjectID: *after.ProjectID}
		s.logRefusal(ctx, op, "project lock refused week plan write", after.TaskID, refused)
		return refused
	}
	if after.DueAt != nil {
		unchangedDate := before != nil &&
			before.Status == model.TaskStatusOpen &&
			sameProject(before.ProjectID, after.ProjectID) &&
			sameTimePtr(before.DueAt, after.DueAt)
		if !unchangedDate {
			refused := &ProjectLockedError{Until: until, ProjectID: *after.ProjectID}
			s.logRefusal(ctx, op, "project lock refused dated write", after.TaskID, refused)
			return refused
		}
	}
	return nil
}

// CheckCompletion refuses completing an open task belonging to an actively
// work-locked project. Already-closed tasks are not checked.
func (s *ProjectLockService) CheckCompletion(ctx context.Context, t *model.Task) error {
	const op = "service.ProjectLockService.CheckCompletion"
	if s == nil || t == nil || t.Status != model.TaskStatusOpen || t.ProjectID == nil {
		return nil
	}
	until, active, err := s.ActiveUntil(ctx, *t.ProjectID)
	if err != nil || !active {
		return err
	}
	refused := &ProjectLockedError{Until: until, ProjectID: *t.ProjectID}
	s.logRefusal(ctx, op, "project lock refused task completion", t.ID, refused)
	return refused
}

func (s *ProjectLockService) logRefusal(ctx context.Context, op, msg string, taskID int64, e *ProjectLockedError) {
	logging.FromContext(ctx).WarnContext(ctx, msg,
		slog.String("op", op),
		slog.Int64("task_id", taskID),
		slog.Int64("project_id", e.ProjectID),
		slog.String("until", model.FormatUTC(e.Until)))
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
