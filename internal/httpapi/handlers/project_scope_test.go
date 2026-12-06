package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/lebe-dev/turboist/internal/auth"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

type scopeTestFixture struct {
	env         *apiEnv
	ctxID       int64
	labelID     int64
	inboxID     int64
	swProj      *model.Project
	genProj     *model.Project
	swSection   *model.ProjectSection
	genSection  *model.ProjectSection
	swTask      *model.Task
	swTask2     *model.Task
	genTask     *model.Task
	inboxTask   *model.Task
	contextTask *model.Task
	swTypeTok   string
	swProjTok   string
}

func setupProjectScopeFixture(t *testing.T) *scopeTestFixture {
	t.Helper()
	e := setupAPIEnv(t)
	ctx := context.Background()

	c, err := e.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	lbl, err := e.labels.Create(ctx, "backend", "green", false)
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	swProj, err := e.projects.Create(ctx, repo.CreateProject{
		ContextID: c.ID, Title: "SW App", Color: "blue", Type: model.ProjectTypeSoftware,
	})
	if err != nil {
		t.Fatalf("create sw project: %v", err)
	}
	if err := e.projects.SetLabels(ctx, swProj.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set sw project labels: %v", err)
	}
	genProj, err := e.projects.Create(ctx, repo.CreateProject{
		ContextID: c.ID, Title: "Life", Color: "red", Type: model.ProjectTypeGeneric,
	})
	if err != nil {
		t.Fatalf("create gen project: %v", err)
	}
	if err := e.projects.SetLabels(ctx, genProj.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set gen project labels: %v", err)
	}

	swSec, err := e.sections.Create(ctx, swProj.ID, "SW Sec")
	if err != nil {
		t.Fatalf("create sw section: %v", err)
	}
	genSec, err := e.sections.Create(ctx, genProj.ID, "Gen Sec")
	if err != nil {
		t.Fatalf("create gen section: %v", err)
	}

	tlabels := repo.NewTaskLabelsRepo(e.db)
	swTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &c.ID, ProjectID: &swProj.ID, SectionID: &swSec.ID},
		Title:     "SW Task 1",
	})
	if err != nil {
		t.Fatalf("create sw task 1: %v", err)
	}
	if err := tlabels.SetForTask(ctx, swTask.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set sw task labels: %v", err)
	}
	swTask2, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &c.ID, ProjectID: &swProj.ID},
		Title:     "SW Task 2",
	})
	if err != nil {
		t.Fatalf("create sw task 2: %v", err)
	}
	genTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &c.ID, ProjectID: &genProj.ID, SectionID: &genSec.ID},
		Title:     "Gen Task",
	})
	if err != nil {
		t.Fatalf("create gen task: %v", err)
	}
	if err := tlabels.SetForTask(ctx, genTask.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set gen task labels: %v", err)
	}

	var inboxID int64 = 1
	inboxTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{InboxID: &inboxID},
		Title:     "Inbox Task",
	})
	if err != nil {
		t.Fatalf("create inbox task: %v", err)
	}
	contextTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &c.ID},
		Title:     "Context Only Task",
	})
	if err != nil {
		t.Fatalf("create context task: %v", err)
	}

	issue := func(name string, scope model.ProjectScope) string {
		plain, err := auth.GenerateAPIToken()
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		hash := auth.HashAPIToken(plain, e.apiTokenSalt)
		if _, err := e.apiTokens.CreateWithProjectScope(ctx, 1, name, hash, []string{"*"}, scope); err != nil {
			t.Fatalf("create token: %v", err)
		}
		return plain
	}

	swType := model.ProjectTypeSoftware
	return &scopeTestFixture{
		env:         e,
		ctxID:       c.ID,
		labelID:     lbl.ID,
		inboxID:     inboxID,
		swProj:      swProj,
		genProj:     genProj,
		swSection:   swSec,
		genSection:  genSec,
		swTask:      swTask,
		swTask2:     swTask2,
		genTask:     genTask,
		inboxTask:   inboxTask,
		contextTask: contextTask,
		swTypeTok:   issue("sw-type", model.ProjectScope{Mode: model.ProjectScopeProjectType, ProjectType: &swType}),
		swProjTok:   issue("sw-proj", model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{swProj.ID}}),
	}
}

func assertForbidden(t *testing.T, resp *http.Response, body []byte) {
	t.Helper()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status: got %d, want 403; body: %s", resp.StatusCode, body)
	}
}

