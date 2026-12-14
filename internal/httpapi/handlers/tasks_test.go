package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

// --- fixtures ---

func createTestTask(t *testing.T, e *apiEnv, contextID int64, title string) dto.TaskDTO {
	t.Helper()
	url := fmt.Sprintf("/api/v1/contexts/%d/tasks", contextID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{"title": title}))
	if resp.StatusCode != 201 {
		t.Fatalf("create task: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse task: %v", err)
	}
	return result
}

func createTestSubtask(t *testing.T, e *apiEnv, parentID int64, title string) dto.TaskDTO {
	t.Helper()
	url := fmt.Sprintf("/api/v1/tasks/%d/subtasks", parentID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{"title": title}))
	if resp.StatusCode != 201 {
		t.Fatalf("create subtask: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse subtask: %v", err)
	}
	return result
}

func fetchTask(t *testing.T, e *apiEnv, id int64) dto.TaskDTO {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", id), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("get task %d: got %d, want 200; body: %s", id, resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse task: %v", err)
	}
	return result
}

func createTestLabel(t *testing.T, e *apiEnv, name string) dto.LabelDTO {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/labels/", map[string]any{"name": name, "color": "blue"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create label: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.LabelDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse label: %v", err)
	}
	return result
}

type autoLabelSpec struct {
	mask       string
	labelNames []string
	ignoreCase bool
}

func setupEnvWithAutoLabels(t *testing.T, specs []autoLabelSpec) *apiEnv {
	t.Helper()
	e := buildAPIEnvWithConfig(t, makeTestConfig())
	ctx := context.Background()
	rules := make([]model.AutoLabelRule, 0, len(specs))
	for _, sp := range specs {
		ids := make([]int64, 0, len(sp.labelNames))
		for _, name := range sp.labelNames {
			l, err := e.labels.GetByName(ctx, name)
			if err != nil {
				created, err := e.labels.Create(ctx, name, "grey", false)
				if err != nil {
					t.Fatalf("seed label %q: %v", name, err)
				}
				l = created
			}
			ids = append(ids, l.ID)
		}
		rules = append(rules, model.AutoLabelRule{Mask: sp.mask, LabelIDs: ids, IgnoreCase: sp.ignoreCase})
	}
	if err := repo.NewAppSettingsRepo(e.db).Set(ctx, &model.AppSettings{AutoLabels: rules}); err != nil {
		t.Fatalf("seed app settings: %v", err)
	}
	return e
}

// --- GET /tasks/:id ---

func TestTaskGet_Success(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Read book")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", task.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.ID != task.ID {
		t.Errorf("id: got %d, want %d", result.ID, task.ID)
	}
	if result.Title != "Read book" {
		t.Errorf("title: got %q, want %q", result.Title, "Read book")
	}
	if result.URL == "" {
		t.Error("url must not be empty")
	}
}

func TestTaskGet_WithSubtasks(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	for _, title := range []string{"Child A", "Child B"} {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
			fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
			map[string]any{"title": title}))
		if resp.StatusCode != 201 {
			t.Fatalf("create %q: got %d; body: %s", title, resp.StatusCode, body)
		}
	}
	// Sibling in the same context — must not appear under parent.subtasks.
	createTestTask(t, e, ctx.ID, "Sibling")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d?subtasks=true", parent.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Subtasks == nil {
		t.Fatalf("subtasks: must be set when subtasks=true")
	}
	if len(result.Subtasks.Items) != 2 {
		t.Fatalf("subtasks.items: got %d, want 2", len(result.Subtasks.Items))
	}
	for _, item := range result.Subtasks.Items {
		if item.ParentID == nil || *item.ParentID != parent.ID {
			t.Errorf("parentId: got %v, want %d", item.ParentID, parent.ID)
		}
	}
}

func TestTaskGet_WithoutSubtasksParam_OmitsField(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create child: got %d; body: %s", resp.StatusCode, body)
	}

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d", parent.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Subtasks != nil {
		t.Errorf("subtasks: got %+v, want nil when query param omitted", result.Subtasks)
	}
	// Sanity-check the raw bytes too — the field must be entirely absent.
	if strings.Contains(string(body), `"subtasks"`) {
		t.Errorf("response body must not contain subtasks key: %s", body)
	}
}

func TestTaskGet_NotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/tasks/9999", nil))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

// --- DELETE /tasks/:id ---

