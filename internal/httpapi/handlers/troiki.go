package handlers

import (
	"errors"
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
)

const (
	opTroikiSetCategory = "handler.Troiki.SetCategory"
	msgTroikiView       = "troiki view"
)

// TroikiHandler exposes the Troiki view, start, and category-assignment endpoints.
type TroikiHandler struct {
	svc      *service.TroikiService
	projects *repo.ProjectRepo
	baseURL  string
}

func NewTroikiHandler(svc *service.TroikiService, projects *repo.ProjectRepo, baseURL string) *TroikiHandler {
	return &TroikiHandler{svc: svc, projects: projects, baseURL: baseURL}
}

// Register wires routes onto the authenticated /api/v1 group.
func (h *TroikiHandler) Register(r fiber.Router) {
	unrestricted := httpapi.RequireUnrestrictedProjectScope()
	r.Get("/troiki", httpapi.RequireScope("troiki:read"), h.view)
	r.Post("/troiki/start", unrestricted, httpapi.RequireScope("troiki:write"), h.start)
	r.Post("/troiki/reset", unrestricted, httpapi.RequireScope("troiki:write"), h.reset)
	r.Post("/projects/:id/troiki", httpapi.RequireScope("projects:write"), h.setProjectCategory)
}

type troikiProjectDTO struct {
	dto.ProjectDTO
	Tasks []dto.TaskDTO `json:"tasks"`
}

type troikiSlotDTO struct {
	Capacity int                `json:"capacity"`
	Projects []troikiProjectDTO `json:"projects"`
}

type troikiViewDTO struct {
	Important troikiSlotDTO `json:"important"`
	Medium    troikiSlotDTO `json:"medium"`
	Rest      troikiSlotDTO `json:"rest"`
	Started   bool          `json:"started"`
}

func (h *TroikiHandler) toSlot(s service.TroikiSlotProject) troikiSlotDTO {
	projects := make([]troikiProjectDTO, len(s.Projects))
	for i, p := range s.Projects {
		tasks := s.Tasks[p.ID]
		taskDTOs := make([]dto.TaskDTO, len(tasks))
		for j, t := range tasks {
			taskDTOs[j] = dto.TaskFromModel(t, h.baseURL)
		}
		projects[i] = troikiProjectDTO{
			ProjectDTO: dto.ProjectFromModel(p),
			Tasks:      taskDTOs,
		}
	}
	return troikiSlotDTO{Capacity: s.Capacity, Projects: projects}
}

func (h *TroikiHandler) renderView(v service.TroikiView) troikiViewDTO {
	return troikiViewDTO{
		Important: h.toSlot(v.Important),
		Medium:    h.toSlot(v.Medium),
		Rest:      h.toSlot(v.Rest),
		Started:   v.Started,
	}
}

// RenderTroikiView formats a service.TroikiView using the given baseURL for
// task attachment links. Shared with MetaHandler so /api/v1/config can embed
// the troiki view without re-fetching it through a separate endpoint.
func RenderTroikiView(v service.TroikiView, baseURL string) any {
	h := &TroikiHandler{baseURL: baseURL}
	return h.renderView(v)
}

func (h *TroikiHandler) view(c fiber.Ctx) error {
	v, err := h.svc.View(c.Context())
	if err != nil {
		return httpapi.ErrInternal(msgTroikiView).WithCause(err)
	}
	return c.JSON(h.renderView(v))
}

func (h *TroikiHandler) start(c fiber.Ctx) error {
	logEntry(c, "handler.Troiki.Start")
	if err := h.svc.Start(c.Context()); err != nil {
		return httpapi.ErrInternal("troiki start").WithCause(err)
	}
	v, err := h.svc.View(c.Context())
	if err != nil {
		return httpapi.ErrInternal(msgTroikiView).WithCause(err)
	}
	logMutation(c, "handler.Troiki.Start")
	return c.JSON(h.renderView(v))
}

func (h *TroikiHandler) reset(c fiber.Ctx) error {
	logEntry(c, "handler.Troiki.Reset")
	if err := h.svc.Reset(c.Context()); err != nil {
		return httpapi.ErrInternal("troiki reset").WithCause(err)
	}
	v, err := h.svc.View(c.Context())
	if err != nil {
		return httpapi.ErrInternal(msgTroikiView).WithCause(err)
	}
	logMutation(c, "handler.Troiki.Reset")
	return c.JSON(h.renderView(v))
}

// SetTroikiCategoryRequest is the body for POST /projects/:id/troiki.
// `category` is one of "important", "medium", "rest", or null to clear.
type SetTroikiCategoryRequest struct {
	Category *string `json:"category"`
}

func (h *TroikiHandler) setProjectCategory(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	logEntry(c, opTroikiSetCategory, slog.Int64("project_id", id))
	if appErr := ensureProjectIDAllowed(c, h.projects, &id); appErr != nil {
		return appErr
	}
	var req SetTroikiCategoryRequest
	if err := c.Bind().JSON(&req); err != nil {
		logValidation(c, opTroikiSetCategory, "invalid body")
		return httpapi.ErrValidation("invalid request body")
	}
	var cat *model.TroikiCategory
	if req.Category != nil {
		v := model.TroikiCategory(*req.Category)
		if !v.IsValid() {
			logValidation(c, opTroikiSetCategory, "invalid category", slog.String("category", *req.Category))
			return httpapi.ErrValidation("invalid troiki category")
		}
		cat = &v
	}
	p, err := h.svc.SetCategory(c.Context(), id, cat)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return httpapi.ErrNotFound("project not found")
		}
		if errors.Is(err, service.ErrTroikiSlotFull) {
			return httpapi.ErrTroikiSlotFull("troiki slot is full")
		}
		if errors.Is(err, service.ErrTroikiInvalidProject) {
			return httpapi.ErrForbiddenPlacement("troiki category requires an open project")
		}
		return httpapi.ErrInternal("set troiki category").WithCause(err)
	}
	catStr := ""
	if cat != nil {
		catStr = string(*cat)
	}
	logMutation(c, opTroikiSetCategory, slog.Int64("project_id", id), slog.String("category", catStr))
	return c.JSON(dto.ProjectFromModel(*p))
}
