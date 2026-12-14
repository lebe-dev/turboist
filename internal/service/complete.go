package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// dayBounds returns midnight in `loc` for the calendar day containing `t`,
// plus the midnight 24h later. Used to scope "snapshot already exists today"
// idempotency checks to the user's clock.
func dayBounds(t time.Time, loc *time.Location) (time.Time, time.Time) {
	if loc == nil {
		loc = time.UTC
	}
	local := t.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return start, start.Add(24 * time.Hour)
}

// RecurrenceError wraps RRULE parse or compute failures.
type RecurrenceError struct{ Err error }

func (e *RecurrenceError) Error() string { return "recurrence_invalid: " + e.Err.Error() }
func (e *RecurrenceError) Unwrap() error { return e.Err }

// CompleteService handles task completion, including recurring task advancement.
// Troiki capacity grants are derived from the parent project's category, so the
// service depends on ProjectRepo to look up the project on each completion.
type CompleteService struct {
	tasks       *repo.TaskRepo
	projects    *repo.ProjectRepo
	users       *repo.UserRepo
	relations   *repo.TaskRelationsRepo
	loc         *time.Location
	todayLock   *TodayLockService
	weekLock    *WeekLockService
	projectLock *ProjectLockService
}

// WithTodayLock makes a completion ask the Today focus lock first: while the lock
// runs, only the work of the projects already on Today may be finished, and
// reopening a task due today would take its project into the day. Returns the
// service for chaining.
func (s *CompleteService) WithTodayLock(l *TodayLockService) *CompleteService {
	s.todayLock = l
	return s
}

// WithWeekLock makes a completion and uncompletion ask the weekly lock first.
// Returns the service for chaining.
func (s *CompleteService) WithWeekLock(l *WeekLockService) *CompleteService {
	s.weekLock = l
	return s
}

// WithProjectLock makes a completion and uncompletion ask the project work lock
// first. Returns the service for chaining.
func (s *CompleteService) WithProjectLock(l *ProjectLockService) *CompleteService {
	s.projectLock = l
	return s
}

func NewCompleteService(tasks *repo.TaskRepo, projects *repo.ProjectRepo, users *repo.UserRepo, relations *repo.TaskRelationsRepo) *CompleteService {
	return &CompleteService{tasks: tasks, projects: projects, users: users, relations: relations, loc: time.UTC}
}

// NewCompleteServiceWithLoc constructs a CompleteService anchored to a specific
// timezone for RRULE evaluation (so e.g. daily 9 AM rules align with the user's clock).
func NewCompleteServiceWithLoc(tasks *repo.TaskRepo, projects *repo.ProjectRepo, users *repo.UserRepo, relations *repo.TaskRelationsRepo, loc *time.Location) *CompleteService {
	if loc == nil {
		loc = time.UTC
	}
	return &CompleteService{tasks: tasks, projects: projects, users: users, relations: relations, loc: loc}
}

func (s *CompleteService) Complete(ctx context.Context, taskID int64) (*model.Task, error) {
	return s.completeAt(ctx, taskID, nil)
}

// CompleteAt marks a task completed with an explicit completion timestamp.
// Recurring tasks ignore the override (recurrence advance is always anchored to
// the current moment) — pass a nil time on those.
func (s *CompleteService) CompleteAt(ctx context.Context, taskID int64, completedAt time.Time) (*model.Task, error) {
	return s.completeAt(ctx, taskID, &completedAt)
}

func (s *CompleteService) completeAt(ctx context.Context, taskID int64, completedAt *time.Time) (*model.Task, error) {
	return s.complete(ctx, taskID, completedAt, false)
}

