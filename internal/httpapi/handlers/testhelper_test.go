package handlers_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/config"
	"github.com/lebe-dev/turboist/internal/db"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/handlers"
	"github.com/lebe-dev/turboist/internal/mcpserver"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
	calendarsvc "github.com/lebe-dev/turboist/internal/service/calendar"
	"github.com/lebe-dev/turboist/internal/service/events"
	"github.com/lebe-dev/turboist/internal/service/inboxproc"
	"github.com/lebe-dev/turboist/internal/service/linktitle"
	passkeysvc "github.com/lebe-dev/turboist/internal/service/passkey"
	"github.com/valyala/fasthttp"
)

const testBaseURL = "http://test"

// apiEnv is the shared test environment for resource handler tests.
type apiEnv struct {
	app          *fiber.App
	db           *sql.DB
	jwt          *auth.JWTIssuer
	ctxs         *repo.ContextRepo
	labels       *repo.LabelRepo
	sections     *repo.ProjectSectionRepo
	projects     *repo.ProjectRepo
	tasks        *repo.TaskRepo
	templates    *repo.TemplateRepo
	apiTokens    *repo.APITokenRepo
	apiTokenSalt []byte
	sessions     *repo.SessionRepo
	calendarRepo *repo.CalendarRepo
	idempotency  *repo.IdempotencyRepo
	passkeys     *repo.WebAuthnRepo
	eventsHub    *events.Hub
	eventsTix    *events.TicketStore
	appSettings  *repo.AppSettingsRepo
	inboxProc    *repo.InboxProcessingRepo
	processor    *inboxproc.Processor
	previewFetch *previewFetcher
	mcp          *mcpserver.Handler
	projectLock  *service.ProjectLockService
}

// previewFetcher stands in for the direct fetcher the preview endpoint uses.
// Its function can be replaced per test; calls records the hosts it was asked
// to read.
type previewFetcher struct {
	mu    sync.Mutex
	calls []string
	fn    func(context.Context, *url.URL) (linktitle.Page, error)
}

func (f *previewFetcher) Fetch(ctx context.Context, u *url.URL) (linktitle.Page, error) {
	f.mu.Lock()
	f.calls = append(f.calls, u.String())
	fn := f.fn
	f.mu.Unlock()
	return fn(ctx, u)
}

