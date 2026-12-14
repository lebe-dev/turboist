package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// TemplateService instantiates task templates into a project. Plain template
// CRUD has no cross-repo invariants and is served directly from TemplateRepo by
// the handler; only instantiation lives here because it spawns tasks (and must
// go through TaskService for auto-labels, troiki coercion, and placement).
type TemplateService struct {
	templates *repo.TemplateRepo
	projects  *repo.ProjectRepo
	tasks     *TaskService
}

func NewTemplateService(templates *repo.TemplateRepo, projects *repo.ProjectRepo, tasks *TaskService) *TemplateService {
	return &TemplateService{templates: templates, projects: projects, tasks: tasks}
}

// ErrTemplateNotFound, ErrProjectNotFound and ErrParentNotFound are returned by
// Instantiate so the handler can map them to 404 without depending on repo
// error identity. ErrParentInbox and ErrParentProjectMismatch describe a parent
// that cannot take the template's tasks.
var (
	ErrTemplateNotFound      = errors.New("template not found")
	ErrProjectNotFound       = errors.New("project not found")
	ErrParentNotFound        = errors.New("parent task not found")
	ErrParentInbox           = errors.New("parent task is in inbox")
	ErrParentProjectMismatch = errors.New("parent task is not in the requested project")
)

// InstantiateResult is the outcome of creating tasks from a template: the root
// task plus its created subtasks (in order).
type InstantiateResult struct {
	Root     *model.Task
	Subtasks []model.Task
}

// Instantiate creates the template's root task and then each subtask under it.
// The root lands in projectID, or, when parentID names a task, under that task
// with the parent's placement. It is best-effort and not transactional across
// tasks: a subtask failure surfaces an error but does not roll back the root or
// already-created siblings (mirrors GroupService semantics).
func (s *TemplateService) Instantiate(ctx context.Context, templateID, projectID int64, parentID *int64) (*InstantiateResult, error) {
	const op = "service.templates.Instantiate"

	tmpl, err := s.templates.Get(ctx, templateID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrTemplateNotFound
		}
		return nil, err
	}

	rootPlacement, err := s.rootPlacement(ctx, projectID, parentID)
	if err != nil {
		return nil, err
	}

	root, err := s.tasks.Create(ctx, repo.CreateTask{
		Placement:   rootPlacement,
		Title:       tmpl.Name,
		Description: tmpl.Description,
		Priority:    tmpl.Priority,
		DayPart:     tmpl.DayPart,
	}, labelNames(tmpl.Labels), nil)
	if err != nil {
		return nil, err
	}

	out := &InstantiateResult{Root: root, Subtasks: make([]model.Task, 0, len(tmpl.Subtasks))}
	for _, st := range tmpl.Subtasks {
		sub, err := s.tasks.Create(ctx, repo.CreateTask{
			Placement: repo.Placement{
				ContextID: root.ContextID,
				ProjectID: root.ProjectID,
				SectionID: root.SectionID,
				ParentID:  &root.ID,
			},
			Title:       st.Title,
			Description: st.Description,
			Priority:    st.Priority,
			DayPart:     st.DayPart,
		}, labelNames(st.Labels), nil)
		if err != nil {
			logging.FromContext(ctx).ErrorContext(ctx, op+": subtask create failed",
				slog.String("op", op), slog.Int64("template_id", templateID),
				slog.Int64("root_id", root.ID), slog.String("err", err.Error()))
			return out, err
		}
		out.Subtasks = append(out.Subtasks, *sub)
	}
	return out, nil
}

// rootPlacement resolves where the template's root task goes. A parent task
// places it exactly where the parent is; otherwise it becomes a top-level task
// in the project.
func (s *TemplateService) rootPlacement(ctx context.Context, projectID int64, parentID *int64) (repo.Placement, error) {
	if parentID == nil {
		proj, err := s.projects.Get(ctx, projectID)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return repo.Placement{}, ErrProjectNotFound
			}
			return repo.Placement{}, err
		}
		return repo.Placement{ContextID: &proj.ContextID, ProjectID: &proj.ID}, nil
	}

	parent, err := s.tasks.Get(ctx, *parentID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return repo.Placement{}, ErrParentNotFound
		}
		return repo.Placement{}, err
	}
	if parent.InboxID != nil {
		return repo.Placement{}, ErrParentInbox
	}
	if projectID > 0 && (parent.ProjectID == nil || *parent.ProjectID != projectID) {
		return repo.Placement{}, ErrParentProjectMismatch
	}
	return repo.Placement{
		ContextID: parent.ContextID,
		ProjectID: parent.ProjectID,
		SectionID: parent.SectionID,
		ParentID:  &parent.ID,
	}, nil
}

func labelNames(labels []model.Label) []string {
	if len(labels) == 0 {
		// Non-nil empty slice: the caller supplied a label set explicitly, so
		// TaskService.Create must not inherit destination labels (auto-labels
		// still apply by title).
		return []string{}
	}
	names := make([]string, len(labels))
	for i, l := range labels {
		names[i] = l.Name
	}
	return names
}
