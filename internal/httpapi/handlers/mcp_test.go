package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/valyala/fasthttp"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/db"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/httpapi/handlers"
	"github.com/lebe-dev/turboist/internal/mcpserver"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service/events"
)

const mcpAccept = "application/json, text/event-stream"

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *jsonRPCError   `json:"error"`
}

type mcpToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func (r mcpToolResult) text(t *testing.T) string {
	t.Helper()
	if len(r.Content) == 0 {
		t.Fatal("tool result has no content")
	}
	return r.Content[0].Text
}

// mcpPost sends one JSON-RPC message to /api/mcp.
func mcpPost(t *testing.T, app *fiber.App, token string, payload any) (*http.Response, []byte) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal rpc request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", mcpAccept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return doReq(t, app, req)
}

func mcpRPC(t *testing.T, app *fiber.App, token string, id int, method string, params any) jsonRPCResponse {
	t.Helper()
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	resp, body := mcpPost(t, app, token, payload)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: got %d, want 200; body: %s", method, resp.StatusCode, body)
	}
	var out jsonRPCResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%s: parse response: %v; body: %s", method, err, body)
	}
	if out.Error != nil {
		t.Fatalf("%s: rpc error %d: %s", method, out.Error.Code, out.Error.Message)
	}
	return out
}

func mcpInitialize(t *testing.T, app *fiber.App, token string) jsonRPCResponse {
	t.Helper()
	return mcpRPC(t, app, token, 1, "initialize", map[string]any{
		"protocolVersion": "2025-06-18",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test-client", "version": "1"},
	})
}

func mcpToolNames(t *testing.T, app *fiber.App, token string) []string {
	t.Helper()
	out := mcpRPC(t, app, token, 2, "tools/list", nil)
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(out.Result, &list); err != nil {
		t.Fatalf("parse tools/list: %v", err)
	}
	names := make([]string, 0, len(list.Tools))
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func mcpCallTool(t *testing.T, app *fiber.App, token, name string, args map[string]any) mcpToolResult {
	t.Helper()
	params := map[string]any{"name": name}
	if args != nil {
		params["arguments"] = args
	}
	out := mcpRPC(t, app, token, 3, "tools/call", params)
	var result mcpToolResult
	if err := json.Unmarshal(out.Result, &result); err != nil {
		t.Fatalf("parse tools/call result: %v", err)
	}
	return result
}

type permissionsOutput struct {
	AuthMethod          string                 `json:"authMethod"`
	TokenName           string                 `json:"tokenName"`
	FullAccess          bool                   `json:"fullAccess"`
	GrantedScopes       []string               `json:"grantedScopes"`
	EffectiveScopes     []string               `json:"effectiveScopes"`
	ProjectScopeMode    model.ProjectScopeMode `json:"projectScopeMode"`
	ProjectType         *model.ProjectType     `json:"projectType"`
	ProjectIDs          []int64                `json:"projectIds"`
	AvailableToolsCount int                    `json:"availableToolsCount"`
}

func issueScopedAPIToken(t *testing.T, e *apiEnv, name string, scopes []string, projectScope model.ProjectScope) string {
	t.Helper()
	plain, err := auth.GenerateAPIToken()
	if err != nil {
		t.Fatalf("generate api token: %v", err)
	}
	hash := auth.HashAPIToken(plain, e.apiTokenSalt)
	if _, err := e.apiTokens.CreateWithProjectScope(context.Background(), 1, name, hash, scopes, projectScope); err != nil {
		t.Fatalf("create api token: %v", err)
	}
	return plain
}

func mcpPermissions(t *testing.T, app *fiber.App, token string) permissionsOutput {
	t.Helper()
	result := mcpCallTool(t, app, token, "get_token_permissions", nil)
	if result.IsError {
		t.Fatalf("get_token_permissions: isError, body: %s", result.text(t))
	}
	var out permissionsOutput
	if err := json.Unmarshal([]byte(result.text(t)), &out); err != nil {
		t.Fatalf("parse permissions: %v", err)
	}
	return out
}

func errorCode(t *testing.T, text string) string {
	t.Helper()
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &envelope); err != nil {
		t.Fatalf("parse error envelope %q: %v", text, err)
	}
	return envelope.Error.Code
}