func TestTaskDelete_Success(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Temp task")

	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%d", task.ID), nil))
	if resp.StatusCode != 204 {
		t.Fatalf("delete: got %d, want 204", resp.StatusCode)
	}
	resp2, _ := doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", task.ID), nil))
	if resp2.StatusCode != 404 {
		t.Fatalf("after delete: got %d, want 404", resp2.StatusCode)
	}
}

func TestTaskDelete_NotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodDelete, "/api/v1/tasks/9999", nil))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

// --- PATCH /tasks/:id ---

func TestTaskPatch_UpdateTitle(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Old title")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"title": "New title"}))
	if resp.StatusCode != 200 {
		t.Fatalf("patch: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Title != "New title" {
		t.Errorf("title: got %q, want %q", result.Title, "New title")
	}
}

func TestTaskPatch_IsPrivate(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Secret task")
	if task.IsPrivate {
		t.Fatalf("created task should default to isPrivate=false")
	}

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"isPrivate": true}))
	if resp.StatusCode != 200 {
		t.Fatalf("patch: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !result.IsPrivate {
		t.Errorf("isPrivate: got %v, want true", result.IsPrivate)
	}
}

func TestTaskPatch_UpdatePriority(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"priority": "high"}))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Priority != "high" {
		t.Errorf("priority: got %q, want %q", result.Priority, "high")
	}
}

func TestTaskPatch_ClearDueAt(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	// Create task with dueAt.
	url := fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{
		"title": "Task with due", "dueAt": "2030-01-15T10:00:00.000Z",
	}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var created dto.TaskDTO
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if created.DueAt == nil {
		t.Fatal("dueAt should be set after create")
	}

	// Clear with JSON null: map[string]any{"dueAt": nil} → {"dueAt":null}
	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", created.ID),
		map[string]any{"dueAt": nil}))
	if resp2.StatusCode != 200 {
		t.Fatalf("patch: got %d, want 200; body: %s", resp2.StatusCode, body2)
	}
	var patched dto.TaskDTO
	if err := json.Unmarshal(body2, &patched); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if patched.DueAt != nil {
		t.Errorf("dueAt: got %v, want nil after clear", patched.DueAt)
	}
}

func TestTaskPatch_DoesNotTouchPlacement(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")

	// Attempt to change placement fields via PATCH — they should be silently ignored.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"title": "Updated", "contextId": 9999, "projectId": 9999}))
	if resp.StatusCode != 200 {
		t.Fatalf("patch: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.ContextID == nil || *result.ContextID != ctx.ID {
		t.Errorf("contextId: got %v, want %d (placement must not change via PATCH)", result.ContextID, ctx.ID)
	}
}

func TestTaskPatch_DoesNotTouchStatusOrPin(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"title": "Updated", "status": "completed", "isPinned": true}))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Status != "open" {
		t.Errorf("status: got %q, want %q (must not change via PATCH)", result.Status, "open")
	}
	if result.IsPinned {
		t.Error("isPinned: got true, want false (must not change via PATCH)")
	}
}

func TestTaskPatch_NotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodPatch, "/api/v1/tasks/9999",
		map[string]any{"title": "X"}))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

func TestTaskPatch_InvalidPriority(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"priority": "super-high"}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
	er := parseErr(t, body)
	if er.Error.Code != httpapi.CodeValidationFailed {
		t.Errorf("code: got %q, want %q", er.Error.Code, httpapi.CodeValidationFailed)
	}
}

func TestTaskPatch_WithLabels(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")
	createTestLabel(t, e, "work")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"labels": []string{"work"}}))
	if resp.StatusCode != 200 {
		t.Fatalf("patch with label: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 1 || result.Labels[0].Name != "work" {
		t.Errorf("labels: got %v, want [{work}]", result.Labels)
	}

	// Clear labels by setting empty array.
	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"labels": []string{}}))
	if resp2.StatusCode != 200 {
		t.Fatalf("clear labels: got %d, want 200; body: %s", resp2.StatusCode, body2)
	}
	var result2 dto.TaskDTO
	if err := json.Unmarshal(body2, &result2); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result2.Labels) != 0 {
		t.Errorf("labels after clear: got %d, want 0", len(result2.Labels))
	}
}

func TestTaskPatch_UnknownLabel(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"labels": []string{"nonexistent"}}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
	er := parseErr(t, body)
	if er.Error.Code != httpapi.CodeValidationFailed {
		t.Errorf("code: got %q, want %q", er.Error.Code, httpapi.CodeValidationFailed)
	}
}