// complete is completeAt with the Today focus lock's answer already given.
//
// The cascade passes true: it runs inside a completion the lock allowed, and a
// subtask carries its parent's project, so the work was part of the day until the
// parent's own completion emptied the project. Asking again would refuse an
// undated subtask on the strength of an order of operations rather than a rule.
func (s *CompleteService) complete(
	ctx context.Context,
	taskID int64,
	completedAt *time.Time,
	lockAllowed bool,
) (*model.Task, error) {
	const op = "service.CompleteService.Complete"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", taskID))
	t, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": get task", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	// Blocker guard, before the recurrence branch so a blocked recurring task is
	// refused rather than silently advanced to its next occurrence. Placed here
	// rather than in the handler because this is the single choke point every
	// completion path funnels through: the single-task endpoint, bulk complete, and
	// the Troiki board.
	//
	// Skipped for an already-completed task: re-completion is deliberately
	// idempotent (see the capacity-bump comment below), and a task completed before
	// a blocker was added must stay recoverable.
	if t.Status != model.TaskStatusCompleted {
		if err := s.assertNotBlocked(ctx, t.ID); err != nil {
			return nil, err
		}
	}
	// The Today focus lock: while it runs, only the work of the projects already
	// part of the day may be finished. Asked only for a task that is still open,
	// so a repeated completion stays idempotent even after its project was emptied
	// by the first one.
	if !lockAllowed && t.Status == model.TaskStatusOpen {
		if err := s.projectLock.CheckCompletion(ctx, t); err != nil {
			return nil, err
		}
		if err := s.todayLock.CheckCompletion(ctx, t); err != nil {
			return nil, err
		}
		if err := s.weekLock.CheckCompletion(ctx, t); err != nil {
			return nil, err
		}
	}
	if t.RecurrenceRule != nil {
		return s.advanceRecurring(ctx, t, completedAt)
	}
	// Always attempt the capacity bump even when the task is already completed:
	// if a previous Complete crashed between Update and bumpTroikiCapacity, the
	// task sits completed with an unset grant flag, and only a retry can recover
	// the lost grant. The flag-flip inside bumpTroikiCapacity is idempotent, so
	// it's a no-op when capacity was already granted.
	if t.Status != model.TaskStatusCompleted {
		status := model.TaskStatusCompleted
		updated, err := s.tasks.Update(ctx, taskID, repo.TaskUpdate{Status: &status, CompletedAt: completedAt})
		if err != nil {
			logRepoErr(ctx, op+": update status", err, slog.Int64("task_id", taskID))
			return nil, err
		}
		t = updated
		if err := s.cascadeCompleteChildren(ctx, taskID, completedAt); err != nil {
			return nil, err
		}
	}
	if err := s.bumpTroikiCapacity(ctx, t); err != nil {
		log.ErrorContext(ctx, op+": bump troiki capacity", slog.Int64("task_id", taskID), slog.String("err", err.Error()))
		return nil, err
	}
	log.InfoContext(ctx, "task completed", slog.String("op", op), slog.Int64("task_id", taskID))
	return t, nil
}

// cascadeCompleteChildren completes every open direct subtask of parentID,
// recursing into complete so each subtask's own recurrence advance, Troiki
// bump and (grand-)children cascade all apply exactly as if it had been
// completed on its own. A subtask blocked by a relation outside the parent's
// own subtree is left open rather than forced through — completing the parent
// must not silently bypass an unrelated blocker.
func (s *CompleteService) cascadeCompleteChildren(ctx context.Context, parentID int64, completedAt *time.Time) error {
	const op = "service.CompleteService.cascadeCompleteChildren"
	childIDs, err := s.tasks.OpenChildIDs(ctx, parentID)
	if err != nil {
		logRepoErr(ctx, op+": open child ids", err, slog.Int64("task_id", parentID))
		return err
	}
	for _, childID := range childIDs {
		if _, err := s.complete(ctx, childID, completedAt, true); err != nil {
			var blocked *TaskBlockedError
			if errors.As(err, &blocked) {
				logging.FromContext(ctx).DebugContext(ctx, op+": child blocked, left open",
					slog.Int64("task_id", childID), slog.Any("blocker_ids", blocked.BlockerIDs))
				continue
			}
			return err
		}
	}
	return nil
}