// setupUnconfiguredMCPApp mounts /api/mcp on an instance that has no admin user.
func setupUnconfiguredMCPApp(t *testing.T) *fiber.App {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.RunMigrations(t.Context(), d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	deps := httpapi.Deps{
		JWTIssuer:    auth.NewJWTIssuer([]byte("test-secret-key-32-bytes-padding!")),
		UserRepo:     repo.NewUserRepo(d),
		APITokenRepo: repo.NewAPITokenRepo(d),
		APITokenSalt: []byte("test-api-token-salt-32-bytes-pad!"),
	}
	app := httpapi.NewApp(deps)

	var apiHandler fasthttp.RequestHandler
	catalog := testMCPCatalog(t)
	dispatcher := mcpserver.NewDispatcher(catalog, func() fasthttp.RequestHandler { return apiHandler })
	handlers.MountMCP(app, deps, mcpserver.NewHandler(catalog, dispatcher))
	apiHandler = app.Handler()
	return app
}

func TestMCP_SetupRequired(t *testing.T) {
	app := setupUnconfiguredMCPApp(t)

	resp, body := mcpPost(t, app, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test-client", "version": "1"},
		},
	})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status: got %d, want 503; body: %s", resp.StatusCode, body)
	}
	if code := errorCode(t, string(body)); code != httpapi.CodeSetupRequired {
		t.Errorf("code: got %q, want %q", code, httpapi.CodeSetupRequired)
	}
}

func TestMCP_RejectsMissingAndUnknownToken(t *testing.T) {
	e := setupAPIEnv(t)

	for name, token := range map[string]string{
		"missing": "",
		"unknown": "not-a-real-token",
	} {
		t.Run(name, func(t *testing.T) {
			resp, body := mcpPost(t, e.app, token, map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "initialize",
			})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status: got %d, want 401; body: %s", resp.StatusCode, body)
			}
			if code := errorCode(t, string(body)); code != httpapi.CodeAuthInvalid {
				t.Errorf("code: got %q, want %q", code, httpapi.CodeAuthInvalid)
			}
		})
	}
}

func TestMCP_RejectsExpiredJWT(t *testing.T) {
	e := setupAPIEnv(t)
	e.jwt.SetClock(func() time.Time { return time.Now().Add(-2 * time.Hour) })
	token, _, err := e.jwt.Issue(1, 1)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	e.jwt.SetClock(time.Now)

	resp, body := mcpPost(t, e.app, token, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: got %d, want 401; body: %s", resp.StatusCode, body)
	}
	if code := errorCode(t, string(body)); code != httpapi.CodeAuthExpired {
		t.Errorf("code: got %q, want %q", code, httpapi.CodeAuthExpired)
	}
}