// --- POST /tasks/:id/subtasks ---

func TestSubtaskCreate_InContext(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child task", "priority": "low"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create subtask: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Title != "Child task" {
		t.Errorf("title: got %q, want %q", result.Title, "Child task")
	}
	if result.ParentID == nil || *result.ParentID != parent.ID {
		t.Errorf("parentId: got %v, want %d", result.ParentID, parent.ID)
	}
	if result.ContextID == nil || *result.ContextID != ctx.ID {
		t.Errorf("contextId: inherited incorrectly: got %v", result.ContextID)
	}
	if result.Priority != "low" {
		t.Errorf("priority: got %q, want %q", result.Priority, "low")
	}
}

func TestSubtaskCreate_InProject(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	proj := createTestProject(t, e, ctx.ID, "My Project")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/projects/%d/tasks", proj.ID),
		map[string]any{"title": "Parent"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create parent: got %d; body: %s", resp.StatusCode, body)
	}
	var parent dto.TaskDTO
	if err := json.Unmarshal(body, &parent); err != nil {
		t.Fatalf("parse parent: %v", err)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child"}))
	if resp2.StatusCode != 201 {
		t.Fatalf("create subtask: got %d, want 201; body: %s", resp2.StatusCode, body2)
	}
	var child dto.TaskDTO
	if err := json.Unmarshal(body2, &child); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if child.ProjectID == nil || *child.ProjectID != proj.ID {
		t.Errorf("projectId: got %v, want %d", child.ProjectID, proj.ID)
	}
}

func TestSubtaskCreate_InInbox_Forbidden(t *testing.T) {
	e := setupAPIEnv(t)

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/inbox/tasks",
		map[string]any{"title": "Inbox parent"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create inbox task: got %d; body: %s", resp.StatusCode, body)
	}
	var parent dto.TaskDTO
	if err := json.Unmarshal(body, &parent); err != nil {
		t.Fatalf("parse: %v", err)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Forbidden child"}))
	if resp2.StatusCode != 422 {
		t.Fatalf("inbox subtask: got %d, want 422; body: %s", resp2.StatusCode, body2)
	}
	er := parseErr(t, body2)
	if er.Error.Code != httpapi.CodeForbiddenPlacement {
		t.Errorf("code: got %q, want %q", er.Error.Code, httpapi.CodeForbiddenPlacement)
	}
}

func TestSubtaskCreate_ParentNotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/tasks/9999/subtasks",
		map[string]any{"title": "Child"}))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

func TestSubtaskCreate_MissingTitle(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": ""}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
}

// --- GET /tasks/:id/subtasks ---

func TestSubtasksList_Success(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	for _, title := range []string{"Child A", "Child B"} {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
			fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
			map[string]any{"title": title}))
		if resp.StatusCode != 201 {
			t.Fatalf("create %q: got %d; body: %s", title, resp.StatusCode, body)
		}
	}
	// Sibling task in same context, NOT a subtask — must not appear in result.
	createTestTask(t, e, ctx.ID, "Sibling")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("list subtasks: got %d; body: %s", resp.StatusCode, body)
	}
	var pr dto.PagedResponse[dto.TaskDTO]
	if err := json.Unmarshal(body, &pr); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(pr.Items) != 2 {
		t.Fatalf("items: got %d, want 2", len(pr.Items))
	}
	for _, item := range pr.Items {
		if item.ParentID == nil || *item.ParentID != parent.ID {
			t.Errorf("parentId: got %v, want %d", item.ParentID, parent.ID)
		}
	}
}

func TestSubtasksList_Empty(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Lonely parent")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d; body: %s", resp.StatusCode, body)
	}
	var pr dto.PagedResponse[dto.TaskDTO]
	if err := json.Unmarshal(body, &pr); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if pr.Items == nil {
		t.Errorf("items: must be non-nil empty slice")
	}
	if len(pr.Items) != 0 {
		t.Errorf("len: got %d, want 0", len(pr.Items))
	}
}

func TestSubtasksList_ParentNotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/tasks/9999/subtasks", nil))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

