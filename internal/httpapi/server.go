package httpapi

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/compress"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/config"
	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
	"github.com/lebe-dev/turboist/internal/service/events"
)

// Deps holds all dependencies injected into the HTTP layer.
type Deps struct {
	Log          *slog.Logger
	JWTIssuer    *auth.JWTIssuer
	UserRepo     *repo.UserRepo
	SessionRepo  *repo.SessionRepo
	APITokenRepo *repo.APITokenRepo
	APITokenSalt []byte
	IPLimiter    *auth.IPLimiter
	ContextRepo  *repo.ContextRepo
	LabelRepo    *repo.LabelRepo
	SectionRepo  *repo.ProjectSectionRepo
	ProjectRepo  *repo.ProjectRepo
	TaskRepo     *repo.TaskRepo
	PinService   *service.PinService
	BackupSvc    *service.BackupService
	Cfg          *config.Config
	BaseURL      string
	Version      string
	// EventsHub is optional. When set, the API group emits coarse change
	// notifications (see PublishMiddleware) so SSE subscribers can invalidate
	// stale views without polling.
	EventsHub *events.Hub

	// PasskeyRepo is optional. When set, GET /api/config reports whether any
	// passkey is registered so the login page can hide a button that would open
	// an empty platform picker.
	PasskeyRepo *repo.WebAuthnRepo

	// IdempotencyRepo is optional. When set, the API group installs
	// IdempotencyMiddleware so mutating requests carrying an Idempotency-Key
	// can be safely retried (replayed) without re-executing the handler.
	IdempotencyRepo *repo.IdempotencyRepo

	// SentryEnabled gates the SentryMiddleware (400 + 5xx + panic reporting); set
	// when the backend DSN is configured. SentryFrontendDSN and SentryEnvironment
	// are served to the browser via GET /api/config so the SPA can initialise
	// Sentry at runtime without baking the DSN into the static bundle.
	SentryEnabled     bool
	SentryFrontendDSN string
	SentryEnvironment string
}

// ErrorEnvelope is the body of every failed request.
type ErrorEnvelope struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail carries a machine-readable code and a human-readable message.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

// HealthResponse is the body of GET /healthz.
type HealthResponse struct {
	Status string `json:"status"`
}

// VersionResponse is the body of GET /version.
type VersionResponse struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
}

// PublicConfigResponse is the body of GET /api/config: what the SPA needs
// before anybody has signed in.
type PublicConfigResponse struct {
	Sentry       PublicSentryConfig       `json:"sentry"`
	Passkeys     PublicPasskeysConfig     `json:"passkeys"`
	Capabilities PublicCapabilitiesConfig `json:"capabilities"`
}

// PublicSentryConfig tells the SPA how to start Sentry; a blank DSN leaves it off.
type PublicSentryConfig struct {
	DSN         string `json:"dsn"`
	Environment string `json:"environment"`
}

// PublicPasskeysConfig tells the login page whether to offer passkey sign-in.
type PublicPasskeysConfig struct {
	Enabled   bool `json:"enabled"`
	Available bool `json:"available"`
}

// PublicCapabilitiesConfig advertises optional server features so a native
// client can check support before offering them. Boolean fields are additive:
// an absent field means the server predates the feature, and false means the
// feature is unavailable on this instance.
type PublicCapabilitiesConfig struct {
	DesktopSessions bool `json:"desktopSessions"`
	// LinkPreview advertises POST /api/v1/link-preview: a client may ask for the
	// title and description of a link before creating the task.
	LinkPreview bool `json:"linkPreview"`
}

// NewApp creates a Fiber app with the custom error handler and standard middleware.
// BodyLimit is bumped above Fiber's 4 MiB default so the backup restore endpoint
// can accept payloads up to the cap enforced by handlers.BackupHandler. Smaller
// caps are still enforced per-handler at the application layer.
func NewApp(deps Deps) *fiber.App {
	app := fiber.New(fiber.Config{
		ErrorHandler: makeErrorHandler(deps.Log),
		BodyLimit:    64 * 1024 * 1024,
	})
	app.Use(recover.New())
	app.Use(RequestIDMiddleware(deps.Log))
	if deps.SentryEnabled {
		app.Use(SentryMiddleware())
	}
	if deps.Log != nil {
		app.Use(AccessLogMiddleware(deps.Log))
	}
	app.Use(compress.New(compress.Config{
		Next:  skipCompression,
		Level: compress.LevelBestSpeed,
	}))
	return app
}

// Paths that bypass the compressor; see skipCompression.
const (
	eventStreamPath = "/api/v1/events"
	mcpPath         = "/api/mcp"
)

// skipCompression keeps streaming endpoints out of the compressor: compression
// buffers its output, so an SSE event or a Streamable HTTP MCP response would
// wait in the buffer instead of reaching the client as it is produced. Both
// endpoints are therefore excluded by exact path. Everything else - the JSON
// API and the SPA's assets - is compressed for clients that accept it. The SPA
// is used mostly from a phone, and a reverse proxy in front of the server cannot
// be relied on to do it (nginx compresses only text/html unless told otherwise).
// The fastest level is used: the bulk of the saving comes at any level, and
// these are dynamic responses compressed on every request.
func skipCompression(c fiber.Ctx) bool {
	path := c.Path()
	return path == eventStreamPath || path == mcpPath
}

