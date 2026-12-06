package mcpserver_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/valyala/fasthttp"

	"github.com/lebe-dev/turboist/internal/mcpserver"
)

func testDispatcher(t *testing.T, app *fiber.App) *mcpserver.Dispatcher {
	t.Helper()
	return mcpserver.NewDispatcher(buildCatalog(t), func() fasthttp.RequestHandler {
		return app.Handler()
	})
}

func rawArgs(t *testing.T, src map[string]string) map[string]json.RawMessage {
	t.Helper()
	args := make(map[string]json.RawMessage, len(src))
	for name, value := range src {
		if !json.Valid([]byte(value)) {
			t.Fatalf("argument %q is not valid JSON: %s", name, value)
		}
		args[name] = json.RawMessage(value)
	}
	return args
}

func dispatch(t *testing.T, d *mcpserver.Dispatcher, call mcpserver.Call) mcpserver.Result {
	t.Helper()
	result, err := d.Dispatch(context.Background(), call)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	return result
}

func TestDispatchPathAndQuery(t *testing.T) {
	app := fiber.New()
	// The dispatcher is built before the route so the handler is resolved
	// lazily, on the first call.
	d := testDispatcher(t, app)

	app.Get("/api/v1/tasks/:id", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"path":     c.Path(),
			"id":       c.Params("id"),
			"subtasks": c.Query("subtasks"),
			"limit":    c.Query("limit"),
			"query":    string(c.Request().URI().QueryString()),
		})
	})

	tool := mcpserver.Tool{
		Name:        "get_tasks_id",
		Method:      "get",
		Path:        "/api/v1/tasks/:id",
		PathParams:  []string{"id"},
		QueryParams: []string{"subtasks", "limit"},
	}
	result := dispatch(t, d, mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{
			"id":       "42",
			"subtasks": "true",
			"limit":    "20",
			"ignored":  `"value"`,
		}),
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	if result.IsError {
		t.Error("IsError: got true, want false")
	}

	var body struct {
		Path     string `json:"path"`
		ID       string `json:"id"`
		Subtasks string `json:"subtasks"`
		Limit    string `json:"limit"`
		Query    string `json:"query"`
	}
	if err := json.Unmarshal(result.Body, &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Path != "/api/v1/tasks/42" || body.ID != "42" {
		t.Errorf("path: got %q id %q, want /api/v1/tasks/42 id 42", body.Path, body.ID)
	}
	if body.Subtasks != "true" || body.Limit != "20" {
		t.Errorf("query values: got subtasks %q limit %q", body.Subtasks, body.Limit)
	}
	query, err := url.ParseQuery(body.Query)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if len(query) != 2 {
		t.Errorf("query: got %v, want only subtasks and limit", query)
	}
}

func TestDispatchPatchBodyThreeStates(t *testing.T) {
	app := fiber.New()
	app.Patch("/api/v1/tasks/:id", func(c fiber.Ctx) error {
		return c.Send(c.Body())
	})

	tool := mcpserver.Tool{
		Name:       "patch_tasks_id",
		Method:     "patch",
		Path:       "/api/v1/tasks/:id",
		PathParams: []string{"id"},
		BodyFields: []string{"title", "dueAt", "notes"},
		HasBody:    true,
	}
	dueAt := `"2026-01-02T03:04:05.000Z"`
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{
			"id":    "7",
			"title": "null",
			"dueAt": dueAt,
		}),
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(result.Body, &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if _, ok := body["notes"]; ok {
		t.Errorf("absent field notes was sent: %s", result.Body)
	}
	if _, ok := body["id"]; ok {
		t.Errorf("path parameter id was sent in the body: %s", result.Body)
	}
	if string(body["title"]) != "null" {
		t.Errorf("title: got %s, want null", body["title"])
	}
	if string(body["dueAt"]) != dueAt {
		t.Errorf("dueAt: got %s, want %s", body["dueAt"], dueAt)
	}
}

func TestDispatchDeleteNoContent(t *testing.T) {
	app := fiber.New()
	app.Delete("/api/v1/tasks/:id", func(c fiber.Ctx) error {
		return c.SendStatus(fiber.StatusNoContent)
	})

	tool := mcpserver.Tool{
		Name:       "delete_tasks_id",
		Method:     "delete",
		Path:       "/api/v1/tasks/:id",
		PathParams: []string{"id"},
	}
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{"id": "9"}),
	})

	if result.Status != fiber.StatusNoContent {
		t.Fatalf("status: got %d, want 204", result.Status)
	}
	if result.IsError {
		t.Error("IsError: got true, want false")
	}
	if string(result.Body) != `{"ok":true}` {
		t.Errorf("body: got %s, want {\"ok\":true}", result.Body)
	}
}

func TestDispatchOpenMapBody(t *testing.T) {
	app := fiber.New()
	app.Patch("/api/v1/state", func(c fiber.Ctx) error {
		return c.Send(c.Body())
	})

	tool := mcpserver.Tool{
		Name:          "patch_state",
		Method:        "patch",
		Path:          "/api/v1/state",
		BodyIsOpenMap: true,
		HasBody:       true,
	}
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{
			"theme": `"dark"`,
			"n":     "2",
		}),
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	var body map[string]any
	if err := json.Unmarshal(result.Body, &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 2 || body["theme"] != "dark" || body["n"] != float64(2) {
		t.Errorf("body: got %v, want {theme:dark n:2}", body)
	}
}