// When the request omits "labels", the subtask inherits the parent's set so
// users adding subtasks via inline UIs don't lose the categorisation.
func TestSubtaskCreate_InheritsParentLabels_WhenLabelsOmitted(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "alpha")
	createTestLabel(t, e, "beta")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", parent.ID),
		map[string]any{"labels": []string{"alpha", "beta"}}))
	if resp.StatusCode != 200 {
		t.Fatalf("attach parent labels: got %d; body: %s", resp.StatusCode, body)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child"}))
	if resp2.StatusCode != 201 {
		t.Fatalf("create subtask: got %d; body: %s", resp2.StatusCode, body2)
	}
	var child dto.TaskDTO
	if err := json.Unmarshal(body2, &child); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(child.Labels) != 2 {
		t.Fatalf("labels: got %d, want 2; body: %s", len(child.Labels), body2)
	}
	got := map[string]bool{}
	for _, l := range child.Labels {
		got[l.Name] = true
	}
	if !got["alpha"] || !got["beta"] {
		t.Errorf("labels: got %v, want [alpha beta]", got)
	}
}

// Explicit empty labels array means "no labels", overriding inheritance.
func TestSubtaskCreate_ExplicitEmptyLabels_NoInheritance(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "alpha")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", parent.ID),
		map[string]any{"labels": []string{"alpha"}}))
	if resp.StatusCode != 200 {
		t.Fatalf("attach parent label: got %d", resp.StatusCode)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child", "labels": []string{}}))
	if resp2.StatusCode != 201 {
		t.Fatalf("create subtask: got %d; body: %s", resp2.StatusCode, body2)
	}
	var child dto.TaskDTO
	if err := json.Unmarshal(body2, &child); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(child.Labels) != 0 {
		t.Errorf("labels: got %d, want 0 (explicit empty must override inheritance)", len(child.Labels))
	}
}

// A parent without labels keeps its subtask untagged even when the project
// carries labels: the parent's set wins over the project.
func TestSubtaskCreate_UntaggedParent_NoProjectInheritance(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "garden")
	proj := createTestProjectWithLabels(t, e, ctx.ID, "Garden", []string{"garden"})

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/projects/%d/tasks", proj.ID),
		map[string]any{"title": "Parent", "labels": []string{}}))
	if resp.StatusCode != 201 {
		t.Fatalf("create parent: got %d; body: %s", resp.StatusCode, body)
	}
	var parent dto.TaskDTO
	if err := json.Unmarshal(body, &parent); err != nil {
		t.Fatalf("parse parent: %v", err)
	}
	if len(parent.Labels) != 0 {
		t.Fatalf("parent labels: got %v, want none", parent.Labels)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child"}))
	if resp2.StatusCode != 201 {
		t.Fatalf("create subtask: got %d; body: %s", resp2.StatusCode, body2)
	}
	var child dto.TaskDTO
	if err := json.Unmarshal(body2, &child); err != nil {
		t.Fatalf("parse child: %v", err)
	}
	if len(child.Labels) != 0 {
		t.Errorf("labels: got %v, want none", child.Labels)
	}
}

// --- project task label inheritance ---

func TestCreateTask_InProject_InheritsProjectLabels(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "garden")
	proj := createTestProjectWithLabels(t, e, ctx.ID, "Garden", []string{"garden"})

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/projects/%d/tasks", proj.ID),
		map[string]any{"title": "Plant seeds"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create task: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse task: %v", err)
	}
	if len(result.Labels) != 1 || result.Labels[0].Name != "garden" {
		t.Errorf("labels: got %v, want [garden]", result.Labels)
	}
}

func TestCreateTask_InProject_ExplicitEmptyLabels_NoInheritance(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "garden")
	proj := createTestProjectWithLabels(t, e, ctx.ID, "Garden", []string{"garden"})

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/projects/%d/tasks", proj.ID),
		map[string]any{"title": "Plant seeds", "labels": []string{}}))
	if resp.StatusCode != 201 {
		t.Fatalf("create task: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse task: %v", err)
	}
	if len(result.Labels) != 0 {
		t.Errorf("labels: got %v, want none", result.Labels)
	}
}

// --- task creation in all containers ---

func TestCreateTask_InAllContainers(t *testing.T) {
	e := setupAPIEnv(t)
	ctx, err := e.ctxs.Create(context.Background(), "Personal", "blue", false)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := e.projects.Create(context.Background(), repo.CreateProject{
		ContextID: ctx.ID, Title: "Project", Color: "green",
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		url  string
	}{
		{"context", fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID)},
		{"project", fmt.Sprintf("/api/v1/projects/%d/tasks", proj.ID)},
		{"inbox", "/api/v1/inbox/tasks"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, tc.url,
				map[string]any{"title": "Test task from " + tc.name}))
			if resp.StatusCode != 201 {
				t.Fatalf("create in %s: got %d, want 201; body: %s", tc.name, resp.StatusCode, body)
			}
		})
	}
}