// RegisterRoutes wires the public endpoints and returns the authenticated API
// group so callers (main.go, tests) can attach resource handlers without
// creating a circular import between httpapi and httpapi/handlers.
func RegisterRoutes(app *fiber.App, deps Deps) fiber.Router {
	app.Get("/healthz", func(c fiber.Ctx) error {
		return c.JSON(HealthResponse{Status: "ok"})
	})
	app.Get("/version", func(c fiber.Ctx) error {
		v := deps.Version
		if v == "" {
			v = "dev"
		}
		return c.JSON(VersionResponse{Version: v})
	})
	// Public runtime config for the SPA — must stay unauthenticated so the
	// browser can initialise Sentry before login. A blank dsn means the
	// frontend leaves Sentry disabled.
	app.Get("/api/config", func(c fiber.Ctx) error {
		passkeysAvailable := false
		if deps.PasskeyRepo != nil {
			n, err := deps.PasskeyRepo.CountAll(c.Context())
			if err != nil {
				return ErrInternal("count passkeys").WithCause(err)
			}
			passkeysAvailable = n > 0
		}
		return c.JSON(PublicConfigResponse{
			Sentry: PublicSentryConfig{
				DSN:         deps.SentryFrontendDSN,
				Environment: deps.SentryEnvironment,
			},
			Passkeys: PublicPasskeysConfig{
				Enabled:   deps.PasskeyRepo != nil,
				Available: passkeysAvailable,
			},
			Capabilities: PublicCapabilitiesConfig{
				DesktopSessions: true,
				LinkPreview:     true,
			},
		})
	})
	// Desktop clients relay browser error envelopes here because the webview
	// may only talk to its pinned origin; the server forwards them to Sentry.
	app.Post("/api/sentry-tunnel", sentryTunnelHandler(deps.SentryFrontendDSN))
	return app.Group(
		"/api/v1",
		SetupCheckMiddleware(deps.UserRepo),
		APIAuthMiddleware(deps.JWTIssuer, deps.APITokenRepo, deps.APITokenSalt),
		// Idempotency must sit after auth (it needs the resolved user id) and
		// before Publish so a replay short-circuits before any SSE is emitted.
		IdempotencyMiddleware(deps.IdempotencyRepo),
		PublishMiddleware(deps.EventsHub),
	)
}

// resolveAppError maps an error returned by a handler to the AppError the
// response is rendered from. Both the central error handler and the Sentry
// middleware go through it, so what is reported is what the client actually
// received: a refusal the API answers as a 4xx is never reported as a 500.
func resolveAppError(err error) *AppError {
	// The Today focus lock is asked deep inside services that many handlers call
	// and wrap as an internal error. A refusal is never a server fault, so
	// whichever path it came up through, it is answered as the lock's 409.
	var projectLocked *service.ProjectLockedError
	if errors.As(err, &projectLocked) {
		return ErrProjectLocked(model.FormatUTC(projectLocked.Until), projectLocked.ProjectID)
	}
	var locked *service.TodayLockedError
	if errors.As(err, &locked) {
		return ErrTodayLocked(model.FormatUTC(locked.Until), locked.ProjectID)
	}
	var weekLocked *service.WeekLockedError
	if errors.As(err, &weekLocked) {
		return ErrWeekLocked(model.FormatUTC(weekLocked.Until), weekLocked.ProjectID)
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		if appErr != nil {
			return appErr
		}
		// A typed nil *AppError is still a failed request, but it carries no
		// cause worth keeping (calling Error on it would panic).
		return &AppError{HTTPStatus: 500, Code: CodeInternalError, Message: "unexpected server error"}
	}
	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) && fiberErr != nil {
		code := CodeInternalError
		if fiberErr.Code == fiber.StatusNotFound {
			code = CodeNotFound
		}
		return &AppError{HTTPStatus: fiberErr.Code, Code: code, Message: fiberErr.Message}
	}
	return &AppError{
		HTTPStatus: 500,
		Code:       CodeInternalError,
		Message:    "unexpected server error",
		Internal:   err,
	}
}

func makeErrorHandler(log *slog.Logger) fiber.ErrorHandler {
	return func(c fiber.Ctx, err error) error {
		if err == nil {
			return nil
		}
		appErr := resolveAppError(err)
		ctx := c.Context()
		reqLog := logging.FromContext(ctx)
		if log != nil && appErr.HTTPStatus >= 500 && appErr.Internal != nil {
			reqLog.ErrorContext(ctx, "server error",
				slog.String("code", appErr.Code),
				slog.String("message", appErr.Message),
				slog.String("cause", appErr.Internal.Error()),
				slog.String("path", c.Path()),
				slog.String("method", c.Method()),
			)
		} else if log != nil && appErr.HTTPStatus >= 400 && appErr.HTTPStatus < 500 && !strings.HasPrefix(appErr.Code, "auth_") {
			attrs := []any{
				slog.String("code", appErr.Code),
				slog.String("message", appErr.Message),
				slog.Int("status", appErr.HTTPStatus),
				slog.String("path", c.Path()),
				slog.String("method", c.Method()),
			}
			if appErr.Internal != nil {
				attrs = append(attrs, slog.String("cause", appErr.Internal.Error()))
			}
			reqLog.DebugContext(ctx, "client error", attrs...)
		}
		return c.Status(appErr.HTTPStatus).JSON(ErrorEnvelope{
			Error: ErrorDetail{
				Code:    appErr.Code,
				Message: appErr.Message,
				Details: appErr.Details,
			},
		})
	}
}