func TestDispatchOpenMapBodyUnderBodyProperty(t *testing.T) {
	app := fiber.New()
	app.Patch("/api/v1/state/:id", func(c fiber.Ctx) error {
		return c.Send(c.Body())
	})

	tool := mcpserver.Tool{
		Name:          "patch_state_id",
		Method:        "patch",
		Path:          "/api/v1/state/:id",
		PathParams:    []string{"id"},
		BodyFields:    []string{"body"},
		BodyIsOpenMap: true,
		HasBody:       true,
	}
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{
			"id":   "5",
			"body": `{"k":1}`,
		}),
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	if string(result.Body) != `{"k":1}` {
		t.Errorf("body: got %s, want {\"k\":1}", result.Body)
	}
}

func TestDispatchAPIErrorEnvelopes(t *testing.T) {
	const (
		conflictBody = `{"error":{"code":"task_blocked","message":"Task is blocked"}}`
		internalBody = `{"error":{"code":"internal_error","message":"Unexpected server error"}}`
	)

	app := fiber.New()
	app.Get("/api/v1/conflict", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		return c.Status(fiber.StatusConflict).SendString(conflictBody)
	})
	app.Get("/api/v1/failure", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		return c.Status(fiber.StatusInternalServerError).SendString(internalBody)
	})

	tests := []struct {
		name   string
		path   string
		status int
		body   string
	}{
		{name: "4xx", path: "/api/v1/conflict", status: fiber.StatusConflict, body: conflictBody},
		{name: "5xx", path: "/api/v1/failure", status: fiber.StatusInternalServerError, body: internalBody},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := mcpserver.Tool{Name: "get_thing", Method: "get", Path: tt.path}
			result := dispatch(t, testDispatcher(t, app), mcpserver.Call{Tool: tool})
			if result.Status != tt.status {
				t.Fatalf("status: got %d, want %d", result.Status, tt.status)
			}
			if !result.IsError {
				t.Error("IsError: got false, want true")
			}
			if string(result.Body) != tt.body {
				t.Errorf("body: got %s, want %s", result.Body, tt.body)
			}
		})
	}
}

func TestDispatchForwardsHeaders(t *testing.T) {
	app := fiber.New()
	app.Post("/api/v1/headers", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"authorization": c.Get("Authorization"),
			"requestId":     c.Get("X-Request-ID"),
			"contentType":   c.Get("Content-Type"),
		})
	})

	tool := mcpserver.Tool{
		Name:       "post_headers",
		Method:     "post",
		Path:       "/api/v1/headers",
		BodyFields: []string{"value"},
		HasBody:    true,
	}
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool:          tool,
		Args:          rawArgs(t, map[string]string{"value": `"x"`}),
		Authorization: "Bearer token-1",
		RequestID:     "req-123",
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	var body map[string]string
	if err := json.Unmarshal(result.Body, &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["authorization"] != "Bearer token-1" {
		t.Errorf("authorization: got %q", body["authorization"])
	}
	if body["requestId"] != "req-123" {
		t.Errorf("request id: got %q", body["requestId"])
	}
	if body["contentType"] != "application/json" {
		t.Errorf("content type: got %q, want application/json", body["contentType"])
	}
}

func TestDispatchEscapesPathParameters(t *testing.T) {
	app := fiber.New()
	app.Get("/api/v1/strings/:name", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"param": c.Params("name"),
			"uri":   string(c.Request().Header.RequestURI()),
		})
	})

	tool := mcpserver.Tool{
		Name:       "get_strings_name",
		Method:     "get",
		Path:       "/api/v1/strings/:name",
		PathParams: []string{"name"},
	}
	const name = "a b?c&d"
	result := dispatch(t, testDispatcher(t, app), mcpserver.Call{
		Tool: tool,
		Args: rawArgs(t, map[string]string{"name": `"` + name + `"`}),
	})

	if result.Status != fiber.StatusOK {
		t.Fatalf("status: got %d, want 200", result.Status)
	}
	var body map[string]string
	if err := json.Unmarshal(result.Body, &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.Contains(body["uri"], url.PathEscape(name)) {
		t.Errorf("uri: got %q, want the escaped path parameter %q", body["uri"], url.PathEscape(name))
	}
	if strings.ContainsAny(body["uri"], " ?") {
		t.Errorf("uri: got %q, want the path parameter escaped", body["uri"])
	}
	decoded, err := url.PathUnescape(body["param"])
	if err != nil {
		t.Fatalf("unescape param: %v", err)
	}
	if decoded != name {
		t.Errorf("param: got %q, want %q", decoded, name)
	}
}

func TestDispatchRejectsMissingPathParameter(t *testing.T) {
	app := fiber.New()
	d := testDispatcher(t, app)

	tool := mcpserver.Tool{
		Name:       "get_tasks_id",
		Method:     "get",
		Path:       "/api/v1/tasks/:id",
		PathParams: []string{"id"},
	}
	if _, err := d.Dispatch(context.Background(), mcpserver.Call{Tool: tool}); err == nil {
		t.Fatal("Dispatch: got nil error, want a missing path parameter error")
	}
}