func TestCreateTask_ExplicitLabel(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "urgent")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "Important task", "labels": []string{"urgent"}}))
	if resp.StatusCode != 201 {
		t.Fatalf("got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 1 || result.Labels[0].Name != "urgent" {
		t.Errorf("labels: got %v, want [{urgent}]", result.Labels)
	}
}

func TestCreateTask_UnknownLabel(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "Task", "labels": []string{"nonexistent"}}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
	er := parseErr(t, body)
	if er.Error.Code != httpapi.CodeValidationFailed {
		t.Errorf("code: got %q, want %q", er.Error.Code, httpapi.CodeValidationFailed)
	}
}

// --- Auto-labels ---

func TestAutoLabels_MatchedOnCreate(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "buy", labelNames: []string{"shopping"}, ignoreCase: true},
	})
	ctx := createTestContext(t, e, "Personal")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "buy groceries"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 1 || result.Labels[0].Name != "shopping" {
		t.Errorf("auto-labels: got %v, want [{shopping}]", result.Labels)
	}
}

func TestAutoLabels_UnmatchedOnCreate(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "buy", labelNames: []string{"shopping"}, ignoreCase: true},
	})
	ctx := createTestContext(t, e, "Personal")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "read a book"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 0 {
		t.Errorf("auto-labels: got %d labels, want 0", len(result.Labels))
	}
}

func TestAutoLabels_CaseSensitive(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "BUY", labelNames: []string{"shopping"}, ignoreCase: false},
	})
	ctx := createTestContext(t, e, "Personal")

	// Lowercase "buy" should NOT match case-sensitive mask "BUY".
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "buy milk"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create lowercase: got %d; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 0 {
		t.Errorf("case-sensitive mismatch: got %d labels, want 0", len(result.Labels))
	}

	// Uppercase "BUY" should match.
	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "BUY milk"}))
	if resp2.StatusCode != 201 {
		t.Fatalf("create uppercase: got %d; body: %s", resp2.StatusCode, body2)
	}
	var result2 dto.TaskDTO
	if err := json.Unmarshal(body2, &result2); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result2.Labels) != 1 || result2.Labels[0].Name != "shopping" {
		t.Errorf("case-sensitive match: got %v, want [{shopping}]", result2.Labels)
	}
}

func TestAutoLabels_RemovedAutoLabels_OnCreate(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "buy", labelNames: []string{"shopping"}, ignoreCase: true},
	})
	ctx := createTestContext(t, e, "Personal")

	// User explicitly rejects the auto-label via removedAutoLabels.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{
			"title":             "buy milk",
			"removedAutoLabels": []string{"shopping"},
		}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 0 {
		t.Errorf("removedAutoLabels: got %d labels, want 0", len(result.Labels))
	}
}

func TestAutoLabels_MatchedOnTitleChange(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "buy", labelNames: []string{"shopping"}, ignoreCase: true},
	})
	ctx := createTestContext(t, e, "Personal")
	task := createTestTask(t, e, ctx.ID, "read a book")

	if len(task.Labels) != 0 {
		t.Errorf("initial: got %d labels, want 0", len(task.Labels))
	}

	// Rename title to include "buy" — auto-label should be applied on patch.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID),
		map[string]any{"title": "buy milk"}))
	if resp.StatusCode != 200 {
		t.Fatalf("patch: got %d; body: %s", resp.StatusCode, body)
	}
	var patched dto.TaskDTO
	if err := json.Unmarshal(body, &patched); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(patched.Labels) != 1 || patched.Labels[0].Name != "shopping" {
		t.Errorf("auto-label on rename: got %v, want [{shopping}]", patched.Labels)
	}
}

func TestAutoLabels_MultipleLabelsPerRule(t *testing.T) {
	e := setupEnvWithAutoLabels(t, []autoLabelSpec{
		{mask: "bug", labelNames: []string{"bug", "triage"}, ignoreCase: true},
	})
	ctx := createTestContext(t, e, "Personal")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID),
		map[string]any{"title": "found a bug"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Labels) != 2 {
		t.Errorf("got %d labels, want 2 (bug, triage)", len(result.Labels))
	}
}

