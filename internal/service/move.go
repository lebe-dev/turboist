package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// MoveService wraps repo.TaskRepo.Move and re-fetches the updated task.
// Move relocates only the given task — descendants stay in their current
// project and are linked solely via parent_id. When the destination project
// carries a Troiki category, every task already in that project is re-pinned
// to the derived priority to keep the slot invariant: "all tasks of a
// categorised project share the category-derived priority".
type MoveService struct {
	tasks       *repo.TaskRepo
	projects    *repo.ProjectRepo
	todayLock   *TodayLockService
	weekLock    *WeekLockService
	projectLock *ProjectLockService
}

// WithTodayLock makes every move ask the Today focus lock first: moving a task
// that stands on Today into a project with nothing else there takes that project
// into the day. Returns the service for chaining.
func (s *MoveService) WithTodayLock(l *TodayLockService) *MoveService {
	s.todayLock = l
	return s
}

// WithWeekLock makes every move ask the weekly lock first. Returns the service
// for chaining.
func (s *MoveService) WithWeekLock(l *WeekLockService) *MoveService {
	s.weekLock = l
	return s
}

// WithProjectLock makes every move ask the project work lock first. Returns the
// service for chaining.
func (s *MoveService) WithProjectLock(l *ProjectLockService) *MoveService {
	s.projectLock = l
	return s
}

func NewMoveService(tasks *repo.TaskRepo, projects *repo.ProjectRepo) *MoveService {
	return &MoveService{tasks: tasks, projects: projects}
}

func (s *MoveService) Move(ctx context.Context, taskID int64, target repo.Placement) (*model.Task, error) {
	const op = "service.MoveService.Move"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", taskID))
	if s.projectLock != nil || s.todayLock != nil || s.weekLock != nil {
		before, err := s.tasks.Get(ctx, taskID)
		if err != nil {
			logRepoErr(ctx, op+": get task", err, slog.Int64("task_id", taskID))
			return nil, err
		}
		projAfter := ProjectPlacementOf(before)
		projAfter.ProjectID = target.ProjectID
		if err := s.projectLock.Check(ctx, before, projAfter); err != nil {
			return nil, err
		}
		after := PlacementOf(before)
		after.ProjectID = target.ProjectID
		if err := s.todayLock.Check(ctx, before, after); err != nil {
			return nil, err
		}
		weekAfter := WeekPlacementOf(before)
		weekAfter.ProjectID = target.ProjectID
		if err := s.weekLock.Check(ctx, before, weekAfter); err != nil {
			return nil, err
		}
	}
	if err := s.tasks.Move(ctx, taskID, target); err != nil {
		if errors.Is(err, repo.ErrInvalidPlacement) {
			log.WarnContext(ctx, op+": invalid placement", slog.Int64("task_id", taskID), slog.String("err", err.Error()))
		} else {
			logRepoErr(ctx, op+": move task", err, slog.Int64("task_id", taskID))
		}
		return nil, err
	}
	if target.ProjectID != nil && s.projects != nil {
		p, err := s.projects.Get(ctx, *target.ProjectID)
		if err != nil {
			logRepoErr(ctx, op+": get project", err, slog.Int64("project_id", *target.ProjectID))
			return nil, err
		}
		if p.TroikiCategory != nil {
			if err := s.tasks.UpdatePriorityByProject(ctx, *target.ProjectID, PriorityForCategory(*p.TroikiCategory)); err != nil {
				logRepoErr(ctx, op+": pin priority", err, slog.Int64("project_id", *target.ProjectID))
				return nil, err
			}
		}
	}
	t, err := s.tasks.Get(ctx, taskID)
	if err != nil {
		logRepoErr(ctx, op+": get task", err, slog.Int64("task_id", taskID))
		return nil, err
	}
	log.InfoContext(ctx, "task moved", slog.String("op", op), slog.Int64("task_id", taskID))
	return t, nil
}