// assertNotBlocked returns a *TaskBlockedError when any still-open task blocks
// taskID. Completed and cancelled blockers are already filtered out by the repo
// query — a cancelled blocker must not deadlock its dependents.
func (s *CompleteService) assertNotBlocked(ctx context.Context, taskID int64) error {
	const op = "service.CompleteService.assertNotBlocked"
	if s.relations == nil {
		return nil
	}
	blockers, err := s.relations.OpenBlockerIDs(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": open blockers", err, slog.Int64("task_id", taskID))
		return err
	}
	if len(blockers) == 0 {
		return nil
	}
	logging.FromContext(ctx).WarnContext(ctx, op+": task blocked",
		slog.Int64("task_id", taskID), slog.Any("blocker_ids", blockers))
	return &TaskBlockedError{BlockerIDs: blockers}
}

func (s *CompleteService) advanceRecurring(ctx context.Context, t *model.Task, completedAt *time.Time) (*model.Task, error) {
	const op = "service.CompleteService.advanceRecurring"
	log := logging.FromContext(ctx)

	// Idempotency: if we already snapped a completion for this recurring task
	// today (in the configured location), a second Complete call is a no-op —
	// otherwise rapid double-clicks, retries, or any duplicate request would
	// keep advancing the parent and snapping new rows, surfacing as duplicate
	// entries on the "completed yesterday" view.
	completionTS := time.Now()
	if completedAt != nil {
		completionTS = *completedAt
	}
	dayStart, dayEnd := dayBounds(completionTS, s.loc)
	if has, err := s.tasks.HasRecurrenceCompletionOnDay(ctx, t.ID, dayStart, dayEnd); err != nil {
		logRepoErr(ctx, op+": check recurrence completion", err, slog.Int64("task_id", t.ID))
		return nil, err
	} else if has {
		log.DebugContext(ctx, op+": skip duplicate", slog.Int64("task_id", t.ID))
		return t, nil
	}

	// Anchor: current due_at if in the future, otherwise now, read in the
	// configured location so RRULE BYHOUR/BYDAY semantics follow the user's clock.
	// The two steps live in recurrence.go so that the native mobile client, which
	// advances a recurring task on the device before the completion reaches the
	// server, can be held to exactly this arithmetic by a shared fixture.
	anchor := RecurrenceAnchor(time.Now(), t.DueAt, s.loc)
	next, err := NextOccurrence(*t.RecurrenceRule, anchor)
	if err != nil {
		log.WarnContext(ctx, op+": invalid RRULE", slog.Int64("task_id", t.ID), slog.String("err", err.Error()))
		return nil, &RecurrenceError{Err: err}
	}

	planNone := model.PlanStateNone
	upd := repo.TaskUpdate{PlanState: &planNone}
	terminal := next.IsZero()
	if terminal {
		status := model.TaskStatusCompleted
		upd.Status = &status
		upd.CompletedAt = completedAt
	} else {
		upd.DueAt = &next
		upd.ResetPostponeCount = true
	}
	updated, err := s.tasks.Update(ctx, t.ID, upd)
	if err != nil {
		logRepoErr(ctx, op+": update task", err, slog.Int64("task_id", t.ID))
		return nil, err
	}
	// For non-terminal completions the parent task stays open (advanced to the
	// next occurrence), so the completed view would never show this run. Snap
	// off a completed history row so the user can see what they got done.
	if !terminal {
		if _, err := s.tasks.CreateRecurrenceCompletion(ctx, t, completionTS); err != nil {
			log.ErrorContext(ctx, op+": create recurrence completion", slog.Int64("task_id", t.ID), slog.String("err", err.Error()))
			return nil, err
		}
	}
	if terminal {
		if err := s.cascadeCompleteChildren(ctx, t.ID, completedAt); err != nil {
			return nil, err
		}
		if err := s.bumpTroikiCapacity(ctx, t); err != nil {
			log.ErrorContext(ctx, op+": bump troiki capacity", slog.Int64("task_id", t.ID), slog.String("err", err.Error()))
			return nil, err
		}
	}
	log.InfoContext(ctx, "recurring task advanced", slog.String("op", op), slog.Int64("task_id", t.ID), slog.Bool("terminal", terminal))
	return updated, nil
}