// --- POST /tasks/:id/duplicate ---

func TestTaskDuplicate_Simple(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Source Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID), nil))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Title != "Source Task (2)" {
		t.Errorf("title: got %q, want %q", result.Title, "Source Task (2)")
	}
	if result.ID == task.ID {
		t.Error("duplicate must have a different ID")
	}
	if result.ContextID == nil || *result.ContextID != *task.ContextID {
		t.Errorf("contextId: got %v, want %v", result.ContextID, task.ContextID)
	}
}

func TestTaskDuplicate_AlreadyNumbered(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	// Create a task with "(2)" suffix and duplicate it → should become "(3)".
	task := createTestTask(t, e, ctx.ID, "Task (2)")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID), nil))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Title != "Task (3)" {
		t.Errorf("title: got %q, want %q", result.Title, "Task (3)")
	}
}

func TestTaskDuplicate_WithDueOverride(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Source Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID),
		map[string]any{"dueAt": "2030-01-02T09:30:00.000Z", "dueHasTime": true}))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.DueAt == nil || *result.DueAt != "2030-01-02T09:30:00.000Z" {
		t.Errorf("dueAt: got %v, want 2030-01-02T09:30:00.000Z", result.DueAt)
	}
	if !result.DueHasTime {
		t.Error("dueHasTime: got false, want true")
	}

	// The source keeps its own date.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", task.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("get source: got %d; body: %s", resp.StatusCode, body)
	}
	var src dto.TaskDTO
	if err := json.Unmarshal(body, &src); err != nil {
		t.Fatalf("parse source: %v", err)
	}
	if src.DueAt != nil {
		t.Errorf("source dueAt: got %v, want nil", src.DueAt)
	}
}

func TestTaskDuplicate_InvalidDueOverride(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	task := createTestTask(t, e, ctx.ID, "Source Task")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID),
		map[string]any{"dueAt": "not-a-date"}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
}

func TestTaskDuplicate_NotFound(t *testing.T) {
	e := setupAPIEnv(t)
	resp, _ := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/tasks/9999/duplicate", nil))
	if resp.StatusCode != 404 {
		t.Fatalf("got %d, want 404", resp.StatusCode)
	}
}

func TestTaskDuplicate_WithSubtasks(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	// Two subtasks under the parent.
	for _, title := range []string{"Child A", "Child B"} {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
			fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
			map[string]any{"title": title}))
		if resp.StatusCode != 201 {
			t.Fatalf("create subtask %q: got %d; body: %s", title, resp.StatusCode, body)
		}
	}

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", parent.ID), nil))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if dup.Title != "Parent (2)" {
		t.Errorf("title: got %q, want %q", dup.Title, "Parent (2)")
	}
	// The duplicate response surfaces the cloned subtasks inline.
	if dup.Subtasks == nil || len(dup.Subtasks.Items) != 2 {
		t.Fatalf("response subtasks: got %v, want 2", dup.Subtasks)
	}

	// The clone must carry its own copies of both subtasks, not share the originals.
	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", dup.ID), nil))
	if resp2.StatusCode != 200 {
		t.Fatalf("list subtasks: got %d; body: %s", resp2.StatusCode, body2)
	}
	var page dto.PagedResponse[dto.TaskDTO]
	if err := json.Unmarshal(body2, &page); err != nil {
		t.Fatalf("parse subtasks: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("cloned subtasks: got %d, want 2", len(page.Items))
	}
	got := map[string]bool{}
	for _, s := range page.Items {
		got[s.Title] = true
		if s.ParentID == nil || *s.ParentID != dup.ID {
			t.Errorf("subtask %q parentId: got %v, want %d", s.Title, s.ParentID, dup.ID)
		}
	}
	if !got["Child A"] || !got["Child B"] {
		t.Errorf("subtask titles: got %v, want Child A and Child B", got)
	}
}

func TestTaskDuplicate_CompletedWithExpiredDueAt_ClearsDueAt(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	url := fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{
		"title": "Past due task", "dueAt": "2020-01-15T10:00:00.000Z",
	}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var task dto.TaskDTO
	if err := json.Unmarshal(body, &task); err != nil {
		t.Fatalf("parse: %v", err)
	}

	respC, bodyC := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/complete", task.ID), nil))
	if respC.StatusCode != 200 {
		t.Fatalf("complete: got %d, want 200; body: %s", respC.StatusCode, bodyC)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID), nil))
	if resp2.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp2.StatusCode, body2)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body2, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if dup.DueAt != nil {
		t.Errorf("dueAt: got %v, want nil for a clone of a completed task with an expired due date", dup.DueAt)
	}
}

