package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// WeekLockedError reports a write or completion the weekly lock refused.
// ProjectID is the project the task belongs to; nil means the inbox or a bare context.
type WeekLockedError struct {
	Until     time.Time
	ProjectID *int64
}

func (e *WeekLockedError) Error() string {
	return "week_locked: Week is locked to its projects until " + model.FormatUTC(e.Until)
}

// WeekPlacement is where a task stands after a write, as far as the weekly lock cares.
type WeekPlacement struct {
	TaskID    int64
	ProjectID *int64
	DueAt     *time.Time
	PlanState model.PlanState
	Status    model.TaskStatus
}

// WeekPlacementOf reads the weekly-lock-relevant fields off an existing task.
func WeekPlacementOf(t *model.Task) WeekPlacement {
	return WeekPlacement{
		TaskID:    t.ID,
		ProjectID: t.ProjectID,
		DueAt:     t.DueAt,
		PlanState: t.PlanState,
		Status:    t.Status,
	}
}

// WeekLockService owns the weekly focus lock.
//
// Turned on from the Planning screen, the lock lasts until the next Monday 00:00
// in the server timezone and cannot be lifted early. While active, it freezes new
// additions to planState = "week", restricts current-week scheduling (dueAt before
// weekLockUntil) to projects with open week-planned tasks or weekLockExempt = true,
// and restricts task completion to those same allowed projects.
type WeekLockService struct {
	users *repo.UserRepo
	tasks *repo.TaskRepo
	loc   *time.Location
	now   func() time.Time
}

// NewWeekLockService constructs the service; loc is the server timezone that
// decides where the week ends.
func NewWeekLockService(users *repo.UserRepo, tasks *repo.TaskRepo, loc *time.Location) *WeekLockService {
	if loc == nil {
		loc = time.UTC
	}
	return &WeekLockService{users: users, tasks: tasks, loc: loc, now: time.Now}
}

// WithClock replaces the clock, for tests. Returns the service for chaining.
func (s *WeekLockService) WithClock(now func() time.Time) *WeekLockService {
	s.now = now
	return s
}

// Lock starts the weekly lock until the next Monday 00:00. Locking again while
// a lock runs keeps the running one. Returns the moment the lock ends.
func (s *WeekLockService) Lock(ctx context.Context) (time.Time, error) {
	const op = "service.WeekLockService.Lock"
	log := logging.FromContext(ctx)
	now := s.now()
	_, end := weekBounds(now, s.loc)
	until, err := s.users.LockWeekUntil(ctx, SingleUserID, end.UTC(), now)
	if err != nil {
		logRepoErr(ctx, op+": lock", err)
		return time.Time{}, err
	}
	log.InfoContext(ctx, "week lock turned on", slog.String("op", op), slog.String("until", model.FormatUTC(until)))
	return until, nil
}

// ActiveUntil returns the end of the running weekly lock, and false when none runs.
func (s *WeekLockService) ActiveUntil(ctx context.Context) (time.Time, bool, error) {
	settings, err := s.users.GetSettings(ctx, SingleUserID)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("week lock: load settings: %w", err)
	}
	if settings.WeekLockUntil == "" {
		return time.Time{}, false, nil
	}
	until, err := model.ParseUTC(settings.WeekLockUntil)
	if err != nil {
		logging.FromContext(ctx).WarnContext(ctx, "week lock value is unreadable and is ignored",
			slog.String("op", "service.WeekLockService.ActiveUntil"), slog.String("value", settings.WeekLockUntil))
		return time.Time{}, false, nil
	}
	if !s.now().Before(until) {
		return time.Time{}, false, nil
	}
	return until, true, nil
}

// AllowedProjects returns the projects the running weekly lock permits: those with
// an open task where plan_state = 'week' plus those marked week_lock_exempt.
// active is false, with no projects, when no lock runs.
func (s *WeekLockService) AllowedProjects(ctx context.Context) (until time.Time, active bool, ids []int64, err error) {
	until, active, err = s.ActiveUntil(ctx)
	if err != nil || !active {
		return time.Time{}, false, []int64{}, err
	}
	ids, err = s.tasks.WeekProjectIDs(ctx)
	if err != nil {
		return time.Time{}, false, []int64{}, err
	}
	return until, true, ids, nil
}

// Check refuses a write that adds a task to plan_state = 'week' or schedules an
// open task of a non-allowed project into the current week while the weekly lock
// is active. A nil service checks nothing.
func (s *WeekLockService) Check(ctx context.Context, before *model.Task, after WeekPlacement) error {
	const (
		op      = "service.WeekLockService.Check"
		refusal = "week lock refused write"
	)
	if s == nil || after.Status != model.TaskStatusOpen {
		return nil
	}
	until, active, err := s.ActiveUntil(ctx)
	if err != nil || !active {
		return err
	}
	if after.PlanState == model.PlanStateWeek && (before == nil || before.PlanState != model.PlanStateWeek) {
		refused := &WeekLockedError{Until: until, ProjectID: after.ProjectID}
		s.logRefusal(ctx, op, refusal, after.TaskID, refused)
		return refused
	}
	if after.DueAt == nil || !after.DueAt.Before(until) {
		return nil
	}
	if before != nil && before.Status == model.TaskStatusOpen && before.DueAt != nil && before.DueAt.Before(until) && sameProject(before.ProjectID, after.ProjectID) {
		return nil
	}
	refused := &WeekLockedError{Until: until, ProjectID: after.ProjectID}
	if after.ProjectID == nil {
		s.logRefusal(ctx, op, refusal, after.TaskID, refused)
		return refused
	}
	allowed, err := s.tasks.WeekProjectIDs(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(allowed, *after.ProjectID) {
		return nil
	}
	s.logRefusal(ctx, op, refusal, after.TaskID, refused)
	return refused
}

// CheckCompletion refuses finishing an open task whose project is not in the
// weekly lock's allowed set. Already-closed tasks are not checked.
func (s *WeekLockService) CheckCompletion(ctx context.Context, t *model.Task) error {
	const op = "service.WeekLockService.CheckCompletion"
	if s == nil || t == nil || t.Status != model.TaskStatusOpen {
		return nil
	}
	until, active, err := s.ActiveUntil(ctx)
	if err != nil || !active {
		return err
	}
	if t.ProjectID != nil {
		allowed, err := s.tasks.WeekProjectIDs(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(allowed, *t.ProjectID) {
			return nil
		}
	}
	refused := &WeekLockedError{Until: until, ProjectID: t.ProjectID}
	s.logRefusal(ctx, op, "week lock refused to complete work outside week's projects", t.ID, refused)
	return refused
}

func (s *WeekLockService) logRefusal(ctx context.Context, op, msg string, taskID int64, e *WeekLockedError) {
	attrs := []any{
		slog.String("op", op),
		slog.Int64("task_id", taskID),
		slog.String("until", model.FormatUTC(e.Until)),
	}
	if e.ProjectID != nil {
		attrs = append(attrs, slog.Int64("project_id", *e.ProjectID))
	}
	logging.FromContext(ctx).WarnContext(ctx, msg, attrs...)
}
