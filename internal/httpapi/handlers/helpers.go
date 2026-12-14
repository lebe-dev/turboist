package handlers

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
	rrule "github.com/teambition/rrule-go"
)

const (
	opTaskCreate           = "handler.Task.Create"
	msgProjectAccessDenied = "project access denied"
)

func ensureProjectAllowed(c fiber.Ctx, p *model.Project) *httpapi.AppError {
	scope := httpapi.GetProjectScope(c)
	if !scope.IsRestricted() {
		return nil
	}
	if p == nil || !scope.AllowsProject(p.ID, p.Type) {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	return nil
}

func ensureProjectIDAllowed(c fiber.Ctx, projects *repo.ProjectRepo, projectID *int64) *httpapi.AppError {
	scope := httpapi.GetProjectScope(c)
	if !scope.IsRestricted() {
		return nil
	}
	if projectID == nil || *projectID <= 0 {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	if scope.Mode == model.ProjectScopeProjects && !scope.AllowsProject(*projectID, "") {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	p, err := projects.Get(c.Context(), *projectID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return httpapi.ErrNotFound(msgProjectNotFound)
		}
		return httpapi.ErrInternal(msgGetProject).WithCause(err)
	}
	if !scope.AllowsProject(p.ID, p.Type) {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	return nil
}

func ensureTaskAllowed(c fiber.Ctx, projects *repo.ProjectRepo, t *model.Task) *httpapi.AppError {
	if !httpapi.GetProjectScope(c).IsRestricted() {
		return nil
	}
	if t == nil {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	return ensureProjectIDAllowed(c, projects, t.ProjectID)
}

func ensureTaskIDAllowed(c fiber.Ctx, tasks *repo.TaskRepo, projects *repo.ProjectRepo, taskID int64) (*model.Task, *httpapi.AppError) {
	t, err := tasks.Get(c.Context(), taskID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, httpapi.ErrNotFound(msgTaskNotFound)
		}
		return nil, httpapi.ErrInternal(msgGetTask).WithCause(err)
	}
	if appErr := ensureTaskAllowed(c, projects, t); appErr != nil {
		return nil, appErr
	}
	return t, nil
}

// logEntry emits a DEBUG record marking the start of a handler invocation.
// op should be "handler.<Domain>.<Action>" — used both as message and `op` attr.
func logEntry(c fiber.Ctx, op string, attrs ...any) {
	ctx := c.Context()
	args := append([]any{slog.String("op", op)}, attrs...)
	logging.FromContext(ctx).DebugContext(ctx, op, args...)
}

// logValidation emits a WARN record before returning a validation error.
func logValidation(c fiber.Ctx, op, reason string, attrs ...any) {
	ctx := c.Context()
	args := append([]any{slog.String("op", op), slog.String("reason", reason)}, attrs...)
	logging.FromContext(ctx).WarnContext(ctx, op+": validation failed", args...)
}

// logMutation emits an INFO record after a successful mutating handler.
func logMutation(c fiber.Ctx, op string, attrs ...any) {
	ctx := c.Context()
	args := append([]any{slog.String("op", op)}, attrs...)
	logging.FromContext(ctx).InfoContext(ctx, op+": ok", args...)
}

func parseID(c fiber.Ctx) (int64, error) {
	return parseNamedID(c, "id")
}

// parseNamedID parses any positive-integer path param, for routes that carry a
// second id (e.g. /tasks/:id/relations/:relationId).
func parseNamedID(c fiber.Ctx, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Params(name), 10, 64)
	if err != nil || id <= 0 {
		logValidation(c, "handler.parseID", "invalid "+name, slog.String("raw", c.Params(name)))
		return 0, httpapi.ErrValidation("invalid " + name)
	}
	return id, nil
}

// taskBlockedErr converts a service.TaskBlockedError into the typed 409 response,
// or returns nil when err is something else. Shared by the single-complete handler
// and the bulk mapper so a blocked task reads identically either way.
func taskBlockedErr(err error) *httpapi.AppError {
	var be *service.TaskBlockedError
	if !errors.As(err, &be) {
		return nil
	}
	return httpapi.ErrTaskBlocked("task is blocked by an incomplete task", be.BlockerIDs)
}

// todayLockedErr converts a service.TodayLockedError into the typed 409, or
// returns nil when err is something else. The central error handler maps a
// refusal that slipped through as an internal error too; naming it here keeps
// the log line a validation warning rather than a server error.
func todayLockedErr(c fiber.Ctx, op string, err error) *httpapi.AppError {
	var le *service.TodayLockedError
	if !errors.As(err, &le) {
		return nil
	}
	logValidation(c, op, "today is locked")
	return httpapi.ErrTodayLocked(model.FormatUTC(le.Until), le.ProjectID)
}

// weekLockedErr converts a service.WeekLockedError into the typed 409, or
// returns nil when err is something else.
func weekLockedErr(c fiber.Ctx, op string, err error) *httpapi.AppError {
	var le *service.WeekLockedError
	if !errors.As(err, &le) {
		return nil
	}
	logValidation(c, op, "week is locked")
	return httpapi.ErrWeekLocked(model.FormatUTC(le.Until), le.ProjectID)
}

// projectLockedErr converts a service.ProjectLockedError into the typed 409, or
// returns nil when err is something else.
func projectLockedErr(c fiber.Ctx, op string, err error) *httpapi.AppError {
	var le *service.ProjectLockedError
	if !errors.As(err, &le) {
		return nil
	}
	logValidation(c, op, "project is locked", slog.Int64("project_id", le.ProjectID))
	return httpapi.ErrProjectLocked(model.FormatUTC(le.Until), le.ProjectID)
}

var validNamedColors = map[string]struct{}{
	"red": {}, "orange": {}, "yellow": {}, "green": {},
	"teal": {}, "blue": {}, "purple": {}, "pink": {},
	"grey": {}, "brown": {},
}

func isValidColor(c string) bool {
	if _, ok := validNamedColors[c]; ok {
		return true
	}
	if len(c) == 7 && c[0] == '#' {
		for _, ch := range strings.ToLower(c[1:]) {
			if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
				return false
			}
		}
		return true
	}
	return false
}

func buildTaskCreate(req dto.CreateTaskRequest, placement repo.Placement) (repo.CreateTask, *httpapi.AppError) {
	priority := model.PriorityNone
	if req.Priority != "" {
		priority = model.Priority(req.Priority)
		if !priority.IsValid() {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid priority")
		}
	}
	dayPart := model.DayPartNone
	if req.DayPart != "" {
		dayPart = model.DayPart(req.DayPart)
		if !dayPart.IsValid() {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid dayPart")
		}
	}
	planState := model.PlanStateNone
	if req.PlanState != "" {
		planState = model.PlanState(req.PlanState)
		if !planState.IsValid() {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid planState")
		}
	}
	in := repo.CreateTask{
		Placement:   placement,
		Title:       req.Title,
		Description: req.Description,
		Priority:    priority,
		DayPart:     dayPart,
		PlanState:   planState,
	}
	if req.DueAt != nil {
		t, err := model.ParseUTC(*req.DueAt)
		if err != nil {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid dueAt format")
		}
		in.DueAt = &t
		in.DueHasTime = req.DueHasTime
	}
	if req.DeadlineAt != nil {
		t, err := model.ParseUTC(*req.DeadlineAt)
		if err != nil {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid deadlineAt format")
		}
		in.DeadlineAt = &t
		in.DeadlineHasTime = req.DeadlineHasTime
	}
	if req.RecurrenceRule != nil {
		if _, err := rrule.StrToRRule(*req.RecurrenceRule); err != nil {
			return repo.CreateTask{}, httpapi.ErrValidation("invalid recurrenceRule")
		}
	}
	in.RecurrenceRule = req.RecurrenceRule
	return in, nil
}

// doCreateTask is the shared task-creation flow used by container handlers.
func doCreateTask(c fiber.Ctx, svc *service.TaskService, placement repo.Placement, req dto.CreateTaskRequest, baseURL string) error {
	if httpapi.GetProjectScope(c).IsRestricted() && placement.ProjectID == nil {
		return httpapi.ErrForbidden(msgProjectAccessDenied)
	}
	in, appErr := buildTaskCreate(req, placement)
	if appErr != nil {
		logValidation(c, opTaskCreate, appErr.Message)
		return appErr
	}
	t, err := svc.Create(c.Context(), in, req.Labels, req.RemovedAutoLabels)
	if err != nil {
		if locked := projectLockedErr(c, opTaskCreate, err); locked != nil {
			return locked
		}
		if locked := todayLockedErr(c, opTaskCreate, err); locked != nil {
			return locked
		}
		if locked := weekLockedErr(c, opTaskCreate, err); locked != nil {
			return locked
		}
		var ule *service.UnknownLabelError
		if errors.As(err, &ule) {
			logValidation(c, opTaskCreate, "unknown label", slog.String("label", ule.Name))
			return httpapi.ErrValidation("unknown label: " + ule.Name)
		}
		if errors.Is(err, repo.ErrInvalidPlacement) {
			logValidation(c, opTaskCreate, "invalid placement")
			return httpapi.ErrForbiddenPlacement("invalid task placement")
		}
		return httpapi.ErrInternal("create task").WithCause(err)
	}
	logMutation(c, opTaskCreate, slog.Int64("task_id", t.ID))
	return c.Status(fiber.StatusCreated).JSON(dto.TaskFromModel(*t, baseURL))
}