func TestTaskDuplicate_CompletedWithFutureDueAt_KeepsDueAt(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	url := fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{
		"title": "Future due task", "dueAt": "2099-01-15T10:00:00.000Z",
	}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var task dto.TaskDTO
	if err := json.Unmarshal(body, &task); err != nil {
		t.Fatalf("parse: %v", err)
	}

	respC, bodyC := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/complete", task.ID), nil))
	if respC.StatusCode != 200 {
		t.Fatalf("complete: got %d, want 200; body: %s", respC.StatusCode, bodyC)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID), nil))
	if resp2.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp2.StatusCode, body2)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body2, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if dup.DueAt == nil {
		t.Error("dueAt: got nil, want the future due date to be preserved")
	}
}

// The complexity flag describes the work itself, so a clone must carry it —
// including on cloned subtasks, which are copied verbatim.
func TestTaskDuplicate_CopiesIsComplex(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")

	url := fmt.Sprintf("/api/v1/contexts/%d/tasks", ctx.ID)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, url, map[string]any{"title": "Hard task"}))
	if resp.StatusCode != 201 {
		t.Fatalf("create: got %d; body: %s", resp.StatusCode, body)
	}
	var task dto.TaskDTO
	if err := json.Unmarshal(body, &task); err != nil {
		t.Fatalf("parse: %v", err)
	}
	respP, bodyP := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", task.ID), map[string]any{"isComplex": true}))
	if respP.StatusCode != 200 {
		t.Fatalf("patch: got %d, want 200; body: %s", respP.StatusCode, bodyP)
	}

	respS, bodyS := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", task.ID), map[string]any{"title": "Hard child"}))
	if respS.StatusCode != 201 {
		t.Fatalf("create subtask: got %d; body: %s", respS.StatusCode, bodyS)
	}
	var child dto.TaskDTO
	if err := json.Unmarshal(bodyS, &child); err != nil {
		t.Fatalf("parse subtask: %v", err)
	}
	respSP, bodySP := doReq(t, e.app, e.authedReq(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/tasks/%d", child.ID), map[string]any{"isComplex": true}))
	if respSP.StatusCode != 200 {
		t.Fatalf("patch subtask: got %d, want 200; body: %s", respSP.StatusCode, bodySP)
	}

	resp2, body2 := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", task.ID), nil))
	if resp2.StatusCode != 201 {
		t.Fatalf("duplicate: got %d, want 201; body: %s", resp2.StatusCode, body2)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body2, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !dup.IsComplex {
		t.Error("isComplex: got false, want the flag carried onto the clone")
	}
	if dup.Subtasks == nil || len(dup.Subtasks.Items) != 1 {
		t.Fatalf("subtasks: want exactly 1; body: %s", body2)
	}
	if !dup.Subtasks.Items[0].IsComplex {
		t.Error("subtask isComplex: got false, want the flag carried onto the cloned subtask")
	}
}

// The duplicate response must carry the cloned subtasks with their labels, both
// inline and when listed afterwards, so the client shows the tags without a reload.
func TestTaskDuplicate_ClonesSubtaskLabels(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	createTestLabel(t, e, "alpha")
	createTestLabel(t, e, "beta")
	parent := createTestTask(t, e, ctx.ID, "Parent")

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", parent.ID),
		map[string]any{"title": "Child", "labels": []string{"alpha", "beta"}}))
	if resp.StatusCode != 201 {
		t.Fatalf("create subtask: got %d; body: %s", resp.StatusCode, body)
	}

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", parent.ID), nil))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d; body: %s", resp.StatusCode, body)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if dup.Subtasks == nil || len(dup.Subtasks.Items) != 1 {
		t.Fatalf("response subtasks: got %v, want 1", dup.Subtasks)
	}
	if n := len(dup.Subtasks.Items[0].Labels); n != 2 {
		t.Errorf("inline subtask labels: got %d, want 2; body: %s", n, body)
	}

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet,
		fmt.Sprintf("/api/v1/tasks/%d/subtasks", dup.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("list subtasks: got %d; body: %s", resp.StatusCode, body)
	}
	var page dto.PagedResponse[dto.TaskDTO]
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("parse subtasks: %v", err)
	}
	if len(page.Items) != 1 || len(page.Items[0].Labels) != 2 {
		t.Errorf("listed subtask labels: got %+v, want 2 labels", page.Items)
	}
}