// bumpTroikiCapacity grants +1 capacity to the next-tier slot when a task is
// completed inside a categorised project: important → +medium, medium → +rest.
// Rest and uncategorised projects (or tasks outside any project) have no
// effect. The grant flag on the task makes the operation idempotent across
// uncomplete/recomplete cycles — capacity is granted only once per
// (task, project-category-assignment) until the project's category is
// cleared or changed.
func (s *CompleteService) bumpTroikiCapacity(ctx context.Context, t *model.Task) error {
	if t == nil || t.ProjectID == nil || s.projects == nil || s.users == nil {
		return nil
	}
	p, err := s.projects.Get(ctx, *t.ProjectID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil
		}
		return err
	}
	if p.TroikiCategory == nil {
		return nil
	}
	var col string
	switch *p.TroikiCategory {
	case model.TroikiCategoryImportant:
		col = "troiki_medium_capacity"
	case model.TroikiCategoryMedium:
		col = "troiki_rest_capacity"
	default:
		return nil
	}
	// Single transaction: flag flip + counter bump must succeed or both roll back.
	// Otherwise a failure between them strands the grant — the flag blocks retries.
	_, err = s.tasks.GrantAndBumpTroikiCapacity(ctx, t.ID, SingleUserID, col)
	return err
}

// Uncomplete reopens a completed/cancelled task. Project-level Troiki
// categorisation means reopening a task does not affect any slot capacity, so
// no slot guard is needed here. If the parent project carries a category, the
// task's priority is re-pinned to the category-derived priority — without this,
// a task completed before the category was assigned (or moved into a
// categorised project while completed) would come back open with a stale
// priority that the frontend then locks against edits.
//
// The status transition and priority pin are performed in a single SQL
// statement that reads projects.troiki_category atomically with the UPDATE,
// eliminating a race with a concurrent SetCategory that would otherwise let
// the task come back open with a priority derived from the project's previous
// category.
func (s *CompleteService) Uncomplete(ctx context.Context, taskID int64) (*model.Task, error) {
	const op = "service.CompleteService.Uncomplete"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", taskID))
	t, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": get task", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	if t.Status == model.TaskStatusOpen {
		return t, nil
	}
	projAfter := ProjectPlacementOf(t)
	projAfter.Status = model.TaskStatusOpen
	if err := s.projectLock.Check(ctx, t, projAfter); err != nil {
		return nil, err
	}
	after := PlacementOf(t)
	after.Status = model.TaskStatusOpen
	if err := s.todayLock.Check(ctx, t, after); err != nil {
		return nil, err
	}
	weekAfter := WeekPlacementOf(t)
	weekAfter.Status = model.TaskStatusOpen
	if err := s.weekLock.Check(ctx, t, weekAfter); err != nil {
		return nil, err
	}
	reopened, err := s.tasks.ReopenAndPinProjectPriority(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": reopen", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	log.InfoContext(ctx, "task reopened", slog.String("op", op), slog.Int64("task_id", taskID))
	return reopened, nil
}

// Cancel marks a task cancelled. With project-owned Troiki categories, cancelling
// a single task does not release any slot — the project keeps its category until
// the user explicitly clears it.
func (s *CompleteService) Cancel(ctx context.Context, taskID int64) (*model.Task, error) {
	const op = "service.CompleteService.Cancel"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", taskID))
	status := model.TaskStatusCancelled
	updated, err := s.tasks.Update(ctx, taskID, repo.TaskUpdate{Status: &status})
	if err != nil {
		logRepoErr(ctx, op+": update", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	log.InfoContext(ctx, "task cancelled", slog.String("op", op), slog.Int64("task_id", taskID))
	return updated, nil
}
