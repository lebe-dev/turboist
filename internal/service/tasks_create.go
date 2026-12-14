package service

import (
	"context"
	"log/slog"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// TaskService orchestrates task creation and label management.
type TaskService struct {
	tasks       *repo.TaskRepo
	projects    *repo.ProjectRepo
	taskLabels  *repo.TaskLabelsRepo
	autoLabels  *AutoLabelsService
	created     TaskCreatedHook
	todayLock   *TodayLockService
	weekLock    *WeekLockService
	projectLock *ProjectLockService
}

// WithTodayLock makes every create ask the Today focus lock first. Returns the
// service for chaining.
func (s *TaskService) WithTodayLock(l *TodayLockService) *TaskService {
	s.todayLock = l
	return s
}

// WithWeekLock makes every create ask the weekly lock first. Returns the
// service for chaining.
func (s *TaskService) WithWeekLock(l *WeekLockService) *TaskService {
	s.weekLock = l
	return s
}

// WithProjectLock makes every create ask the project work lock first. Returns
// the service for chaining.
func (s *TaskService) WithProjectLock(l *ProjectLockService) *TaskService {
	s.projectLock = l
	return s
}

// CheckTodayLock asks the Today focus lock whether a write may leave a task
// where after says. For callers that change a task without going through Create
// (the PATCH handler); nil when no lock is wired.
func (s *TaskService) CheckTodayLock(ctx context.Context, before *model.Task, after TodayPlacement) error {
	return s.todayLock.Check(ctx, before, after)
}

// CheckWeekLock asks the weekly lock whether a write may leave a task where
// after says. For callers that change a task without going through Create;
// nil when no lock is wired.
func (s *TaskService) CheckWeekLock(ctx context.Context, before *model.Task, after WeekPlacement) error {
	return s.weekLock.Check(ctx, before, after)
}

// CheckProjectLock asks the project work lock whether a write may leave a task
// where after says. For callers that change a task without going through Create;
// nil when no lock is wired.
func (s *TaskService) CheckProjectLock(ctx context.Context, before *model.Task, after ProjectPlacement) error {
	return s.projectLock.Check(ctx, before, after)
}

// TaskCreatedHook is told about every task TaskService.Create made. It must not
// fail the create: implementations log their own errors.
type TaskCreatedHook interface {
	TaskCreated(ctx context.Context, t *model.Task)
}

// WithCreatedHook attaches a hook run after every successful create (the
// link-title queue). Returns the service for chaining.
func (s *TaskService) WithCreatedHook(h TaskCreatedHook) *TaskService {
	s.created = h
	return s
}

func (s *TaskService) notifyCreated(ctx context.Context, t *model.Task) {
	if s.created != nil {
		s.created.TaskCreated(ctx, t)
	}
}

// NewTaskService constructs a TaskService.
func NewTaskService(tasks *repo.TaskRepo, projects *repo.ProjectRepo, taskLabels *repo.TaskLabelsRepo, autoLabels *AutoLabelsService) *TaskService {
	return &TaskService{tasks: tasks, projects: projects, taskLabels: taskLabels, autoLabels: autoLabels}
}

// Get returns a task by its id.
func (s *TaskService) Get(ctx context.Context, id int64) (*model.Task, error) {
	return s.tasks.Get(ctx, id)
}

// Create creates a task and applies explicit labels and auto-label rules.
// If the task is created in a project with a Troiki category, the task's
// priority is coerced to the category-derived priority — the same invariant
// PATCH /tasks enforces at the handler layer.
func (s *TaskService) Create(ctx context.Context, in repo.CreateTask, explicitLabels []string, removedAutoLabels []string) (*model.Task, error) {
	const op = "service.TaskService.Create"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op)
	if err := s.projectLock.Check(ctx, nil, ProjectPlacement{ProjectID: in.ProjectID, DueAt: in.DueAt, PlanState: in.PlanState, Status: model.TaskStatusOpen}); err != nil {
		return nil, err
	}
	if err := s.todayLock.Check(ctx, nil, TodayPlacement{ProjectID: in.ProjectID, DueAt: in.DueAt, Status: model.TaskStatusOpen}); err != nil {
		return nil, err
	}
	if err := s.weekLock.Check(ctx, nil, WeekPlacement{ProjectID: in.ProjectID, DueAt: in.DueAt, PlanState: in.PlanState, Status: model.TaskStatusOpen}); err != nil {
		return nil, err
	}
	var project *model.Project
	if in.ProjectID != nil && s.projects != nil {
		p, err := s.projects.Get(ctx, *in.ProjectID)
		if err != nil {
			logRepoErr(ctx, op+": get project", err, slog.Int64("project_id", *in.ProjectID))
			return nil, err
		}
		project = p
		if p.TroikiCategory != nil {
			in.Priority = PriorityForCategory(*p.TroikiCategory)
		}
	}
	baseLabels, err := s.baseLabels(ctx, in, project, explicitLabels)
	if err != nil {
		return nil, err
	}
	t, err := s.tasks.Create(ctx, in)
	if err != nil {
		logRepoErr(ctx, op+": create task", err)
		return nil, err
	}
	finalIDs, err := s.autoLabels.Apply(ctx, in.Title, nil, &baseLabels, removedAutoLabels)
	if err != nil {
		// UnknownLabelError is a business-rule rejection from the user's
		// explicit label set; everything else is unexpected.
		if _, ok := err.(*UnknownLabelError); ok {
			log.WarnContext(ctx, op+": unknown label", slog.Int64("task_id", t.ID), slog.String("err", err.Error()))
		} else {
			log.ErrorContext(ctx, op+": apply labels", slog.Int64("task_id", t.ID), slog.String("err", err.Error()))
		}
		return nil, err
	}
	if len(finalIDs) > 0 {
		if err := s.taskLabels.SetForTask(ctx, t.ID, finalIDs); err != nil {
			logRepoErr(ctx, op+": set labels", err, slog.Int64("task_id", t.ID))
			return nil, err
		}
		out, err := s.tasks.Get(ctx, t.ID)
		if err != nil {
			logRepoErr(ctx, op+": refetch", err, slog.Int64("task_id", t.ID))
			return nil, err
		}
		log.InfoContext(ctx, "task created", slog.String("op", op), slog.Int64("task_id", t.ID))
		s.notifyCreated(ctx, out)
		return out, nil
	}
	log.InfoContext(ctx, "task created", slog.String("op", op), slog.Int64("task_id", t.ID))
	s.notifyCreated(ctx, t)
	return t, nil
}