func (f *previewFetcher) set(fn func(context.Context, *url.URL) (linktitle.Page, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fn = fn
}

func (f *previewFetcher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func setupAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	return buildAPIEnvWithConfig(t, makeTestConfig())
}

func buildAPIEnvWithConfig(t *testing.T, cfg *config.Config) *apiEnv {
	t.Helper()
	return buildAPIEnv(t, cfg, nil, true)
}

// buildAPIEnvWithInboxProcessing wires an enabled Inbox processor answering from
// llm. Its background loop is not running until startInboxLoop, so a test can
// seed the Inbox before the start-up pass sees it.
func buildAPIEnvWithInboxProcessing(t *testing.T, llm inboxproc.Classifier) *apiEnv {
	t.Helper()
	return buildAPIEnv(t, makeTestConfig(), llm, true)
}

func buildAPIEnv(t *testing.T, cfg *config.Config, inboxLLM inboxproc.Classifier, mcpEnabled bool) *apiEnv {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.RunMigrations(context.Background(), d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	issuer := auth.NewJWTIssuer([]byte("test-secret-key-32-bytes-padding!"))

	plabels := repo.NewProjectLabelsRepo(d)
	tlabels := repo.NewTaskLabelsRepo(d)
	trelations := repo.NewTaskRelationsRepo(d)

	ctxs := repo.NewContextRepo(d)
	lbls := repo.NewLabelRepo(d)
	secs := repo.NewProjectSectionRepo(d)
	projs := repo.NewProjectRepo(d, plabels)
	tasks := repo.NewTaskRepo(d, tlabels, trelations)
	templates := repo.NewTemplateRepo(d)
	users := repo.NewUserRepo(d)
	if _, err := users.Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	apiTokens := repo.NewAPITokenRepo(d)
	salt := []byte("test-api-token-salt-32-bytes-pad!")
	sessions := repo.NewSessionRepo(d)
	idempotency := repo.NewIdempotencyRepo(d)
	webauthnRepo := repo.NewWebAuthnRepo(d)

	hub := events.NewHub(slog.Default())
	t.Cleanup(hub.Close)
	tix := events.NewTicketStore()

	deps := httpapi.Deps{
		JWTIssuer:       issuer,
		UserRepo:        users,
		APITokenRepo:    apiTokens,
		APITokenSalt:    salt,
		EventsHub:       hub,
		IdempotencyRepo: idempotency,
		PasskeyRepo:     webauthnRepo,
	}
	app := httpapi.NewApp(deps)

	eventsHandler := handlers.NewEventsHandler(hub, tix)
	eventsHandler.RegisterPublic(app)

	api := httpapi.RegisterRoutes(app, deps)
	handlers.RegisterOpenAPI(api, "")
	eventsHandler.Register(api)

	pinSvc := service.NewPinService(tasks, projs, users)
	appSettings := repo.NewAppSettingsRepo(d)
	autoLabelsSvc := service.NewAutoLabelsService(lbls, appSettings)
	todayLockSvc := service.NewTodayLockService(users, tasks, cfg.Location)
	weekLockSvc := service.NewWeekLockService(users, tasks, cfg.Location)
	projectLockSvc := service.NewProjectLockService(projs, cfg.Location)
	taskSvc := service.NewTaskService(tasks, projs, tlabels, autoLabelsSvc).WithTodayLock(todayLockSvc).WithWeekLock(weekLockSvc).WithProjectLock(projectLockSvc)
	completeSvc := service.NewCompleteService(tasks, projs, users, trelations).WithTodayLock(todayLockSvc).WithWeekLock(weekLockSvc).WithProjectLock(projectLockSvc)
	moveSvc := service.NewMoveService(tasks, projs).WithTodayLock(todayLockSvc).WithWeekLock(weekLockSvc).WithProjectLock(projectLockSvc)
	groupSvc := service.NewGroupService(taskSvc, moveSvc, tasks, tlabels)
	planSvc := service.NewPlanService(tasks, ctxs, cfg.Weekly.Limit, cfg.Backlog.Limit).WithWeekLock(weekLockSvc).WithProjectLock(projectLockSvc)
	searchRepo := repo.NewSearchRepo(tasks, projs)
	handlers.NewContextHandler(ctxs, projs, tasks, taskSvc, testBaseURL).Register(api.Group("/contexts"))
	handlers.NewLabelHandler(lbls, projs, tasks, cfg, testBaseURL).Register(api.Group("/labels"))
	templateSvc := service.NewTemplateService(templates, projs, taskSvc)
	handlers.NewTemplateHandler(templates, tasks, projs, templateSvc, testBaseURL).Register(api.Group("/task-templates"))
	handlers.NewSectionHandler(secs, projs, tasks, taskSvc, testBaseURL).Register(api.Group("/sections"))
	handlers.NewProjectHandler(projs, secs, tasks, taskSvc, lbls, ctxs, pinSvc, testBaseURL).WithLocation(cfg.Location).WithProjectLock(projectLockSvc).Register(api)
	handlers.NewInboxHandler(tasks, taskSvc, cfg, testBaseURL).Register(api.Group("/inbox"))
	handlers.NewTaskBulkHandler(tasks, projs, completeSvc, moveSvc, groupSvc, taskSvc, testBaseURL).Register(api)
	troikiSvc := service.NewTroikiService(tasks, projs, users)
	handlers.NewTaskViewHandler(tasks, users, troikiSvc, cfg, testBaseURL).Register(api)
	handlers.NewTaskActionHandler(tasks, projs, completeSvc, planSvc, pinSvc, moveSvc, testBaseURL).Register(api)
	handlers.NewTroikiHandler(troikiSvc, projs, testBaseURL).Register(api)
	handlers.NewTaskRelationHandler(tasks, projs, trelations, service.NewRelationService(tasks, trelations), testBaseURL).Register(api)
	handlers.NewTaskHandler(tasks, projs, taskSvc, testBaseURL).Register(api)
	handlers.NewSearchHandler(searchRepo, testBaseURL).Register(api)
	harpoonSvc := service.NewHarpoonService(users, tasks, projs)
	handlers.NewMetaHandler(cfg, false, inboxLLM != nil, mcpEnabled, ctxs, projs, lbls, tasks, users, appSettings, templates, troikiSvc, harpoonSvc, testBaseURL).Register(api)
	handlers.NewSettingsHandler(users).Register(api)
	handlers.NewHarpoonHandler(harpoonSvc, tasks, projs).Register(api)
	handlers.NewTodayLockHandler(todayLockSvc).Register(api)
	handlers.NewWeekLockHandler(weekLockSvc).Register(api)
	handlers.NewAppSettingsHandler(appSettings, lbls, projs, handlers.PlanLimitsOf(cfg)).Register(api)
	previewFetch := &previewFetcher{fn: func(context.Context, *url.URL) (linktitle.Page, error) {
		return linktitle.Page{Title: "Preview title", Description: "Preview summary"}, nil
	}}
	handlers.NewLinkPreviewHandler(appSettings, users, previewFetch).
		WithTimeout(200 * time.Millisecond).
		Register(api)
	inboxProc := repo.NewInboxProcessingRepo(d, tlabels)
	processor := inboxproc.NewProcessor(inboxproc.Config{
		Enabled:    inboxLLM != nil,
		Interval:   time.Hour,
		APIURL:     "https://openrouter.ai/api/v1",
		Model:      "test/model",
		BatchLimit: 10,
		Timeout:    time.Second,
	}, inboxLLM, inboxproc.Deps{
		Tasks: tasks, TaskLabels: tlabels, State: inboxProc, Contexts: ctxs, Projects: projs, Labels: lbls,
		AppSettings: appSettings, Users: users, Move: moveSvc, TodayLock: todayLockSvc, WeekLock: weekLockSvc, ProjectLock: projectLockSvc, Hub: hub, Location: cfg.Location, Log: slog.Default(),
	})
	handlers.NewInboxProcessingHandler(processor, inboxProc, appSettings, testBaseURL, handlers.PlanLimitsOf(cfg)).Register(api)
	handlers.NewStateHandler(users).Register(api)
	handlers.NewSyncHandler(repo.NewChangeLogRepo(d), testBaseURL, handlers.PlanLimitsOf(cfg)).Register(api.Group("/sync"))
	handlers.NewAPITokensHandler(apiTokens, salt).WithProjectRepo(projs).
		Register(api.Group("/api-tokens", httpapi.RequireJWTAuth()))
	handlers.NewSessionsHandler(sessions).
		Register(api.Group("/sessions", httpapi.RequireJWTAuth()))
	handlers.NewPasskeysHandler(newTestPasskeyService(t, webauthnRepo, users)).
		Register(api.Group("/passkeys", httpapi.RequireJWTAuth()))
	handlers.NewBackupHandler(service.NewBackupService(d)).
		Register(api.Group("", httpapi.RequireJWTAuth()))

	calendarRepo := repo.NewCalendarRepo(d)
	calendarSvc := calendarsvc.NewService(calendarRepo, users, testBaseURL, "test-token-key-32bytes-padding!!", 2*time.Minute, slog.Default())
	calendarHandler := handlers.NewCalendarHandler(calendarSvc, calendarRepo, users, testBaseURL, slog.Default())
	calendarHandler.RegisterPublic(app)
	calendarHandler.Register(api.Group("/calendars"))

	catalog := testMCPCatalog(t)
	var mcpHandler *mcpserver.Handler
	if mcpEnabled {
		var apiHandler fasthttp.RequestHandler
		dispatcher := mcpserver.NewDispatcher(catalog, func() fasthttp.RequestHandler { return apiHandler })
		mcpHandler = mcpserver.NewHandler(catalog, dispatcher)
		handlers.MountMCP(app, deps, mcpHandler)
		apiHandler = app.Handler()
	}

	return &apiEnv{
		app:          app,
		db:           d,
		jwt:          issuer,
		ctxs:         ctxs,
		labels:       lbls,
		sections:     secs,
		projects:     projs,
		tasks:        tasks,
		templates:    templates,
		apiTokens:    apiTokens,
		apiTokenSalt: salt,
		sessions:     sessions,
		calendarRepo: calendarRepo,
		idempotency:  idempotency,
		passkeys:     webauthnRepo,
		eventsHub:    hub,
		projectLock:  projectLockSvc,
		eventsTix:    tix,
		appSettings:  appSettings,
		inboxProc:    inboxProc,
		processor:    processor,
		previewFetch: previewFetch,
		mcp:          mcpHandler,
	}
}

// testMCPCatalog builds the tool catalog once for the whole test binary: it is
// immutable, and rebuilding it for every fixture would only slow the suite.
var (
	testMCPCatalogOnce sync.Once
	testMCPCatalogVal  *mcpserver.Catalog
	testMCPCatalogErr  error
)

func testMCPCatalog(t *testing.T) *mcpserver.Catalog {
	t.Helper()
	testMCPCatalogOnce.Do(func() {
		testMCPCatalogVal, testMCPCatalogErr = mcpserver.BuildCatalog(handlers.Operations())
	})
	if testMCPCatalogErr != nil {
		t.Fatalf("build mcp catalog: %v", testMCPCatalogErr)
	}
	return testMCPCatalogVal
}

// newTestPasskeyService builds the WebAuthn service the wired app uses. The RP
// ID must be a real domain (testBaseURL's "test" host is not), so tests pin it
// to localhost — the ceremony shapes under test do not depend on the value.
func newTestPasskeyService(t *testing.T, creds *repo.WebAuthnRepo, users *repo.UserRepo) *passkeysvc.Service {
	t.Helper()
	svc, err := passkeysvc.NewService(passkeysvc.Config{
		RPID:          "localhost",
		RPDisplayName: "Turboist",
		Origins:       []string{"http://localhost", testBaseURL},
	}, creds, users)
	if err != nil {
		t.Fatalf("passkey service: %v", err)
	}
	return svc
}

// startInboxLoop runs the processor's background loop until the test ends.
func startInboxLoop(t *testing.T, e *apiEnv) {
	t.Helper()
	runCtx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		e.processor.Run(runCtx)
		close(stopped)
	}()
	// Registered after the DB close, so it runs first: the loop is gone before
	// its database is.
	t.Cleanup(func() {
		stop()
		<-stopped
	})
}

func (e *apiEnv) token(t *testing.T) string {
	t.Helper()
	tok, _, err := e.jwt.Issue(1, 1)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return tok
}

func (e *apiEnv) authedReq(t *testing.T, method, url string, body any) *http.Request {
	t.Helper()
	var buf *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewBuffer(b)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, url, buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.token(t))
	return req
}

// setMaxPinned patches the pinned caps through the real PATCH /settings
// endpoint, so a test exercises the same path the Settings UI uses.
func setMaxPinned(t *testing.T, e *apiEnv, patch map[string]int) {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch, "/api/v1/settings", patch))
	if resp.StatusCode != 200 {
		t.Fatalf("patch settings: got %d; body: %s", resp.StatusCode, body)
	}
}

func makeTestConfig() *config.Config {
	loc, _ := time.LoadLocation("UTC")
	return &config.Config{
		Timezone: "UTC",
		Weekly:   config.WeeklyConfig{Limit: 7},
		Backlog:  config.BacklogConfig{Limit: 100},
		Inbox: config.InboxConfig{
			WarnThreshold: 5,
			OverflowTask:  config.OverflowTask{Title: "Clear inbox", Priority: "high"},
		},
		DayParts: map[string]config.DayPart{
			"morning": {Start: 6, End: 12},
		},
		Location: loc,
	}
}