func TestMCP_JWTHappyPath(t *testing.T) {
	e := setupAPIEnv(t)
	token := e.token(t)

	init := mcpInitialize(t, e.app, token)
	var initResult struct {
		Capabilities struct {
			Tools json.RawMessage `json:"tools"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(init.Result, &initResult); err != nil {
		t.Fatalf("parse initialize result: %v", err)
	}
	if len(initResult.Capabilities.Tools) == 0 {
		t.Errorf("initialize does not advertise the tools capability: %s", init.Result)
	}

	mcpRPC(t, e.app, token, 2, "ping", nil)

	names := mcpToolNames(t, e.app, token)
	if !slices.Contains(names, "get_token_permissions") {
		t.Error("tools/list lacks get_token_permissions")
	}
	catalog := testMCPCatalog(t)
	if len(names) != catalog.Len()+1 {
		t.Errorf("tools/list count: got %d, want %d", len(names), catalog.Len()+1)
	}
	for _, tool := range catalog.Tools() {
		if !slices.Contains(names, tool.Name) {
			t.Errorf("tools/list lacks catalog tool %q", tool.Name)
		}
	}
	for _, name := range []string{"get_tasks_today", "post_inbox_tasks"} {
		if !slices.Contains(names, name) {
			t.Errorf("tools/list lacks %q", name)
		}
	}

	result := mcpCallTool(t, e.app, token, "get_tasks_today", nil)
	if result.IsError {
		t.Fatalf("get_tasks_today: isError, body: %s", result.text(t))
	}
	if !json.Valid([]byte(result.text(t))) {
		t.Errorf("get_tasks_today: response is not JSON: %s", result.text(t))
	}
}

func TestMCP_Permissions(t *testing.T) {
	e := setupAPIEnv(t)

	t.Run("restricted api token", func(t *testing.T) {
		token := issueAPIToken(t, e, "Agent", []string{"tasks:read", "tasks:write"})
		names := mcpToolNames(t, e.app, token)
		got := mcpPermissions(t, e.app, token)

		if got.AuthMethod != mcpserver.AuthMethodAPIToken {
			t.Errorf("authMethod: got %q, want %q", got.AuthMethod, mcpserver.AuthMethodAPIToken)
		}
		if got.TokenName != "Agent" {
			t.Errorf("tokenName: got %q, want Agent", got.TokenName)
		}
		if got.FullAccess {
			t.Error("fullAccess: got true, want false")
		}
		want := []string{"tasks:read", "tasks:write"}
		if !slices.Equal(got.GrantedScopes, want) {
			t.Errorf("grantedScopes: got %v, want %v", got.GrantedScopes, want)
		}
		if !slices.Equal(got.EffectiveScopes, want) {
			t.Errorf("effectiveScopes: got %v, want %v", got.EffectiveScopes, want)
		}
		if got.ProjectScopeMode != model.ProjectScopeAll {
			t.Errorf("projectScopeMode: got %q, want %q", got.ProjectScopeMode, model.ProjectScopeAll)
		}
		if got.ProjectType != nil {
			t.Errorf("projectType: got %v, want nil", got.ProjectType)
		}
		if got.ProjectIDs == nil || len(got.ProjectIDs) != 0 {
			t.Errorf("projectIds: got %#v, want non-nil empty slice", got.ProjectIDs)
		}
		if got.AvailableToolsCount != len(names) {
			t.Errorf("availableToolsCount: got %d, want %d (tools/list length)", got.AvailableToolsCount, len(names))
		}

		result := mcpCallTool(t, e.app, token, "get_token_permissions", nil)
		text := result.text(t)
		if strings.Contains(text, token) {
			t.Error("permissions response leaks the plaintext token")
		}
		if hash := auth.HashAPIToken(token, e.apiTokenSalt); strings.Contains(text, hash) {
			t.Error("permissions response leaks the token hash")
		}
		if strings.Contains(text, "projects:read") {
			t.Error("permissions response lists a missing scope")
		}
	})

	t.Run("project-restricted wildcard api token", func(t *testing.T) {
		sw := model.ProjectTypeSoftware
		token := issueScopedAPIToken(t, e, "SoftwareOnly", []string{"*"}, model.ProjectScope{
			Mode:        model.ProjectScopeProjectType,
			ProjectType: &sw,
		})
		names := mcpToolNames(t, e.app, token)
		got := mcpPermissions(t, e.app, token)

		if got.AuthMethod != mcpserver.AuthMethodAPIToken {
			t.Errorf("authMethod: got %q, want %q", got.AuthMethod, mcpserver.AuthMethodAPIToken)
		}
		if got.TokenName != "SoftwareOnly" {
			t.Errorf("tokenName: got %q, want SoftwareOnly", got.TokenName)
		}
		if got.FullAccess {
			t.Error("fullAccess: got true, want false")
		}
		if !slices.Equal(got.GrantedScopes, []string{auth.ScopeWildcard}) {
			t.Errorf("grantedScopes: got %v, want [*]", got.GrantedScopes)
		}
		if !slices.Equal(got.EffectiveScopes, auth.ValidScopes) {
			t.Errorf("effectiveScopes: got %v, want %v", got.EffectiveScopes, auth.ValidScopes)
		}
		if got.ProjectScopeMode != model.ProjectScopeProjectType {
			t.Errorf("projectScopeMode: got %q, want %q", got.ProjectScopeMode, model.ProjectScopeProjectType)
		}
		if got.ProjectType == nil || *got.ProjectType != model.ProjectTypeSoftware {
			t.Errorf("projectType: got %v, want %q", got.ProjectType, model.ProjectTypeSoftware)
		}
		if got.ProjectIDs == nil || len(got.ProjectIDs) != 0 {
			t.Errorf("projectIds: got %#v, want non-nil empty slice", got.ProjectIDs)
		}
		if got.AvailableToolsCount != testMCPCatalog(t).Len()+1 {
			t.Errorf("availableToolsCount: got %d, want %d", got.AvailableToolsCount, testMCPCatalog(t).Len()+1)
		}
		if len(names) != got.AvailableToolsCount {
			t.Errorf("tools/list length: got %d, want %d", len(names), got.AvailableToolsCount)
		}
	})

	t.Run("project-id-restricted api token", func(t *testing.T) {
		c := createTestContext(t, e, "Work")
		p1 := createTestProject(t, e, c.ID, "Alpha")
		p2 := createTestProject(t, e, c.ID, "Beta")
		token := issueScopedAPIToken(t, e, "Projects", []string{"*"}, model.ProjectScope{
			Mode:       model.ProjectScopeProjects,
			ProjectIDs: []int64{p2.ID, p1.ID},
		})
		got := mcpPermissions(t, e.app, token)

		if got.FullAccess {
			t.Error("fullAccess: got true, want false")
		}
		if got.ProjectScopeMode != model.ProjectScopeProjects {
			t.Errorf("projectScopeMode: got %q, want %q", got.ProjectScopeMode, model.ProjectScopeProjects)
		}
		if got.ProjectType != nil {
			t.Errorf("projectType: got %v, want nil", got.ProjectType)
		}
		wantIDs := []int64{p1.ID, p2.ID}
		slices.Sort(wantIDs)
		if !slices.Equal(got.ProjectIDs, wantIDs) {
			t.Errorf("projectIds: got %v, want %v", got.ProjectIDs, wantIDs)
		}
	})

	t.Run("wildcard api token", func(t *testing.T) {
		token := issueAPIToken(t, e, "Full", []string{"*"})
		got := mcpPermissions(t, e.app, token)
		assertFullAccessPermissions(t, got, mcpserver.AuthMethodAPIToken, "Full")
	})

	t.Run("jwt", func(t *testing.T) {
		got := mcpPermissions(t, e.app, e.token(t))
		assertFullAccessPermissions(t, got, mcpserver.AuthMethodJWT, "")
	})
}

func assertFullAccessPermissions(t *testing.T, got permissionsOutput, method, tokenName string) {
	t.Helper()
	if got.AuthMethod != method {
		t.Errorf("authMethod: got %q, want %q", got.AuthMethod, method)
	}
	if got.TokenName != tokenName {
		t.Errorf("tokenName: got %q, want %q", got.TokenName, tokenName)
	}
	if !got.FullAccess {
		t.Error("fullAccess: got false, want true")
	}
	if !slices.Equal(got.GrantedScopes, []string{auth.ScopeWildcard}) {
		t.Errorf("grantedScopes: got %v, want [*]", got.GrantedScopes)
	}
	if !slices.Equal(got.EffectiveScopes, auth.ValidScopes) {
		t.Errorf("effectiveScopes: got %v, want %v", got.EffectiveScopes, auth.ValidScopes)
	}
	if got.ProjectScopeMode != model.ProjectScopeAll {
		t.Errorf("projectScopeMode: got %q, want %q", got.ProjectScopeMode, model.ProjectScopeAll)
	}
	if got.ProjectType != nil {
		t.Errorf("projectType: got %v, want nil", got.ProjectType)
	}
	if got.ProjectIDs == nil || len(got.ProjectIDs) != 0 {
		t.Errorf("projectIds: got %#v, want non-nil empty slice", got.ProjectIDs)
	}
	if got.AvailableToolsCount != testMCPCatalog(t).Len()+1 {
		t.Errorf("availableToolsCount: got %d, want %d", got.AvailableToolsCount, testMCPCatalog(t).Len()+1)
	}
}

func TestMCP_RestrictedTokenHidesAndRefusesWriteTools(t *testing.T) {
	e := setupAPIEnv(t)
	c := createTestContext(t, e, "Work")
	task := createTestTask(t, e, c.ID, "Readable")

	token := issueAPIToken(t, e, "Reader", []string{"tasks:read"})
	names := mcpToolNames(t, e.app, token)
	if !slices.Contains(names, "get_token_permissions") {
		t.Error("tools/list lacks get_token_permissions")
	}
	if !slices.Contains(names, "get_tasks_today") {
		t.Error("tools/list lacks a tasks:read tool")
	}
	for _, hidden := range []string{"post_tasks_id_complete", "post_inbox_tasks"} {
		if slices.Contains(names, hidden) {
			t.Errorf("tools/list exposes %q to a tasks:read token", hidden)
		}
	}

	result := mcpCallTool(t, e.app, token, "post_tasks_id_complete", map[string]any{"id": task.ID})
	if !result.IsError {
		t.Fatalf("complete with tasks:read: got success, body: %s", result.text(t))
	}
	text := result.text(t)
	if code := errorCode(t, text); code != httpapi.CodeForbidden {
		t.Errorf("code: got %q, want %q", code, httpapi.CodeForbidden)
	}
	if !strings.Contains(text, "insufficient scope") {
		t.Errorf("body: got %s, want an insufficient scope message", text)
	}
}

func TestMCP_TaskBlockedError(t *testing.T) {
	e := setupAPIEnv(t)
	c := createTestContext(t, e, "Work")
	blocker := createTestTask(t, e, c.ID, "Blocker")
	blocked := createTestTask(t, e, c.ID, "Blocked")
	addRelation(t, e, blocked.ID, map[string]any{
		"targetTaskId": blocker.ID, "type": "blocks", "direction": "incoming",
	})

	result := mcpCallTool(t, e.app, e.token(t), "post_tasks_id_complete", map[string]any{"id": blocked.ID})
	if !result.IsError {
		t.Fatalf("complete blocked task: got success, body: %s", result.text(t))
	}
	if code := errorCode(t, result.text(t)); code != httpapi.CodeTaskBlocked {
		t.Errorf("code: got %q, want %q", code, httpapi.CodeTaskBlocked)
	}
}

// An MCP client that omits labels gets the project's labels, because the tool
// dispatches to the same project task route.
func TestMCP_CreateProjectTask_InheritsProjectLabels(t *testing.T) {
	e := setupAPIEnv(t)
	c := createTestContext(t, e, "Work")
	createTestLabel(t, e, "garden")
	p := createTestProjectWithLabels(t, e, c.ID, "Garden", []string{"garden"})

	result := mcpCallTool(t, e.app, e.token(t), "post_projects_id_tasks", map[string]any{
		"id": p.ID, "title": "Plant seeds",
	})
	if result.IsError {
		t.Fatalf("post_projects_id_tasks: isError, body: %s", result.text(t))
	}
	var task dto.TaskDTO
	if err := json.Unmarshal([]byte(result.text(t)), &task); err != nil {
		t.Fatalf("parse task: %v; body: %s", err, result.text(t))
	}
	if len(task.Labels) != 1 || task.Labels[0].Name != "garden" {
		t.Errorf("labels: got %v, want [garden]", task.Labels)
	}
}

func TestMCP_TodayLockedError(t *testing.T) {
	f := setupTodayLockEnv(t)

	result := mcpCallTool(t, f.e.app, f.e.token(t), "post_projects_id_tasks", map[string]any{
		"id": f.other.ID, "title": "x", "dueAt": todayWire(),
	})
	if !result.IsError {
		t.Fatalf("create today task in other project: got success, body: %s", result.text(t))
	}
	if code := errorCode(t, result.text(t)); code != httpapi.CodeTodayLocked {
		t.Errorf("code: got %q, want %q", code, httpapi.CodeTodayLocked)
	}
}

func TestMCP_PublishesInvalidationEvents(t *testing.T) {
	e := setupAPIEnv(t)
	ch, cancel := e.eventsHub.Subscribe(1)
	defer cancel()

	result := mcpCallTool(t, e.app, e.token(t), "post_inbox_tasks", map[string]any{"title": "from mcp"})
	if result.IsError {
		t.Fatalf("post_inbox_tasks: isError, body: %s", result.text(t))
	}

	got := drain(ch, 500*time.Millisecond)
	scopes := make(map[events.Scope]bool, len(got))
	for _, ev := range got {
		scopes[ev.Scope] = true
	}
	for _, want := range []events.Scope{events.ScopeTasks, events.ScopePlan, events.ScopeInbox} {
		if !scopes[want] {
			t.Errorf("missing %q event; got %v", want, scopes)
		}
	}
}

func TestMCP_NilHandlerRegistersNoRoute(t *testing.T) {
	app := httpapi.NewApp(httpapi.Deps{})
	handlers.MountMCP(app, httpapi.Deps{}, nil)
	for _, route := range app.GetRoutes(true) {
		if route.Path == "/api/mcp" {
			t.Fatalf("route %s %s registered with a nil handler", route.Method, route.Path)
		}
	}
}

func TestMCP_OldPathNotMounted(t *testing.T) {
	e := setupAPIEnv(t)
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	})
	if err != nil {
		t.Fatalf("marshal rpc request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", mcpAccept)
	req.Header.Set("Authorization", "Bearer "+e.token(t))

	resp, respBody := doReq(t, e.app, req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST /mcp status: got %d, want 404; body: %s", resp.StatusCode, respBody)
	}
}
