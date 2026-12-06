package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/httpapi"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

type inboxResp struct {
	Count                 int           `json:"count"`
	WarnThresholdExceeded bool          `json:"warnThresholdExceeded"`
	Tasks                 []dto.TaskDTO `json:"tasks"`
}

func TestInboxGet_Empty(t *testing.T) {
	e := setupAPIEnv(t)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/inbox/", nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result inboxResp
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v — body: %s", err, body)
	}
	if result.Count != 0 {
		t.Errorf("count: got %d, want 0", result.Count)
	}
	if result.WarnThresholdExceeded {
		t.Error("warnThresholdExceeded: got true, want false")
	}
	if len(result.Tasks) != 0 {
		t.Errorf("tasks: got %d, want 0", len(result.Tasks))
	}
}

func TestInboxCreateTask_Success(t *testing.T) {
	e := setupAPIEnv(t)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/inbox/tasks", map[string]any{
		"title":       "Inbox task",
		"description": "do it",
	}))
	if resp.StatusCode != 201 {
		t.Fatalf("got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var result dto.TaskDTO
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Title != "Inbox task" {
		t.Errorf("title: got %q, want %q", result.Title, "Inbox task")
	}
	if result.InboxID == nil {
		t.Error("inboxId: got nil, want non-nil")
	}
}

func TestInboxCreateTask_Validation(t *testing.T) {
	e := setupAPIEnv(t)
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/inbox/tasks", map[string]any{
		"title": "",
	}))
	if resp.StatusCode != 400 {
		t.Fatalf("got %d, want 400; body: %s", resp.StatusCode, body)
	}
}

func TestInboxGet_WarnThreshold(t *testing.T) {
	e := setupAPIEnv(t)
	// Threshold is 5 in test config; need strictly more than 5 to exceed it.
	for range 6 {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/inbox/tasks", map[string]any{
			"title": "Inbox task",
		}))
		if resp.StatusCode != 201 {
			t.Fatalf("create task: got %d; body: %s", resp.StatusCode, body)
		}
	}
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/inbox/", nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result inboxResp
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !result.WarnThresholdExceeded {
		t.Error("warnThresholdExceeded: got false, want true")
	}
	if result.Count != 6 {
		t.Errorf("count: got %d, want 6", result.Count)
	}
}

func TestInboxGet_WarnThreshold_AtThresholdNotExceeded(t *testing.T) {
	e := setupAPIEnv(t)
	// Exactly at threshold (5) should NOT trigger warning.
	for range 5 {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/inbox/tasks", map[string]any{
			"title": "Inbox task",
		}))
		if resp.StatusCode != 201 {
			t.Fatalf("create task: got %d; body: %s", resp.StatusCode, body)
		}
	}
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/inbox/", nil))
	if resp.StatusCode != 200 {
		t.Fatalf("got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var result inboxResp
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.WarnThresholdExceeded {
		t.Error("warnThresholdExceeded: got true, want false (at threshold, not exceeded)")
	}
}

func TestInbox_ProjectScope(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := context.Background()
	c, err := e.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	p, err := e.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "Proj", Color: "red"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	issueScoped := func(name string, scope model.ProjectScope) string {
		plain, err := auth.GenerateAPIToken()
		if err != nil {
			t.Fatalf("generate api token: %v", err)
		}
		hash := auth.HashAPIToken(plain, e.apiTokenSalt)
		if _, err := e.apiTokens.CreateWithProjectScope(ctx, 1, name, hash, []string{"*"}, scope); err != nil {
			t.Fatalf("create api token: %v", err)
		}
		return plain
	}

	sw := model.ProjectTypeSoftware
	allTok := issueScoped("all", model.ProjectScope{Mode: model.ProjectScopeAll})
	typeTok := issueScoped("type", model.ProjectScope{Mode: model.ProjectScopeProjectType, ProjectType: &sw})
	projTok := issueScoped("proj", model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{p.ID}})

	routes := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
	}{
		{"get_inbox", http.MethodGet, "/api/v1/inbox/", nil, http.StatusOK},
		{"create_inbox_task", http.MethodPost, "/api/v1/inbox/tasks", map[string]any{"title": "task"}, http.StatusCreated},
	}

	creds := []struct {
		name    string
		req     func(method, path string, body any) *http.Request
		allowed bool
	}{
		{"jwt", func(method, path string, body any) *http.Request { return e.authedReq(t, method, path, body) }, true},
		{"all_token", func(method, path string, body any) *http.Request { return tokenReq(method, path, allTok, body) }, true},
		{"project_type_token", func(method, path string, body any) *http.Request { return tokenReq(method, path, typeTok, body) }, false},
		{"projects_token", func(method, path string, body any) *http.Request { return tokenReq(method, path, projTok, body) }, false},
	}

	for _, cred := range creds {
		for _, rt := range routes {
			t.Run(cred.name+"/"+rt.name, func(t *testing.T) {
				resp, body := doReq(t, e.app, cred.req(rt.method, rt.path, rt.body))
				if cred.allowed {
					if resp.StatusCode != rt.wantStatus {
						t.Fatalf("status: got %d, want %d; body: %s", resp.StatusCode, rt.wantStatus, body)
					}
					return
				}
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("status: got %d, want 403; body: %s", resp.StatusCode, body)
				}
				var errResp struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(body, &errResp); err != nil {
					t.Fatalf("decode error: %v", err)
				}
				if errResp.Error.Code != httpapi.CodeForbidden {
					t.Errorf("error code: got %q, want %q", errResp.Error.Code, httpapi.CodeForbidden)
				}
			})
		}
	}
}
