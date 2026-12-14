package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service/events"
)

type projectLockErrBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details struct {
			Until     string `json:"until"`
			ProjectID int64  `json:"projectId"`
		} `json:"details"`
	} `json:"error"`
}

func assertProjectLockedResponse(t *testing.T, resp *http.Response, body []byte, wantProject int64, wantUntil string) {
	t.Helper()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status: got %d, want 409; body: %s", resp.StatusCode, body)
	}
	var got projectLockErrBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if got.Error.Code != "project_locked" {
		t.Errorf("code: got %q, want project_locked", got.Error.Code)
	}
	if got.Error.Details.ProjectID != wantProject {
		t.Errorf("projectId: got %d, want %d", got.Error.Details.ProjectID, wantProject)
	}
	if got.Error.Details.Until != wantUntil {
		t.Errorf("until: got %q, want %q", got.Error.Details.Until, wantUntil)
	}
}

func lockProjectHTTP(t *testing.T, e *apiEnv, projectID int64, until string) dto.ProjectDTO {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", projectID), map[string]any{
		"until": until,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /projects/%d/lock: got %d, want 200; body: %s", projectID, resp.StatusCode, body)
	}
	var proj dto.ProjectDTO
	if err := json.Unmarshal(body, &proj); err != nil {
		t.Fatalf("parse project: %v", err)
	}
	return proj
}

