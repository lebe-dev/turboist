package handlers

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// APITokensHandler manages long-lived API tokens for external integrations.
//
//	POST   /api/v1/api-tokens      -> create a token; plaintext value returned only here
//	GET    /api/v1/api-tokens      -> list user's tokens (metadata only)
//	DELETE /api/v1/api-tokens/:id  -> revoke a token
//
// All routes require a JWT session; API-token authentication is rejected by
// the RequireJWTAuth middleware applied to the subgroup in main.go.
type APITokensHandler struct {
	repo     *repo.APITokenRepo
	projects *repo.ProjectRepo
	salt     []byte
}

func NewAPITokensHandler(r *repo.APITokenRepo, salt []byte) *APITokensHandler {
	return &APITokensHandler{repo: r, salt: salt}
}

// WithProjectRepo configures the project repository used to verify project IDs
// when creating a project-scoped API token.
func (h *APITokensHandler) WithProjectRepo(projects *repo.ProjectRepo) *APITokensHandler {
	h.projects = projects
	return h
}

func (h *APITokensHandler) Register(r fiber.Router) {
	r.Post("/", h.create)
	r.Get("/", h.list)
	r.Delete("/:id", h.delete)
}

const apiTokenNameMaxLen = 64

const (
	opAPITokenCreate = "handler.APIToken.Create"
	opAPITokenDelete = "handler.APIToken.Delete"
)

type apiTokenResp struct {
	ID               int64                  `json:"id"`
	Name             string                 `json:"name"`
	Scopes           []string               `json:"scopes"`
	ProjectScopeMode model.ProjectScopeMode `json:"projectScopeMode"`
	ProjectType      *model.ProjectType     `json:"projectType"`
	ProjectIDs       []int64                `json:"projectIds"`
	CreatedAt        string                 `json:"createdAt"`
}

type apiTokenCreateResp struct {
	ID               int64                  `json:"id"`
	Name             string                 `json:"name"`
	Scopes           []string               `json:"scopes"`
	ProjectScopeMode model.ProjectScopeMode `json:"projectScopeMode"`
	ProjectType      *model.ProjectType     `json:"projectType"`
	ProjectIDs       []int64                `json:"projectIds"`
	Token            string                 `json:"token"`
	CreatedAt        string                 `json:"createdAt"`
}

type apiTokenCreateReq struct {
	Name             string                 `json:"name"`
	Scopes           []string               `json:"scopes"`
	ProjectScopeMode model.ProjectScopeMode `json:"projectScopeMode"`
	ProjectType      *model.ProjectType     `json:"projectType"`
	ProjectIDs       []int64                `json:"projectIds"`
}

func normalizeProjectScopeResponse(ps model.ProjectScope) (model.ProjectScopeMode, *model.ProjectType, []int64) {
	mode := ps.Mode
	if mode == "" {
		mode = model.ProjectScopeAll
	}
	ids := ps.ProjectIDs
	if ids == nil {
		ids = []int64{}
	}
	return mode, ps.ProjectType, ids
}

func toAPITokenResp(t *model.APIToken) apiTokenResp {
	mode, projectType, projectIDs := normalizeProjectScopeResponse(t.ProjectScope)
	return apiTokenResp{
		ID:               t.ID,
		Name:             t.Name,
		Scopes:           t.Scopes,
		ProjectScopeMode: mode,
		ProjectType:      projectType,
		ProjectIDs:       projectIDs,
		CreatedAt:        model.FormatUTC(t.CreatedAt),
	}
}