// baseLabels returns the label names the task starts from. An explicit slice,
// including an empty one, is used as given. Otherwise a subtask inherits its
// parent's labels and any other task inherits its project's labels; a parent
// without labels leaves the subtask without inherited labels.
func (s *TaskService) baseLabels(ctx context.Context, in repo.CreateTask, project *model.Project, explicit []string) ([]string, error) {
	if explicit != nil {
		return explicit, nil
	}
	if in.ParentID != nil {
		parent, err := s.tasks.Get(ctx, *in.ParentID)
		if err != nil {
			logRepoErr(ctx, "service.TaskService.Create: get parent", err, slog.Int64("parent_id", *in.ParentID))
			return nil, err
		}
		return labelNames(parent.Labels), nil
	}
	if project != nil {
		return labelNames(project.Labels), nil
	}
	return nil, nil
}

// PatchLabels applies label changes to an existing task.
// It re-evaluates auto-labels against newTitle and merges with the explicit / current label set.
func (s *TaskService) PatchLabels(ctx context.Context, task *model.Task, newTitle string, explicitLabels *[]string, removedAutoLabels []string) error {
	const op = "service.TaskService.PatchLabels"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", task.ID))
	currentIDs := make([]int64, len(task.Labels))
	for i, l := range task.Labels {
		currentIDs[i] = l.ID
	}
	finalIDs, err := s.autoLabels.Apply(ctx, newTitle, currentIDs, explicitLabels, removedAutoLabels)
	if err != nil {
		if _, ok := err.(*UnknownLabelError); ok {
			log.WarnContext(ctx, op+": unknown label", slog.Int64("task_id", task.ID), slog.String("err", err.Error()))
		} else {
			log.ErrorContext(ctx, op+": apply labels", slog.Int64("task_id", task.ID), slog.String("err", err.Error()))
		}
		return err
	}
	if err := s.taskLabels.SetForTask(ctx, task.ID, finalIDs); err != nil {
		log.ErrorContext(ctx, op+": set labels", slog.Int64("task_id", task.ID), slog.String("err", err.Error()))
		return err
	}
	return nil
}