func TestProjectLock_EndpointValidationExtendPatchAndScope(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := context.Background()
	c, err := e.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	proj1, err := e.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "Alpha", Color: "blue"})
	if err != nil {
		t.Fatalf("create p1: %v", err)
	}
	proj2, err := e.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "Beta", Color: "green"})
	if err != nil {
		t.Fatalf("create p2: %v", err)
	}
	p1, p2 := proj1.ID, proj2.ID

	now := time.Now().UTC()
	in3Days := now.AddDate(0, 0, 3).Format("2006-01-02")
	in10Days := now.AddDate(0, 0, 10).Format("2006-01-02")
	in2Days := now.AddDate(0, 0, 2).Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	tooFar := now.AddDate(0, 1, 2).Format("2006-01-02")

	// Past date -> 400.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", p1), map[string]any{
		"until": yesterday,
	}))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("past date: got %d, want 400; body: %s", resp.StatusCode, body)
	}

	// Over 1 month -> 400.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", p1), map[string]any{
		"until": tooFar,
	}))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("over 1 month: got %d, want 400; body: %s", resp.StatusCode, body)
	}

	// Subscribe to SSE hub to verify ScopeProjects is published on lock.
	ch, cancel := e.eventsHub.Subscribe(1, "")
	defer cancel()

	// Lock for 3 days -> 200.
	locked := lockProjectHTTP(t, e, p1, in3Days)
	wantFirst := model.FormatUTC(time.Date(now.AddDate(0, 0, 3).Year(), now.AddDate(0, 0, 3).Month(), now.AddDate(0, 0, 3).Day(), 0, 0, 0, 0, time.UTC))
	if locked.WorkLockedUntil == nil || *locked.WorkLockedUntil != wantFirst {
		t.Fatalf("workLockedUntil: got %v, want %q", locked.WorkLockedUntil, wantFirst)
	}

	// Verify SSE event published.
	select {
	case ev := <-ch:
		if ev.Scope != events.ScopeProjects {
			t.Errorf("SSE scope: got %q, want %q", ev.Scope, events.ScopeProjects)
		}
	case <-time.After(time.Second):
		t.Error("expected SSE ScopeProjects event after lock")
	}

	// Shortening -> 400.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", p1), map[string]any{
		"until": in2Days,
	}))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("shorten: got %d, want 400; body: %s", resp.StatusCode, body)
	}

	// Extending with RFC3339 -> 200.
	extended := lockProjectHTTP(t, e, p1, in10Days+"T15:30:00Z")
	wantExtended := model.FormatUTC(time.Date(now.AddDate(0, 0, 10).Year(), now.AddDate(0, 0, 10).Month(), now.AddDate(0, 0, 10).Day(), 0, 0, 0, 0, time.UTC))
	if extended.WorkLockedUntil == nil || *extended.WorkLockedUntil != wantExtended {
		t.Fatalf("extended workLockedUntil: got %v, want %q", extended.WorkLockedUntil, wantExtended)
	}

	// PATCH /projects/:id ignores workLockedUntil.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", p1), map[string]any{
		"title":           "Alpha Renamed",
		"workLockedUntil": nil,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH project: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var patched dto.ProjectDTO
	if err := json.Unmarshal(body, &patched); err != nil {
		t.Fatalf("parse patched: %v", err)
	}
	if patched.WorkLockedUntil == nil || *patched.WorkLockedUntil != wantExtended {
		t.Errorf("PATCH must not clear workLockedUntil: got %v, want %q", patched.WorkLockedUntil, wantExtended)
	}

	// Non-open project cannot be locked -> 400.
	if err := e.projects.UpdateStatus(context.Background(), p2, model.ProjectStatusArchived); err != nil {
		t.Fatalf("archive p2: %v", err)
	}
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", p2), map[string]any{
		"until": in3Days,
	}))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("lock archived project: got %d, want 400; body: %s", resp.StatusCode, body)
	}

	// Project-scoped API token: allowed for p1, forbidden for p2.
	scopedTok := issueScopedAPIToken(t, e, "p1-only", []string{auth.ScopeProjectsWrite}, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{p1},
	})
	rawBody, _ := json.Marshal(map[string]any{"until": in3Days})
	scopedReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/lock", p2), bytes.NewBuffer(rawBody))
	scopedReq.Header.Set("Content-Type", "application/json")
	scopedReq.Header.Set("Authorization", "Bearer "+scopedTok)
	resp, _ = doReq(t, e.app, scopedReq)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("scoped token locking out-of-scope project: got %d, want 403", resp.StatusCode)
	}

	// Sync snapshot exposes workLockedUntil.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/sync/snapshot", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /sync/snapshot: got %d; body: %s", resp.StatusCode, body)
	}
	var snap struct {
		Projects []dto.ProjectDTO `json:"projects"`
	}
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatalf("parse snapshot: %v", err)
	}
	var found bool
	for _, sp := range snap.Projects {
		if sp.ID == p1 {
			found = true
			if sp.WorkLockedUntil == nil || *sp.WorkLockedUntil != wantExtended {
				t.Errorf("snapshot workLockedUntil: got %v, want %q", sp.WorkLockedUntil, wantExtended)
			}
		}
	}
	if !found {
		t.Errorf("project %d missing from sync snapshot", p1)
	}
}

