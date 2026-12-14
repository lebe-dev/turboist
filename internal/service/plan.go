package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

var (
	ErrPlanLimitExceeded = errors.New("service: plan limit exceeded")
	ErrNoContextForInbox = errors.New("service: cannot plan inbox task — create a context first")
)

// PlanService enforces weekly/backlog limits before changing plan_state.
//
// Planning an Inbox task into week/backlog also moves it out of Inbox into the
// first context (ordered by favourite, name). The schema requires every task
// to have either inbox_id or context_id, so we cannot just unset inbox_id.
type PlanService struct {
	tasks        *repo.TaskRepo
	contexts     *repo.ContextRepo
	weeklyLimit  int
	backlogLimit int
	weekLock     *WeekLockService
	projectLock  *ProjectLockService
}

// WithWeekLock makes SetPlanState ask the weekly lock before changing plan_state.
// Returns the service for chaining.
func (s *PlanService) WithWeekLock(l *WeekLockService) *PlanService {
	s.weekLock = l
	return s
}

// WithProjectLock makes SetPlanState ask the project work lock before changing
// plan_state. Returns the service for chaining.
func (s *PlanService) WithProjectLock(l *ProjectLockService) *PlanService {
	s.projectLock = l
	return s
}

func NewPlanService(tasks *repo.TaskRepo, contexts *repo.ContextRepo, weeklyLimit, backlogLimit int) *PlanService {
	return &PlanService{tasks: tasks, contexts: contexts, weeklyLimit: weeklyLimit, backlogLimit: backlogLimit}
}

func (s *PlanService) SetPlanState(ctx context.Context, taskID int64, state model.PlanState) (*model.Task, error) {
	const op = "service.PlanService.SetPlanState"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", taskID), slog.String("state", string(state)))
	t, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": get task", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	if t.PlanState == state {
		return t, nil
	}
	projAfter := ProjectPlacementOf(t)
	projAfter.PlanState = state
	if state == model.PlanStateWeek || state == model.PlanStateBacklog {
		projAfter.DueAt = nil
	}
	if err := s.projectLock.Check(ctx, t, projAfter); err != nil {
		return nil, err
	}
	weekAfter := WeekPlacementOf(t)
	weekAfter.PlanState = state
	if state == model.PlanStateWeek || state == model.PlanStateBacklog {
		weekAfter.DueAt = nil
	}
	if err := s.weekLock.Check(ctx, t, weekAfter); err != nil {
		return nil, err
	}
	// Limit checks must count the full workspace regardless of token project scope.
	limitCtx := model.WithProjectScope(ctx, model.ProjectScope{Mode: model.ProjectScopeAll})
	switch state {
	case model.PlanStateWeek:
		count, err := s.tasks.CountWeek(limitCtx)
		if err != nil {
			log.ErrorContext(ctx, op+": count week", slog.String("err", err.Error()))
			return nil, err
		}
		if count >= s.weeklyLimit {
			log.WarnContext(ctx, op+": weekly limit exceeded", slog.Int64("task_id", taskID), slog.Int("count", count), slog.Int("limit", s.weeklyLimit))
			return nil, ErrPlanLimitExceeded
		}
	case model.PlanStateBacklog:
		count, err := s.tasks.CountBacklog(limitCtx)
		if err != nil {
			log.ErrorContext(ctx, op+": count backlog", slog.String("err", err.Error()))
			return nil, err
		}
		if count >= s.backlogLimit {
			log.WarnContext(ctx, op+": backlog limit exceeded", slog.Int64("task_id", taskID), slog.Int("count", count), slog.Int("limit", s.backlogLimit))
			return nil, ErrPlanLimitExceeded
		}
	}
	if t.InboxID != nil && (state == model.PlanStateWeek || state == model.PlanStateBacklog) {
		ctxs, _, err := s.contexts.List(ctx, repo.Page{Limit: 1})
		if err != nil {
			log.ErrorContext(ctx, op+": list contexts", slog.String("err", err.Error()))
			return nil, err
		}
		if len(ctxs) == 0 {
			log.WarnContext(ctx, op+": no context for inbox task", slog.Int64("task_id", taskID))
			return nil, ErrNoContextForInbox
		}
		ctxID := ctxs[0].ID
		if err := s.tasks.Move(ctx, taskID, repo.Placement{ContextID: &ctxID}); err != nil {
			logRepoErr(ctx, op+": move inbox task", err, slog.Int64("task_id", taskID))
			return nil, err
		}
	}
	update := repo.TaskUpdate{PlanState: &state}
	if state == model.PlanStateWeek || state == model.PlanStateBacklog {
		update.DueAtClear = true
	}
	updated, err := s.tasks.Update(ctx, taskID, update)
	if err != nil {
		logRepoErr(ctx, op+": update task", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	// Subtasks follow their parent into the backlog: half a parked tree would keep
	// surfacing postponed work in the day views. The cascade is deliberately not
	// counted against backlogLimit — the limit gates what the user parks by hand,
	// and refusing here would leave the parent parked and its subtasks scheduled.
	if state == model.PlanStateBacklog {
		if err := s.tasks.CascadeBacklogToDescendants(ctx, taskID); err != nil {
			logRepoErr(ctx, op+": cascade backlog to subtasks", err, slog.Int64("task_id", taskID))
			return nil, err
		}
	}
	// Subtasks follow their parent into the week for the mirror reason: a subtask
	// left in the backlog while its parent is planned would show up in the backlog
	// as a separate row, detached from the work it belongs to. Like the backlog
	// cascade it ignores weeklyLimit — the limit gates what the user plans by hand,
	// and the week counters skip cascaded subtasks (see repo.notCascadedIntoWeek).
	if state == model.PlanStateWeek {
		if err := s.tasks.CascadeWeekToDescendants(ctx, taskID); err != nil {
			logRepoErr(ctx, op+": cascade week to subtasks", err, slog.Int64("task_id", taskID))
			return nil, err
		}
	}
	// And out of it: a parent taken out of the backlog takes its parked subtasks
	// along, or they would stay behind there as stray rows.
	if state == model.PlanStateNone && t.PlanState == model.PlanStateBacklog {
		if err := s.tasks.CascadeUnparkToDescendants(ctx, taskID); err != nil {
			logRepoErr(ctx, op+": cascade unpark to subtasks", err, slog.Int64("task_id", taskID))
			return nil, err
		}
	}
	// Leaving the week unpans the work under it for the mirror reason: subtasks
	// left planned would keep showing as week work after the plan was dropped.
	if state == model.PlanStateNone && t.PlanState == model.PlanStateWeek {
		if err := s.tasks.CascadeUnplanWeekToDescendants(ctx, taskID); err != nil {
			logRepoErr(ctx, op+": cascade unplan week to subtasks", err, slog.Int64("task_id", taskID))
			return nil, err
		}
	}
	log.InfoContext(ctx, "plan state changed", slog.String("op", op), slog.Int64("task_id", taskID), slog.String("state", string(state)))
	return updated, nil
}