func TestProjectScope_ProjectsAndSublists(t *testing.T) {
	f := setupProjectScopeFixture(t)

	// Project creation by projects-mode token -> 403.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swProjTok, map[string]any{
		"title":       "Blocked",
		"projectType": "software",
	}))
	assertForbidden(t, resp, body)

	// Project creation by project_type=software token: omitted projectType defaults to generic -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swTypeTok, map[string]any{
		"title": "Default Generic",
	}))
	assertForbidden(t, resp, body)

	// Explicit generic -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swTypeTok, map[string]any{
		"title":       "Explicit Generic",
		"projectType": "generic",
	}))
	assertForbidden(t, resp, body)

	// Matching software -> 201.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swTypeTok, map[string]any{
		"title":       "Allowed SW",
		"color":       "blue",
		"projectType": "software",
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create matching project: got %d, want 201; body: %s", resp.StatusCode, body)
	}

	// Changing projectType on PATCH away from token's projectType -> 403 without mutating.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), f.swTypeTok, map[string]any{
		"title":       "Should Not Mutate",
		"projectType": "generic",
	}))
	assertForbidden(t, resp, body)
	gotProj, err := f.env.projects.Get(context.Background(), f.swProj.ID)
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProj.Title != "SW App" || gotProj.Type != model.ProjectTypeSoftware {
		t.Fatalf("project mutated despite 403: %+v", gotProj)
	}

	// Direct-access 403 on disallowed project endpoints.
	disallowedReqs := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), nil},
		{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/bundle", f.genProj.ID), nil},
		{http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), map[string]any{"title": "X"}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/archive", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/unarchive", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/pin", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/unpin", f.genProj.ID), nil},
		{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/sections", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/sections", f.genProj.ID), map[string]any{"title": "X"}},
		{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/tasks", f.genProj.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", f.genProj.ID), map[string]any{"title": "X"}},
	}
	for _, tc := range disallowedReqs {
		for _, tok := range []string{f.swTypeTok, f.swProjTok} {
			resp, body := doReq(t, f.env.app, tokenReq(tc.method, tc.path, tok, tc.body))
			assertForbidden(t, resp, body)
		}
	}

	// Allowed project GET succeeds.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get allowed project: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// Context & label sublists are filtered to allowed projects.
	for _, path := range []string{
		fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID),
		fmt.Sprintf("/api/v1/labels/%d/projects", f.labelID),
	} {
		resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, path, f.swProjTok, nil))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: got %d, want 200; body: %s", path, resp.StatusCode, body)
		}
		var page struct {
			Items []struct {
				ID int64 `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		if len(page.Items) != 1 || page.Items[0].ID != f.swProj.ID {
			t.Fatalf("%s: got items %+v, want [%d]", path, page.Items, f.swProj.ID)
		}
	}

	// Context tasks include both swTask and swTask2 (same allowed project), excluding genTask & contextTask.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/contexts/%d/tasks", f.ctxID), f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contexts/tasks: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var ctxTasks struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &ctxTasks); err != nil {
		t.Fatalf("unmarshal contexts/tasks: %v", err)
	}
	gotIDs := map[int64]bool{}
	for _, item := range ctxTasks.Items {
		gotIDs[item.ID] = true
	}
	if len(ctxTasks.Items) != 2 || !gotIDs[f.swTask.ID] || !gotIDs[f.swTask2.ID] {
		t.Fatalf("contexts/tasks: got items %+v, want {%d, %d}", ctxTasks.Items, f.swTask.ID, f.swTask2.ID)
	}

	// Label tasks only include swTask (swTask2 has no label, genTask is disallowed).
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/labels/%d/tasks", f.labelID), f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("labels/tasks: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var lblTasks struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &lblTasks); err != nil {
		t.Fatalf("unmarshal labels/tasks: %v", err)
	}
	if len(lblTasks.Items) != 1 || lblTasks.Items[0].ID != f.swTask.ID {
		t.Fatalf("labels/tasks: got items %+v, want [%d]", lblTasks.Items, f.swTask.ID)
	}
}

func TestProjectScope_Sections(t *testing.T) {
	f := setupProjectScopeFixture(t)

	disallowedReqs := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, fmt.Sprintf("/api/v1/sections/%d", f.genSection.ID), nil},
		{http.MethodPatch, fmt.Sprintf("/api/v1/sections/%d", f.genSection.ID), map[string]any{"title": "X"}},
		{http.MethodDelete, fmt.Sprintf("/api/v1/sections/%d", f.genSection.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/sections/%d/reorder", f.genSection.ID), map[string]any{"position": 0}},
		{http.MethodGet, fmt.Sprintf("/api/v1/sections/%d/tasks", f.genSection.ID), nil},
		{http.MethodPost, fmt.Sprintf("/api/v1/sections/%d/tasks", f.genSection.ID), map[string]any{"title": "X"}},
	}
	for _, tc := range disallowedReqs {
		resp, body := doReq(t, f.env.app, tokenReq(tc.method, tc.path, f.swProjTok, tc.body))
		assertForbidden(t, resp, body)
	}

	resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/sections/%d", f.swSection.ID), f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get allowed section: got %d, want 200; body: %s", resp.StatusCode, body)
	}
}

func TestProjectScope_TasksAndRelationsVisibility(t *testing.T) {
	f := setupProjectScopeFixture(t)
	ctx := context.Background()

	// Creating task without projectId via /contexts/:id/tasks -> 403.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/tasks", f.ctxID), f.swProjTok, map[string]any{
		"title": "Context Task",
	}))
	assertForbidden(t, resp, body)

	// Disallowed project task, inbox task, context-only task -> 403 across task endpoints.
	for _, taskID := range []int64{f.genTask.ID, f.inboxTask.ID, f.contextTask.ID} {
		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", taskID), nil},
			{http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d", taskID), map[string]any{"title": "X"}},
			{http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%d", taskID), nil},
			{http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d/subtasks", taskID), nil},
			{http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/subtasks", taskID), map[string]any{"title": "Sub"}},
			{http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/duplicate", taskID), nil},
			{http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/decompose", taskID), map[string]any{"titles": []string{"A"}}},
		} {
			resp, body := doReq(t, f.env.app, tokenReq(tc.method, tc.path, f.swProjTok, tc.body))
			assertForbidden(t, resp, body)
		}
	}

	// Relations: swTask is blocked by genTask (disallowed) and related to swTask2 (allowed).
	// GET /tasks/:id?relations=true hides genTask from relations while preserving relationSummary.
	trelRepo := repo.NewTaskRelationsRepo(f.env.db)
	if _, err := trelRepo.Create(ctx, f.genTask.ID, f.swTask.ID, model.RelationTypeBlocks); err != nil {
		t.Fatalf("create blocking relation: %v", err)
	}
	if _, err := trelRepo.Create(ctx, f.swTask.ID, f.swTask2.ID, model.RelationTypeRelated); err != nil {
		t.Fatalf("create related relation: %v", err)
	}

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d?relations=true", f.swTask.ID), f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task with relations: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var got struct {
		Relations []struct {
			Task struct {
				ID int64 `json:"id"`
			} `json:"task"`
		} `json:"relations"`
		BlockedByCount int `json:"blockedByCount"`
		RelationCount  int `json:"relationCount"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("unmarshal task: %v", err)
	}
	if len(got.Relations) != 1 || got.Relations[0].Task.ID != f.swTask2.ID {
		t.Fatalf("relations: got %+v, want only peer %d", got.Relations, f.swTask2.ID)
	}
	if got.BlockedByCount != 1 || got.RelationCount != 2 {
		t.Fatalf("relation summary counts: got blockedByCount=%d relationCount=%d, want 1 and 2", got.BlockedByCount, got.RelationCount)
	}
}