// Labels survive a duplicate at every depth of the subtree, and every surface a
// client reads the copy through — the inline subtasks, the subtask list, a single
// GET, the sync feed — agrees on them. A client that renders from any one of
// those must not show a copy that looks less tagged than it is.
func TestTaskDuplicate_SubtreeLabelsAgreeAcrossSurfaces(t *testing.T) {
	e := setupAPIEnv(t)
	c := createTestContext(t, e, "Work")
	createTestLabel(t, e, "alpha")
	createTestLabel(t, e, "beta")
	root := createTestTask(t, e, c.ID, "Root")

	addSub := func(parentID int64, title string, labels []string) dto.TaskDTO {
		t.Helper()
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
			fmt.Sprintf("/api/v1/tasks/%d/subtasks", parentID),
			map[string]any{"title": title, "labels": labels}))
		if resp.StatusCode != 201 {
			t.Fatalf("create subtask %q: got %d; body: %s", title, resp.StatusCode, body)
		}
		var out dto.TaskDTO
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("parse: %v", err)
		}
		return out
	}
	child := addSub(root.ID, "Child", []string{"alpha"})
	addSub(child.ID, "Grandchild", []string{"alpha", "beta"})
	addSub(root.ID, "Untagged", []string{})

	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/duplicate", root.ID), nil))
	if resp.StatusCode != 201 {
		t.Fatalf("duplicate: got %d; body: %s", resp.StatusCode, body)
	}
	var dup dto.TaskDTO
	if err := json.Unmarshal(body, &dup); err != nil {
		t.Fatalf("parse: %v", err)
	}

	names := func(ls []dto.LabelDTO) string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = l.Name
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	// Reads the whole copied subtree through the single-task GET, the source of truth.
	want := map[string]string{}
	var walk func(id int64)
	walk = func(id int64) {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", id), nil))
		if resp.StatusCode != 200 {
			t.Fatalf("get %d: got %d; body: %s", id, resp.StatusCode, body)
		}
		var task dto.TaskDTO
		if err := json.Unmarshal(body, &task); err != nil {
			t.Fatalf("parse: %v", err)
		}
		want[task.Title] = names(task.Labels)
		resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d/subtasks", id), nil))
		if resp.StatusCode != 200 {
			t.Fatalf("list %d: got %d; body: %s", id, resp.StatusCode, body)
		}
		var page dto.PagedResponse[dto.TaskDTO]
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatalf("parse: %v", err)
		}
		for _, s := range page.Items {
			walk(s.ID)
			if got := names(s.Labels); got != want[s.Title] {
				t.Errorf("subtask list labels for %q: got %q, want %q", s.Title, got, want[s.Title])
			}
		}
	}
	walk(dup.ID)

	expected := map[string]string{"Root (2)": "", "Child": "alpha", "Grandchild": "alpha,beta", "Untagged": ""}
	for title, labels := range expected {
		if got, ok := want[title]; !ok || got != labels {
			t.Errorf("copy of %q: labels %q (present=%v), want %q", title, got, ok, labels)
		}
	}

	// The inline subtasks in the duplicate response match what GET says.
	if dup.Subtasks == nil {
		t.Fatal("duplicate response has no inline subtasks")
	}
	for _, s := range dup.Subtasks.Items {
		if got := names(s.Labels); got != want[s.Title] {
			t.Errorf("inline subtask %q labels: got %q, want %q", s.Title, got, want[s.Title])
		}
	}

	// The sync feed, which native clients replicate from, carries the same tags
	// for each copied row as the single-task GET.
	changes := drainChanges(t, e, 0, "")
	for _, s := range dup.Subtasks.Items {
		change := lastChangeFor(t, changes, repo.SyncEntityTask, s.ID)
		var synced dto.TaskDTO
		if err := json.Unmarshal(change.Data, &synced); err != nil {
			t.Fatalf("parse synced task: %v", err)
		}
		if got := names(synced.Labels); got != want[s.Title] {
			t.Errorf("synced subtask %q labels: got %q, want %q", s.Title, got, want[s.Title])
		}
	}
}
