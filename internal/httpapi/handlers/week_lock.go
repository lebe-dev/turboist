package handlers

import (
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/service"
)

const (
	opWeekLock      = "handler.WeekLock.Lock"
	opWeekLockState = "handler.WeekLock.State"
)

// WeekLockHandler exposes the weekly focus lock endpoints.
//
//	POST /api/v1/week/lock -> starts the lock until the next Monday 00:00
//	GET  /api/v1/week/lock -> the running lock and the projects it allows
type WeekLockHandler struct {
	lock *service.WeekLockService
}

// NewWeekLockHandler constructs a WeekLockHandler.
func NewWeekLockHandler(lock *service.WeekLockService) *WeekLockHandler {
	return &WeekLockHandler{lock: lock}
}

// Register wires the route onto r (the /api/v1 group).
func (h *WeekLockHandler) Register(r fiber.Router) {
	r.Post("/week/lock", httpapi.RequireScope("settings:write"), h.lockWeek)
	r.Get("/week/lock", httpapi.RequireScope("settings:read"), h.lockState)
}

type weekLockStateResp struct {
	Active      bool    `json:"active"`
	LockedUntil *string `json:"lockedUntil"`
	ProjectIDs  []int64 `json:"projectIds"`
}

func (h *WeekLockHandler) lockState(c fiber.Ctx) error {
	logEntry(c, opWeekLockState)
	until, active, ids, err := h.lock.AllowedProjects(c.Context())
	if err != nil {
		return httpapi.ErrInternal("read week lock").WithCause(err)
	}
	resp := weekLockStateResp{Active: active, ProjectIDs: ids}
	if active {
		end := model.FormatUTC(until)
		resp.LockedUntil = &end
	}
	return c.JSON(resp)
}

type weekLockResp struct {
	LockedUntil string `json:"lockedUntil"`
}

func (h *WeekLockHandler) lockWeek(c fiber.Ctx) error {
	logEntry(c, opWeekLock)
	until, err := h.lock.Lock(c.Context())
	if err != nil {
		return httpapi.ErrInternal("lock week").WithCause(err)
	}
	logMutation(c, opWeekLock, slog.String("until", model.FormatUTC(until)))
	return c.JSON(weekLockResp{LockedUntil: model.FormatUTC(until)})
}