func TestProjectScope_TaskActionsAndBulk(t *testing.T) {
	f := setupProjectScopeFixture(t)
	ctx := context.Background()

	// Single-task actions on disallowed task and inbox task -> 403.
	for _, taskID := range []int64{f.genTask.ID, f.inboxTask.ID} {
		for _, tc := range []struct {
			path string
			body any
		}{
			{fmt.Sprintf("/api/v1/tasks/%d/complete", taskID), nil},
			{fmt.Sprintf("/api/v1/tasks/%d/uncomplete", taskID), nil},
			{fmt.Sprintf("/api/v1/tasks/%d/cancel", taskID), nil},
			{fmt.Sprintf("/api/v1/tasks/%d/pin", taskID), nil},
			{fmt.Sprintf("/api/v1/tasks/%d/unpin", taskID), nil},
			{fmt.Sprintf("/api/v1/tasks/%d/plan", taskID), map[string]any{"state": "week"}},
			{fmt.Sprintf("/api/v1/tasks/%d/move", taskID), map[string]any{"contextId": f.ctxID, "projectId": f.swProj.ID}},
		} {
			resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, tc.path, f.swProjTok, tc.body))
			assertForbidden(t, resp, body)
		}
	}

	// Moving allowed task to disallowed project or Inbox or context-only -> 403 without mutating.
	for _, bodyPayload := range []map[string]any{
		{"contextId": f.ctxID, "projectId": f.genProj.ID},
		{"inboxId": f.inboxID},
		{"contextId": f.ctxID},
	} {
		resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/move", f.swTask.ID), f.swProjTok, bodyPayload))
		assertForbidden(t, resp, body)
	}
	afterMove, err := f.env.tasks.Get(ctx, f.swTask.ID)
	if err != nil {
		t.Fatalf("get swTask: %v", err)
	}
	if afterMove.ProjectID == nil || *afterMove.ProjectID != f.swProj.ID {
		t.Fatalf("swTask moved despite 403: %+v", afterMove.ProjectID)
	}

	// Bulk complete with mixed allowed + disallowed -> 403 and allowed task stays open.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/bulk/complete", f.swProjTok, map[string]any{
		"ids": []int64{f.swTask.ID, f.genTask.ID},
	}))
	assertForbidden(t, resp, body)
	afterBulk, _ := f.env.tasks.Get(ctx, f.swTask.ID)
	if afterBulk.Status != model.TaskStatusOpen {
		t.Fatalf("swTask completed despite bulk 403: %s", afterBulk.Status)
	}

	// Bulk priority with mixed -> 403 and allowed task priority unchanged.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/bulk/priority", f.swProjTok, map[string]any{
		"ids":      []int64{f.swTask.ID, f.genTask.ID},
		"priority": "high",
	}))
	assertForbidden(t, resp, body)
	afterPrio, _ := f.env.tasks.Get(ctx, f.swTask.ID)
	if afterPrio.Priority != model.PriorityNone {
		t.Fatalf("swTask priority mutated despite bulk 403: %s", afterPrio.Priority)
	}

	// Bulk move to disallowed project -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/bulk/move", f.swProjTok, map[string]any{
		"ids":       []int64{f.swTask.ID},
		"contextId": f.ctxID,
		"projectId": f.genProj.ID,
	}))
	assertForbidden(t, resp, body)

	// Group tasks with disallowed project or disallowed child -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/group", f.swProjTok, map[string]any{
		"title":     "Group",
		"contextId": f.ctxID,
		"projectId": f.genProj.ID,
		"childIds":  []int64{f.swTask.ID},
	}))
	assertForbidden(t, resp, body)

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/group", f.swProjTok, map[string]any{
		"title":     "Group",
		"contextId": f.ctxID,
		"projectId": f.swProj.ID,
		"childIds":  []int64{f.swTask.ID, f.genTask.ID},
	}))
	assertForbidden(t, resp, body)
}