func (h *APITokensHandler) create(c fiber.Ctx) error {
	userID := httpapi.GetUserID(c)
	if userID == 0 {
		return httpapi.ErrAuthInvalid(msgMissingAuthClaims)
	}
	logEntry(c, opAPITokenCreate, slog.Int64("user_id", userID))
	var req apiTokenCreateReq
	if err := c.Bind().JSON(&req); err != nil {
		logValidation(c, opAPITokenCreate, "invalid JSON")
		return httpapi.ErrValidation("invalid JSON")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		logValidation(c, opAPITokenCreate, "name required")
		return httpapi.ErrValidation("name is required")
	}
	if len(name) > apiTokenNameMaxLen {
		logValidation(c, opAPITokenCreate, "name too long", slog.Int("len", len(name)))
		return httpapi.ErrValidation("name is too long")
	}
	if err := auth.ValidateScopes(req.Scopes); err != nil {
		logValidation(c, opAPITokenCreate, "invalid scopes", slog.String("err", err.Error()))
		return httpapi.ErrUnprocessable(err.Error())
	}
	scope, err := auth.ValidateProjectScope(req.ProjectScopeMode, req.ProjectType, req.ProjectIDs)
	if err != nil {
		logValidation(c, opAPITokenCreate, "invalid project scope", slog.String("err", err.Error()))
		return httpapi.ErrUnprocessable(err.Error())
	}
	if scope.Mode == model.ProjectScopeProjects && h.projects != nil {
		for _, pid := range scope.ProjectIDs {
			if _, err := h.projects.Get(c.Context(), pid); err != nil {
				if errors.Is(err, repo.ErrNotFound) {
					logValidation(c, opAPITokenCreate, "unknown project id", slog.Int64("project_id", pid))
					return httpapi.ErrUnprocessable("unknown project_id")
				}
				return httpapi.ErrInternal("check project existence").WithCause(err)
			}
		}
	}

	plain, err := auth.GenerateAPIToken()
	if err != nil {
		return httpapi.ErrInternal("generate token").WithCause(err)
	}
	hash := auth.HashAPIToken(plain, h.salt)
	created, err := h.repo.CreateWithProjectScope(c.Context(), userID, name, hash, req.Scopes, scope)
	if err != nil {
		if errors.Is(err, repo.ErrConflict) {
			return httpapi.ErrConflict("token already exists")
		}
		return httpapi.ErrInternal("create api token").WithCause(err)
	}
	// Never log the plaintext token value - only the row id.
	logMutation(c, opAPITokenCreate,
		slog.Int64("token_id", created.ID),
		slog.Int64("user_id", userID),
		slog.String("name", created.Name),
	)
	mode, projectType, projectIDs := normalizeProjectScopeResponse(created.ProjectScope)
	return c.Status(fiber.StatusCreated).JSON(apiTokenCreateResp{
		ID:               created.ID,
		Name:             created.Name,
		Scopes:           created.Scopes,
		ProjectScopeMode: mode,
		ProjectType:      projectType,
		ProjectIDs:       projectIDs,
		Token:            plain,
		CreatedAt:        model.FormatUTC(created.CreatedAt),
	})
}

func (h *APITokensHandler) list(c fiber.Ctx) error {
	userID := httpapi.GetUserID(c)
	if userID == 0 {
		return httpapi.ErrAuthInvalid(msgMissingAuthClaims)
	}
	tokens, err := h.repo.ListByUser(c.Context(), userID)
	if err != nil {
		return httpapi.ErrInternal("list api tokens").WithCause(err)
	}
	out := make([]apiTokenResp, 0, len(tokens))
	for i := range tokens {
		out = append(out, toAPITokenResp(&tokens[i]))
	}
	return c.JSON(out)
}

func (h *APITokensHandler) delete(c fiber.Ctx) error {
	userID := httpapi.GetUserID(c)
	if userID == 0 {
		return httpapi.ErrAuthInvalid(msgMissingAuthClaims)
	}
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		logValidation(c, opAPITokenDelete, "invalid id")
		return httpapi.ErrValidation("invalid id")
	}
	logEntry(c, opAPITokenDelete, slog.Int64("token_id", id), slog.Int64("user_id", userID))
	if err := h.repo.Delete(c.Context(), id, userID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return httpapi.ErrNotFound("api token not found")
		}
		return httpapi.ErrInternal("delete api token").WithCause(err)
	}
	logMutation(c, opAPITokenDelete, slog.Int64("token_id", id), slog.Int64("user_id", userID))
	return c.SendStatus(fiber.StatusNoContent)
}