func TestProjectLock_EnforcesTaskOperationsAndOverridesExemptions(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := context.Background()
	c, err := e.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	lp, err := e.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "Paused", Color: "blue"})
	if err != nil {
		t.Fatalf("create locked proj: %v", err)
	}
	op, err := e.projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "Active", Color: "green"})
	if err != nil {
		t.Fatalf("create other proj: %v", err)
	}
	lockedProj, otherProj := lp.ID, op.ID

	// Mark lockedProj exempt from Today and Week locks, and activate both global locks.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", lockedProj), map[string]any{
		"todayLockExempt": true,
		"weekLockExempt":  true,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set exemptions: %d %s", resp.StatusCode, body)
	}
	lockToday(t, e)
	lockWeek(t, e)

	// Seed an already-dated task and an already-completed dated task BEFORE locking.
	dueToday := model.FormatUTC(time.Now().UTC().Add(time.Hour))
	dueFuture := model.FormatUTC(time.Now().UTC().AddDate(0, 2, 0))

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", lockedProj), map[string]any{
		"title": "Pre-existing dated",
		"dueAt": dueToday,
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create pre-existing dated: %d %s", resp.StatusCode, body)
	}
	var existingDated dto.TaskDTO
	_ = json.Unmarshal(body, &existingDated)

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", lockedProj), map[string]any{
		"title": "Completed dated",
		"dueAt": dueFuture,
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create completed dated: %d %s", resp.StatusCode, body)
	}
	var completedDated dto.TaskDTO
	_ = json.Unmarshal(body, &completedDated)
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/complete", completedDated.ID), nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete before lock: %d %s", resp.StatusCode, body)
	}

	// Lock lockedProj for 7 days.
	in7Days := time.Now().UTC().AddDate(0, 0, 7).Format("2006-01-02")
	lockedDTO := lockProjectHTTP(t, e, lockedProj, in7Days)
	wantUntil := *lockedDTO.WorkLockedUntil

	// 1. Create dated task -> 409 project_locked (even though todayLockExempt & weekLockExempt are true).
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", lockedProj), map[string]any{
		"title": "New dated",
		"dueAt": dueToday,
	}))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 2. Create week-planned task -> 409 project_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", lockedProj), map[string]any{
		"title":     "New week",
		"planState": "week",
	}))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 3. Create undated task -> 201.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", lockedProj), map[string]any{
		"title": "New undated",
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create undated: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var undated dto.TaskDTO
	_ = json.Unmarshal(body, &undated)

	// 4. PATCH undated task to add dueAt -> 409 project_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d", undated.ID), map[string]any{
		"dueAt": dueFuture,
	}))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 5. PATCH already-dated task title without touching dueAt -> 200.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d", existingDated.ID), map[string]any{
		"title": "Pre-existing dated edited",
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch title on dated task: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// 6. PATCH already-dated task to clear dueAt -> 200.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d", existingDated.ID), map[string]any{
		"dueAt": nil,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear dueAt: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// 7. Plan undated task into week -> 409 project_locked; into backlog -> 200.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/plan", undated.ID), map[string]any{
		"state": "week",
	}))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/plan", undated.ID), map[string]any{
		"state": "backlog",
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan backlog: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// 8. Complete open task -> 409 project_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/complete", undated.ID), nil))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 9. Reopen completed dated task -> 409 project_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/uncomplete", completedDated.ID), nil))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 10. Move dated task from otherProj into lockedProj -> 409 project_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", otherProj), map[string]any{
		"title": "Other dated",
		"dueAt": dueFuture,
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create other dated: %d %s", resp.StatusCode, body)
	}
	var otherDated dto.TaskDTO
	_ = json.Unmarshal(body, &otherDated)

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/move", otherDated.ID), map[string]any{
		"projectId": lockedProj,
	}))
	assertProjectLockedResponse(t, resp, body, lockedProj, wantUntil)

	// 11. Bulk complete & bulk move report project_locked per item.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/tasks/bulk/complete", map[string]any{
		"ids": []int64{undated.ID},
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bulk complete: got %d; body: %s", resp.StatusCode, body)
	}
	var bulkRes struct {
		Succeeded []int64 `json:"succeeded"`
		Failed    []struct {
			ID    int64 `json:"id"`
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		} `json:"failed"`
	}
	_ = json.Unmarshal(body, &bulkRes)
	if len(bulkRes.Failed) != 1 || bulkRes.Failed[0].Error.Code != "project_locked" {
		t.Errorf("bulk complete failed: got %+v, want project_locked", bulkRes)
	}

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/tasks/bulk/move", map[string]any{
		"ids":       []int64{otherDated.ID},
		"contextId": c.ID,
		"projectId": lockedProj,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bulk move: got %d; body: %s", resp.StatusCode, body)
	}
	bulkRes.Failed = nil
	_ = json.Unmarshal(body, &bulkRes)
	if len(bulkRes.Failed) != 1 || bulkRes.Failed[0].Error.Code != "project_locked" {
		t.Errorf("bulk move failed: got %+v, want project_locked", bulkRes)
	}

	// 12. Cancel task in locked project -> 200.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/cancel", undated.ID), nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel task: got %d, want 200; body: %s", resp.StatusCode, body)
	}
}