func TestProjectScope_RelationsTemplatesTroikiHarpoonConfig(t *testing.T) {
	f := setupProjectScopeFixture(t)
	ctx := context.Background()

	// Task relations: add between allowed + disallowed -> 403.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/relations", f.swTask.ID), f.swProjTok, map[string]any{
		"targetTaskId": f.genTask.ID,
		"type":         "related",
	}))
	assertForbidden(t, resp, body)

	// Task relations: delete existing relation whose peer is disallowed -> 403 without deleting.
	trelRepo := repo.NewTaskRelationsRepo(f.env.db)
	rel, err := trelRepo.Create(ctx, f.genTask.ID, f.swTask.ID, model.RelationTypeBlocks)
	if err != nil {
		t.Fatalf("create relation: %v", err)
	}
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%d/relations/%d", f.swTask.ID, rel.ID), f.swProjTok, nil))
	assertForbidden(t, resp, body)
	if _, err := trelRepo.GetPeerID(ctx, rel.ID, f.swTask.ID); err != nil {
		t.Fatalf("relation deleted despite 403: %v", err)
	}

	// Template instantiate into disallowed project or disallowed parent -> 403.
	tmpl, err := f.env.templates.Create(ctx, repo.TemplateInput{Name: "Tmpl"})
	if err != nil {
		t.Fatalf("create template: %v", err)
	}
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/task-templates/%d/instantiate", tmpl.ID), f.swProjTok, map[string]any{
		"projectId": f.genProj.ID,
	}))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/task-templates/%d/instantiate", tmpl.ID), f.swProjTok, map[string]any{
		"projectId": f.swProj.ID,
		"parentId":  f.genTask.ID,
	}))
	assertForbidden(t, resp, body)

	// Troiki category assignment on disallowed project -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/troiki", f.genProj.ID), f.swProjTok, map[string]any{
		"category": "important",
	}))
	assertForbidden(t, resp, body)

	// Troiki start and reset are global across all projects -> 403 for restricted
	// tokens (both project_type and projects), leaving disallowed project categories intact.
	r, b := doReq(t, f.env.app, f.env.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/troiki", f.genProj.ID), map[string]any{
		"category": "important",
	}))
	if r.StatusCode != http.StatusOK {
		t.Fatalf("jwt set troiki category: got %d; body: %s", r.StatusCode, b)
	}
	for _, tok := range []string{f.swTypeTok, f.swProjTok} {
		for _, path := range []string{"/api/v1/troiki/start", "/api/v1/troiki/reset"} {
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, path, tok, nil))
			assertForbidden(t, resp, body)
		}
	}
	gotGen, err := f.env.projects.Get(context.Background(), f.genProj.ID)
	if err != nil {
		t.Fatalf("get genProj after restricted troiki reset: %v", err)
	}
	if gotGen.TroikiCategory == nil || *gotGen.TroikiCategory != model.TroikiCategoryImportant {
		t.Fatalf("genProj troiki category was mutated by restricted token: got %v", gotGen.TroikiCategory)
	}
	// Unrestricted JWT session can start and reset Troiki.
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodPost, "/api/v1/troiki/start", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("jwt troiki start: got %d; body: %s", resp.StatusCode, body)
	}
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodPost, "/api/v1/troiki/reset", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("jwt troiki reset: got %d; body: %s", resp.StatusCode, body)
	}

	// Harpoon: attach both allowed and disallowed projects via JWT, then verify
	// restricted token sees only allowed project in /harpoon and /config without
	// pruning the disallowed one, and gets 403 on attach/detach of disallowed items.
	for _, pid := range []int64{f.swProj.ID, f.genProj.ID} {
		r, b := doReq(t, f.env.app, f.env.authedReq(t, http.MethodPost, "/api/v1/harpoon/attach", map[string]any{
			"kind": "project", "id": pid,
		}))
		if r.StatusCode != http.StatusOK {
			t.Fatalf("jwt harpoon attach: got %d; body: %s", r.StatusCode, b)
		}
	}

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/harpoon", f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get harpoon: got %d; body: %s", resp.StatusCode, body)
	}
	var hResp struct {
		Slots []struct {
			Kind string `json:"kind"`
			ID   int64  `json:"id"`
		} `json:"slots"`
	}
	if err := json.Unmarshal(body, &hResp); err != nil {
		t.Fatalf("unmarshal harpoon: %v", err)
	}
	if len(hResp.Slots) != 1 || hResp.Slots[0].ID != f.swProj.ID {
		t.Fatalf("harpoon slots: got %+v, want only project %d", hResp.Slots, f.swProj.ID)
	}

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/config", f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get config: got %d; body: %s", resp.StatusCode, body)
	}
	var cfgResp struct {
		Projects []struct {
			ID int64 `json:"id"`
		} `json:"projects"`
		Harpoon struct {
			Slots []struct {
				ID int64 `json:"id"`
			} `json:"slots"`
		} `json:"harpoon"`
	}
	if err := json.Unmarshal(body, &cfgResp); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if len(cfgResp.Projects) != 1 || cfgResp.Projects[0].ID != f.swProj.ID {
		t.Fatalf("config projects: got %+v, want [%d]", cfgResp.Projects, f.swProj.ID)
	}
	if len(cfgResp.Harpoon.Slots) != 1 || cfgResp.Harpoon.Slots[0].ID != f.swProj.ID {
		t.Fatalf("config harpoon slots: got %+v, want [%d]", cfgResp.Harpoon.Slots, f.swProj.ID)
	}

	// Verify JWT still sees both harpoon slots (disallowed ref was not pruned).
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodGet, "/api/v1/harpoon", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("jwt get harpoon: got %d; body: %s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &hResp); err != nil {
		t.Fatalf("unmarshal jwt harpoon: %v", err)
	}
	if len(hResp.Slots) != 2 {
		t.Fatalf("jwt harpoon slots pruned: got %+v, want 2", hResp.Slots)
	}

	// Harpoon attach/detach on disallowed project or task -> 403.
	for _, tc := range []struct {
		path string
		body map[string]any
	}{
		{"/api/v1/harpoon/attach", map[string]any{"kind": "project", "id": f.genProj.ID}},
		{"/api/v1/harpoon/attach", map[string]any{"kind": "task", "id": f.genTask.ID}},
		{"/api/v1/harpoon/detach", map[string]any{"kind": "project", "id": f.genProj.ID}},
		{"/api/v1/harpoon/detach", map[string]any{"kind": "task", "id": f.genTask.ID}},
	} {
		resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, tc.path, f.swProjTok, tc.body))
		assertForbidden(t, resp, body)
	}
}
