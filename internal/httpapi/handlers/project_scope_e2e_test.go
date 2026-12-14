package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
)

type e2eScopeEnv struct {
	env *apiEnv

	ctxID   int64
	labelID int64
	tmplID  int64

	swProj  *model.Project
	genProj *model.Project
	swSec   *model.ProjectSection
	genSec  *model.ProjectSection

	swTaskToday     *model.Task
	swTaskWeek      *model.Task
	swTaskBacklog   *model.Task
	swTaskPinned    *model.Task
	swTaskCompleted *model.Task
	swTaskTomorrow  *model.Task
	swTaskOverdue   *model.Task

	genTaskToday     *model.Task
	genTaskWeek      *model.Task
	genTaskBacklog   *model.Task
	genTaskPinned    *model.Task
	genTaskCompleted *model.Task
	genTaskTomorrow  *model.Task
	genTaskOverdue   *model.Task

	inboxTask *model.Task
	ctxTask   *model.Task

	swTypeTok   string
	swTypeTokID int64
	swProjTok   string
	swProjTokID int64
}

func issueAPITokenViaHTTP(t *testing.T, e *apiEnv, payload map[string]any) (int64, string) {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/api-tokens", payload))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api token: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	var out struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal api token response: %v", err)
	}
	if out.Token == "" || out.ID == 0 {
		t.Fatalf("unexpected api token response: %s", body)
	}
	return out.ID, out.Token
}

func setupProjectScopeE2E(t *testing.T) *e2eScopeEnv {
	t.Helper()
	e := setupAPIEnv(t)
	ctx := context.Background()

	c, err := e.ctxs.Create(ctx, "Work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	lbl, err := e.labels.Create(ctx, "e2e-lbl", "green", false)
	if err != nil {
		t.Fatalf("create label: %v", err)
	}

	swProj, err := e.projects.Create(ctx, repo.CreateProject{
		ContextID: c.ID, Title: "E2E SW Project", Color: "blue", Type: model.ProjectTypeSoftware,
	})
	if err != nil {
		t.Fatalf("create sw project: %v", err)
	}
	if err := e.projects.SetLabels(ctx, swProj.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set sw project labels: %v", err)
	}

	genProj, err := e.projects.Create(ctx, repo.CreateProject{
		ContextID: c.ID, Title: "E2E Gen Project", Color: "red", Type: model.ProjectTypeGeneric,
	})
	if err != nil {
		t.Fatalf("create gen project: %v", err)
	}
	if err := e.projects.SetLabels(ctx, genProj.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("set gen project labels: %v", err)
	}

	swSec, err := e.sections.Create(ctx, swProj.ID, "SW Section")
	if err != nil {
		t.Fatalf("create sw section: %v", err)
	}
	genSec, err := e.sections.Create(ctx, genProj.ID, "Gen Section")
	if err != nil {
		t.Fatalf("create gen section: %v", err)
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	yesterday := today.AddDate(0, 0, -1)

	tlabels := repo.NewTaskLabelsRepo(e.db)
	createTask := func(projID, secID *int64, title string, due *time.Time, state model.PlanState, pinned, complete bool) *model.Task {
		t.Helper()
		task, err := e.tasks.Create(ctx, repo.CreateTask{
			Placement: repo.Placement{ContextID: &c.ID, ProjectID: projID, SectionID: secID},
			Title:     title,
			DueAt:     due,
			PlanState: state,
		})
		if err != nil {
			t.Fatalf("create task %q: %v", title, err)
		}
		if err := tlabels.SetForTask(ctx, task.ID, []int64{lbl.ID}); err != nil {
			t.Fatalf("set task labels for %q: %v", title, err)
		}
		if pinned {
			resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/pin", task.ID), nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("pin task %q: got %d; body: %s", title, resp.StatusCode, body)
			}
		}
		if complete {
			resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/complete", task.ID), nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("complete task %q: got %d; body: %s", title, resp.StatusCode, body)
			}
		}
		return task
	}

	swTaskToday := createTask(&swProj.ID, &swSec.ID, "E2E SW Today", &today, model.PlanStateWeek, false, false)
	swTaskWeek := createTask(&swProj.ID, nil, "E2E SW Week", nil, model.PlanStateWeek, false, false)
	swTaskBacklog := createTask(&swProj.ID, nil, "E2E SW Backlog", nil, model.PlanStateBacklog, false, false)
	swTaskPinned := createTask(&swProj.ID, nil, "E2E SW Pinned", nil, model.PlanStateWeek, true, false)
	swTaskCompleted := createTask(&swProj.ID, nil, "E2E SW Completed", &today, model.PlanStateNone, false, true)
	swTaskTomorrow := createTask(&swProj.ID, nil, "E2E SW Tomorrow", &tomorrow, model.PlanStateNone, false, false)
	swTaskOverdue := createTask(&swProj.ID, nil, "E2E SW Overdue", &yesterday, model.PlanStateNone, false, false)

	genTaskToday := createTask(&genProj.ID, &genSec.ID, "E2E Gen Today", &today, model.PlanStateWeek, false, false)
	genTaskWeek := createTask(&genProj.ID, nil, "E2E Gen Week", nil, model.PlanStateWeek, false, false)
	genTaskBacklog := createTask(&genProj.ID, nil, "E2E Gen Backlog", nil, model.PlanStateBacklog, false, false)
	genTaskPinned := createTask(&genProj.ID, nil, "E2E Gen Pinned", nil, model.PlanStateWeek, true, false)
	genTaskCompleted := createTask(&genProj.ID, nil, "E2E Gen Completed", &today, model.PlanStateNone, false, true)
	genTaskTomorrow := createTask(&genProj.ID, nil, "E2E Gen Tomorrow", &tomorrow, model.PlanStateNone, false, false)
	genTaskOverdue := createTask(&genProj.ID, nil, "E2E Gen Overdue", &yesterday, model.PlanStateNone, false, false)

	inboxID := int64(1)
	inboxTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{InboxID: &inboxID},
		Title:     "E2E Inbox Task",
	})
	if err != nil {
		t.Fatalf("create inbox task: %v", err)
	}
	ctxTask, err := e.tasks.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &c.ID},
		Title:     "E2E Context Only Task",
	})
	if err != nil {
		t.Fatalf("create context task: %v", err)
	}

	trelRepo := repo.NewTaskRelationsRepo(e.db)
	if _, err := trelRepo.Create(ctx, genTaskToday.ID, swTaskToday.ID, model.RelationTypeBlocks); err != nil {
		t.Fatalf("create blocking relation: %v", err)
	}
	if _, err := trelRepo.Create(ctx, swTaskToday.ID, swTaskWeek.ID, model.RelationTypeRelated); err != nil {
		t.Fatalf("create related relation: %v", err)
	}

	for _, tc := range []struct {
		id  int64
		cat string
	}{
		{swProj.ID, "important"},
		{genProj.ID, "medium"},
	} {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/troiki", tc.id), map[string]any{
			"category": tc.cat,
		}))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("set troiki category for project %d: got %d; body: %s", tc.id, resp.StatusCode, body)
		}
	}

	for _, pid := range []int64{swProj.ID, genProj.ID} {
		resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/harpoon/attach", map[string]any{
			"kind": "project",
			"id":   pid,
		}))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("attach harpoon project %d: got %d; body: %s", pid, resp.StatusCode, body)
		}
	}

	tmpl, err := e.templates.Create(ctx, repo.TemplateInput{Name: "E2E Template"})
	if err != nil {
		t.Fatalf("create template: %v", err)
	}

	swTypeTokID, swTypeTok := issueAPITokenViaHTTP(t, e, map[string]any{
		"name":             "e2e-sw-type",
		"scopes":           []string{"*"},
		"projectScopeMode": "project_type",
		"projectType":      "software",
	})
	swProjTokID, swProjTok := issueAPITokenViaHTTP(t, e, map[string]any{
		"name":             "e2e-sw-proj",
		"scopes":           []string{"*"},
		"projectScopeMode": "projects",
		"projectIds":       []int64{swProj.ID},
	})

	return &e2eScopeEnv{
		env:              e,
		ctxID:            c.ID,
		labelID:          lbl.ID,
		tmplID:           tmpl.ID,
		swProj:           swProj,
		genProj:          genProj,
		swSec:            swSec,
		genSec:           genSec,
		swTaskToday:      swTaskToday,
		swTaskWeek:       swTaskWeek,
		swTaskBacklog:    swTaskBacklog,
		swTaskPinned:     swTaskPinned,
		swTaskCompleted:  swTaskCompleted,
		swTaskTomorrow:   swTaskTomorrow,
		swTaskOverdue:    swTaskOverdue,
		genTaskToday:     genTaskToday,
		genTaskWeek:      genTaskWeek,
		genTaskBacklog:   genTaskBacklog,
		genTaskPinned:    genTaskPinned,
		genTaskCompleted: genTaskCompleted,
		genTaskTomorrow:  genTaskTomorrow,
		genTaskOverdue:   genTaskOverdue,
		inboxTask:        inboxTask,
		ctxTask:          ctxTask,
		swTypeTok:        swTypeTok,
		swTypeTokID:      swTypeTokID,
		swProjTok:        swProjTok,
		swProjTokID:      swProjTokID,
	}
}

func assertIDsSet(t *testing.T, label string, got []int64, want ...int64) {
	t.Helper()
	gotSet := make(map[int64]bool, len(got))
	for _, id := range got {
		gotSet[id] = true
	}
	wantSet := make(map[int64]bool, len(want))
	for _, id := range want {
		wantSet[id] = true
	}
	if len(got) != len(want) {
		t.Fatalf("%s: got IDs %v, want %v", label, got, want)
	}
	for id := range wantSet {
		if !gotSet[id] {
			t.Fatalf("%s: missing expected ID %d in %v (want %v)", label, id, got, want)
		}
	}
}

func extractIDs(items []struct {
	ID int64 `json:"id"`
}) []int64 {
	out := make([]int64, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func TestProjectScopeE2E_ListAndAggregateFiltering(t *testing.T) {
	f := setupProjectScopeE2E(t)

	for _, tok := range []struct {
		name  string
		token string
	}{
		{"project_type", f.swTypeTok},
		{"projects", f.swProjTok},
	} {
		t.Run(tok.name, func(t *testing.T) {
			// /api/v1/projects
			resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/projects", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /projects: got %d; body: %s", resp.StatusCode, body)
			}
			var projList struct {
				Items []struct {
					ID int64 `json:"id"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &projList); err != nil {
				t.Fatalf("unmarshal /projects: %v", err)
			}
			assertIDsSet(t, "/projects", extractIDs(projList.Items), f.swProj.ID)

			// /api/v1/projects/stats
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/projects/stats", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /projects/stats: got %d; body: %s", resp.StatusCode, body)
			}
			var projStats struct {
				Items []struct {
					ProjectID int64 `json:"projectId"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &projStats); err != nil {
				t.Fatalf("unmarshal /projects/stats: %v", err)
			}
			if len(projStats.Items) != 1 || projStats.Items[0].ProjectID != f.swProj.ID {
				t.Fatalf("/projects/stats: got %+v, want only project %d", projStats.Items, f.swProj.ID)
			}

			// /api/v1/tasks/today
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/tasks/today", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /tasks/today: got %d; body: %s", resp.StatusCode, body)
			}
			var todayResp struct {
				Today struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"today"`
				Overdue struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"overdue"`
				CompletedToday struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"completedToday"`
			}
			if err := json.Unmarshal(body, &todayResp); err != nil {
				t.Fatalf("unmarshal /tasks/today: %v", err)
			}
			assertIDsSet(t, "/tasks/today.today", extractIDs(todayResp.Today.Items), f.swTaskToday.ID)
			assertIDsSet(t, "/tasks/today.overdue", extractIDs(todayResp.Overdue.Items), f.swTaskOverdue.ID)
			assertIDsSet(t, "/tasks/today.completedToday", extractIDs(todayResp.CompletedToday.Items), f.swTaskCompleted.ID)

			// /api/v1/tasks/week, /backlog, /pinned, /completed, /tomorrow, /overdue
			nowWD := time.Now().UTC().Weekday()
			wantWeek := []int64{f.swTaskToday.ID, f.swTaskWeek.ID, f.swTaskPinned.ID}
			if nowWD != time.Monday {
				wantWeek = append(wantWeek, f.swTaskOverdue.ID)
			}
			if nowWD != time.Sunday {
				wantWeek = append(wantWeek, f.swTaskTomorrow.ID)
			}
			viewCases := []struct {
				path string
				want []int64
			}{
				{"/api/v1/tasks/week", wantWeek},
				{"/api/v1/tasks/backlog", []int64{f.swTaskBacklog.ID}},
				{"/api/v1/tasks/pinned", []int64{f.swTaskPinned.ID}},
				{"/api/v1/tasks/completed", []int64{f.swTaskCompleted.ID}},
				{"/api/v1/tasks/tomorrow", []int64{f.swTaskTomorrow.ID}},
				{"/api/v1/tasks/overdue", []int64{f.swTaskOverdue.ID}},
			}
			for _, vc := range viewCases {
				resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, vc.path, tok.token, nil))
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("GET %s: got %d; body: %s", vc.path, resp.StatusCode, body)
				}
				var list struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				}
				if err := json.Unmarshal(body, &list); err != nil {
					t.Fatalf("unmarshal %s: %v", vc.path, err)
				}
				assertIDsSet(t, vc.path, extractIDs(list.Items), vc.want...)
			}

			// /api/v1/stats/sidebar
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/stats/sidebar", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /stats/sidebar: got %d; body: %s", resp.StatusCode, body)
			}
			var sidebar struct {
				PlanStats struct {
					Week    int `json:"week"`
					Backlog int `json:"backlog"`
				} `json:"planStats"`
				InboxStats struct {
					Count int `json:"count"`
				} `json:"inboxStats"`
				Pinned struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"pinned"`
			}
			if err := json.Unmarshal(body, &sidebar); err != nil {
				t.Fatalf("unmarshal /stats/sidebar: %v", err)
			}
			if sidebar.PlanStats.Week != 3 || sidebar.PlanStats.Backlog != 1 {
				t.Fatalf("/stats/sidebar planStats: got %+v, want week=3 backlog=1", sidebar.PlanStats)
			}
			if sidebar.InboxStats.Count != 0 {
				t.Fatalf("/stats/sidebar inboxStats.count: got %d, want 0", sidebar.InboxStats.Count)
			}
			assertIDsSet(t, "/stats/sidebar.pinned", extractIDs(sidebar.Pinned.Items), f.swTaskPinned.ID)

			// /api/v1/stats/week-summary
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/stats/week-summary", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /stats/week-summary: got %d; body: %s", resp.StatusCode, body)
			}
			var weekSum struct {
				Stats struct {
					CompletedCount int `json:"completedCount"`
					PlannedOpen    int `json:"plannedOpen"`
					Overdue        int `json:"overdue"`
				} `json:"stats"`
				Completed []struct {
					ID int64 `json:"id"`
				} `json:"completed"`
			}
			if err := json.Unmarshal(body, &weekSum); err != nil {
				t.Fatalf("unmarshal /stats/week-summary: %v", err)
			}
			if weekSum.Stats.CompletedCount != 1 || weekSum.Stats.PlannedOpen != 3 || weekSum.Stats.Overdue != 1 {
				t.Fatalf("/stats/week-summary stats: got %+v, want completed=1 plannedOpen=3 overdue=1", weekSum.Stats)
			}
			assertIDsSet(t, "/stats/week-summary.completed", extractIDs(weekSum.Completed), f.swTaskCompleted.ID)

			// /api/v1/search
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/search?q=E2E&type=all", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /search: got %d; body: %s", resp.StatusCode, body)
			}
			var searchResp struct {
				Tasks struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"tasks"`
				Projects struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				} `json:"projects"`
			}
			if err := json.Unmarshal(body, &searchResp); err != nil {
				t.Fatalf("unmarshal /search: %v", err)
			}
			assertIDsSet(t, "/search.projects", extractIDs(searchResp.Projects.Items), f.swProj.ID)
			assertIDsSet(
				t,
				"/search.tasks",
				extractIDs(searchResp.Tasks.Items),
				f.swTaskToday.ID,
				f.swTaskWeek.ID,
				f.swTaskBacklog.ID,
				f.swTaskPinned.ID,
				f.swTaskCompleted.ID,
				f.swTaskTomorrow.ID,
				f.swTaskOverdue.ID,
			)

			// /api/v1/contexts/:id/projects and /api/v1/labels/:id/projects
			for _, path := range []string{
				fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID),
				fmt.Sprintf("/api/v1/labels/%d/projects", f.labelID),
			} {
				resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, path, tok.token, nil))
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("GET %s: got %d; body: %s", path, resp.StatusCode, body)
				}
				var p struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				}
				if err := json.Unmarshal(body, &p); err != nil {
					t.Fatalf("unmarshal %s: %v", path, err)
				}
				assertIDsSet(t, path, extractIDs(p.Items), f.swProj.ID)
			}

			// /api/v1/contexts/:id/tasks and /api/v1/labels/:id/tasks (open tasks only by default)
			for _, path := range []string{
				fmt.Sprintf("/api/v1/contexts/%d/tasks", f.ctxID),
				fmt.Sprintf("/api/v1/labels/%d/tasks", f.labelID),
			} {
				resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, path, tok.token, nil))
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("GET %s: got %d; body: %s", path, resp.StatusCode, body)
				}
				var p struct {
					Items []struct {
						ID int64 `json:"id"`
					} `json:"items"`
				}
				if err := json.Unmarshal(body, &p); err != nil {
					t.Fatalf("unmarshal %s: %v", path, err)
				}
				assertIDsSet(
					t,
					path,
					extractIDs(p.Items),
					f.swTaskToday.ID,
					f.swTaskWeek.ID,
					f.swTaskBacklog.ID,
					f.swTaskPinned.ID,
					f.swTaskCompleted.ID,
					f.swTaskTomorrow.ID,
					f.swTaskOverdue.ID,
				)
			}

			// /api/v1/labels/stats
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/labels/stats", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /labels/stats: got %d; body: %s", resp.StatusCode, body)
			}
			var lblStats struct {
				Items []struct {
					Label struct {
						ID int64 `json:"id"`
					} `json:"label"`
					TotalTasks int `json:"totalTasks"`
					OpenTasks  int `json:"openTasks"`
					Overdue    int `json:"overdue"`
					Projects   int `json:"projects"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &lblStats); err != nil {
				t.Fatalf("unmarshal /labels/stats: %v", err)
			}
			if len(lblStats.Items) != 1 || lblStats.Items[0].Label.ID != f.labelID {
				t.Fatalf("/labels/stats items: got %+v", lblStats.Items)
			}
			st := lblStats.Items[0]
			if st.TotalTasks != 7 || st.OpenTasks != 6 || st.Overdue != 1 || st.Projects != 1 {
				t.Fatalf("/labels/stats counts: got %+v, want total=7 open=6 overdue=1 projects=1", st)
			}

			// /api/v1/troiki
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/troiki", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /troiki: got %d; body: %s", resp.StatusCode, body)
			}
			var troikiResp struct {
				Important struct {
					Projects []struct {
						ID int64 `json:"id"`
					} `json:"projects"`
				} `json:"important"`
				Medium struct {
					Projects []struct {
						ID int64 `json:"id"`
					} `json:"projects"`
				} `json:"medium"`
				Rest struct {
					Projects []struct {
						ID int64 `json:"id"`
					} `json:"projects"`
				} `json:"rest"`
			}
			if err := json.Unmarshal(body, &troikiResp); err != nil {
				t.Fatalf("unmarshal /troiki: %v", err)
			}
			assertIDsSet(t, "/troiki.important", extractIDs(troikiResp.Important.Projects), f.swProj.ID)
			if len(troikiResp.Medium.Projects) != 0 || len(troikiResp.Rest.Projects) != 0 {
				t.Fatalf("/troiki disallowed slots not empty: medium=%+v rest=%+v", troikiResp.Medium.Projects, troikiResp.Rest.Projects)
			}

			// /api/v1/harpoon
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/harpoon", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /harpoon: got %d; body: %s", resp.StatusCode, body)
			}
			var harpoonResp struct {
				Slots []struct {
					ID int64 `json:"id"`
				} `json:"slots"`
			}
			if err := json.Unmarshal(body, &harpoonResp); err != nil {
				t.Fatalf("unmarshal /harpoon: %v", err)
			}
			assertIDsSet(t, "/harpoon.slots", extractIDs(harpoonResp.Slots), f.swProj.ID)

			// /api/v1/config
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/config", tok.token, nil))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /config: got %d; body: %s", resp.StatusCode, body)
			}
			var cfgResp struct {
				Projects []struct {
					ID int64 `json:"id"`
				} `json:"projects"`
				PinnedTasks []struct {
					ID int64 `json:"id"`
				} `json:"pinnedTasks"`
				Harpoon struct {
					Slots []struct {
						ID int64 `json:"id"`
					} `json:"slots"`
				} `json:"harpoon"`
			}
			if err := json.Unmarshal(body, &cfgResp); err != nil {
				t.Fatalf("unmarshal /config: %v", err)
			}
			assertIDsSet(t, "/config.projects", extractIDs(cfgResp.Projects), f.swProj.ID)
			assertIDsSet(t, "/config.pinnedTasks", extractIDs(cfgResp.PinnedTasks), f.swTaskPinned.ID)
			assertIDsSet(t, "/config.harpoon.slots", extractIDs(cfgResp.Harpoon.Slots), f.swProj.ID)
		})
	}
}

func TestProjectScopeE2E_DirectAccessAndInboxSyncAndGlobalMetadata(t *testing.T) {
	f := setupProjectScopeE2E(t)

	for _, tok := range []struct {
		name  string
		token string
	}{
		{"project_type", f.swTypeTok},
		{"projects", f.swProjTok},
	} {
		t.Run(tok.name, func(t *testing.T) {
			// Direct access 403.
			for _, tc := range []struct {
				method string
				path   string
				body   any
			}{
				{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), nil},
				{http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/bundle", f.genProj.ID), nil},
				{http.MethodGet, fmt.Sprintf("/api/v1/sections/%d", f.genSec.ID), nil},
				{http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", f.genTaskToday.ID), nil},
				{http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", f.inboxTask.ID), nil},
				{http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", f.ctxTask.ID), nil},
				// Inbox & Sync 403.
				{http.MethodGet, "/api/v1/inbox", nil},
				{http.MethodPost, "/api/v1/inbox/tasks", map[string]any{"title": "Blocked"}},
				{http.MethodGet, "/api/v1/inbox/processing", nil},
				{http.MethodGet, "/api/v1/sync/changes", nil},
				{http.MethodGet, "/api/v1/sync/snapshot", nil},
			} {
				resp, body := doReq(t, f.env.app, tokenReq(tc.method, tc.path, tok.token, tc.body))
				assertForbidden(t, resp, body)
			}

			// Relation peer hiding with preserved relationSummary.
			resp, body := doReq(t, f.env.app, tokenReq(
				http.MethodGet,
				fmt.Sprintf("/api/v1/tasks/%d?relations=true", f.swTaskToday.ID),
				tok.token,
				nil,
			))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET /tasks/:id?relations=true: got %d; body: %s", resp.StatusCode, body)
			}
			var relTask struct {
				Relations []struct {
					Task struct {
						ID int64 `json:"id"`
					} `json:"task"`
				} `json:"relations"`
				BlockedByCount int `json:"blockedByCount"`
				RelationCount  int `json:"relationCount"`
			}
			if err := json.Unmarshal(body, &relTask); err != nil {
				t.Fatalf("unmarshal task with relations: %v", err)
			}
			if len(relTask.Relations) != 1 || relTask.Relations[0].Task.ID != f.swTaskWeek.ID {
				t.Fatalf("relations: got %+v, want only peer %d", relTask.Relations, f.swTaskWeek.ID)
			}
			if relTask.BlockedByCount != 1 || relTask.RelationCount != 2 {
				t.Fatalf("relation summary: got blockedByCount=%d relationCount=%d, want 1 and 2", relTask.BlockedByCount, relTask.RelationCount)
			}

			// Global metadata access succeeds.
			for _, path := range []string{
				"/api/v1/contexts",
				"/api/v1/labels",
				"/api/v1/task-templates",
				"/api/v1/settings",
				"/api/v1/app-settings",
				"/api/v1/state",
			} {
				resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, path, tok.token, nil))
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("GET %s: got %d, want 200; body: %s", path, resp.StatusCode, body)
				}
			}
		})
	}
}

func TestProjectScopeE2E_MutationBoundaries(t *testing.T) {
	f := setupProjectScopeE2E(t)
	ctx := context.Background()

	// Project creation with project_type=software token:
	// matching software -> 201, generic -> 403, omitted (defaults to generic) -> 403.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swTypeTok, map[string]any{
		"title":       "E2E Created SW",
		"color":       "blue",
		"projectType": "software",
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create matching software project: got %d, want 201; body: %s", resp.StatusCode, body)
	}
	for _, payload := range []map[string]any{
		{"title": "Explicit Generic", "projectType": "generic"},
		{"title": "Omitted Type"},
	} {
		resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swTypeTok, payload))
		assertForbidden(t, resp, body)
	}

	// Project creation with projects-mode token -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swProjTok, map[string]any{
		"title":       "Blocked Projects Mode",
		"projectType": "software",
	}))
	assertForbidden(t, resp, body)

	// Changing projectType outside project_type token's allowed type -> 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), f.swTypeTok, map[string]any{
		"projectType": "generic",
	}))
	assertForbidden(t, resp, body)
	gotProj, err := f.env.projects.Get(ctx, f.swProj.ID)
	if err != nil {
		t.Fatalf("get swProj: %v", err)
	}
	if gotProj.Type != model.ProjectTypeSoftware {
		t.Fatalf("swProj type mutated despite 403: %s", gotProj.Type)
	}

	for _, tok := range []struct {
		name  string
		token string
	}{
		{"project_type", f.swTypeTok},
		{"projects", f.swProjTok},
	} {
		t.Run(tok.name, func(t *testing.T) {
			// Creating task without projectId -> 403.
			resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/tasks", f.ctxID), tok.token, map[string]any{
				"title": "No Project",
			}))
			assertForbidden(t, resp, body)

			// Moving task to disallowed project or Inbox -> 403.
			for _, movePayload := range []map[string]any{
				{"contextId": f.ctxID, "projectId": f.genProj.ID},
				{"inboxId": 1},
			} {
				resp, body := doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/move", f.swTaskToday.ID), tok.token, movePayload))
				assertForbidden(t, resp, body)
			}

			// Bulk action with disallowed task -> 403 and zero mutations.
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, "/api/v1/tasks/bulk/complete", tok.token, map[string]any{
				"ids": []int64{f.swTaskToday.ID, f.genTaskToday.ID},
			}))
			assertForbidden(t, resp, body)
			afterBulk, err := f.env.tasks.Get(ctx, f.swTaskToday.ID)
			if err != nil {
				t.Fatalf("get swTaskToday: %v", err)
			}
			if afterBulk.Status != model.TaskStatusOpen {
				t.Fatalf("swTaskToday mutated despite bulk 403: %s", afterBulk.Status)
			}

			// Template instantiation into disallowed project -> 403.
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/task-templates/%d/instantiate", f.tmplID), tok.token, map[string]any{
				"projectId": f.genProj.ID,
			}))
			assertForbidden(t, resp, body)

			// Task relations with disallowed peer -> 403.
			resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/relations", f.swTaskToday.ID), tok.token, map[string]any{
				"targetTaskId": f.genTaskToday.ID,
				"type":         "related",
			}))
			assertForbidden(t, resp, body)
		})
	}
}

func TestProjectScopeE2E_DynamicNewProjectVisibility(t *testing.T) {
	f := setupProjectScopeE2E(t)

	createViaJWT := func(title, projectType string) int64 {
		t.Helper()
		resp, body := doReq(t, f.env.app, f.env.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), map[string]any{
			"title":       title,
			"color":       "blue",
			"projectType": projectType,
		}))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("jwt create project %q: got %d; body: %s", title, resp.StatusCode, body)
		}
		var out struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("unmarshal created project: %v", err)
		}
		return out.ID
	}

	dynSWID := createViaJWT("Dynamic SW", "software")
	dynGenID := createViaJWT("Dynamic Gen", "generic")

	// project_type=software token immediately sees dynSW and gets 200 on direct GET.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/projects", f.swTypeTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /projects: got %d; body: %s", resp.StatusCode, body)
	}
	var projList struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &projList); err != nil {
		t.Fatalf("unmarshal /projects: %v", err)
	}
	assertIDsSet(t, "dynamic /projects", extractIDs(projList.Items), f.swProj.ID, dynSWID)

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", dynSWID), f.swTypeTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET dynamic sw project: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// New generic project remains hidden and 403 on direct GET.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", dynGenID), f.swTypeTok, nil))
	assertForbidden(t, resp, body)
}

func TestProjectScopeE2E_FailClosedDeletion(t *testing.T) {
	f := setupProjectScopeE2E(t)

	// Delete the only project referenced by swProjTok via JWT.
	resp, body := doReq(t, f.env.app, f.env.authedReq(t, http.MethodDelete, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), nil))
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("jwt delete swProj: got %d; body: %s", resp.StatusCode, body)
	}

	// Token now sees empty lists across project and task endpoints.
	for _, path := range []string{
		"/api/v1/projects",
		"/api/v1/tasks/week",
		"/api/v1/tasks/backlog",
	} {
		resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, path, f.swProjTok, nil))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s after deletion: got %d; body: %s", path, resp.StatusCode, body)
		}
		var list struct {
			Items []struct {
				ID int64 `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		if len(list.Items) != 0 {
			t.Fatalf("%s after deletion: got %+v, want []", path, list.Items)
		}
	}

	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/tasks/today", f.swProjTok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /tasks/today after deletion: got %d; body: %s", resp.StatusCode, body)
	}
	var todayResp struct {
		Today struct {
			Items []json.RawMessage `json:"items"`
		} `json:"today"`
	}
	if err := json.Unmarshal(body, &todayResp); err != nil {
		t.Fatalf("unmarshal /tasks/today: %v", err)
	}
	if len(todayResp.Today.Items) != 0 {
		t.Fatalf("/tasks/today after deletion: got %d items, want 0", len(todayResp.Today.Items))
	}

	// GET /api/v1/api-tokens shows projectScopeMode: "projects" and projectIds: [].
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodGet, "/api/v1/api-tokens", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api-tokens: got %d; body: %s", resp.StatusCode, body)
	}
	var tokList []struct {
		ID               int64   `json:"id"`
		ProjectScopeMode string  `json:"projectScopeMode"`
		ProjectIDs       []int64 `json:"projectIds"`
	}
	if err := json.Unmarshal(body, &tokList); err != nil {
		t.Fatalf("unmarshal /api-tokens: %v", err)
	}
	found := false
	for _, tk := range tokList {
		if tk.ID == f.swProjTokID {
			found = true
			if tk.ProjectScopeMode != "projects" || len(tk.ProjectIDs) != 0 {
				t.Fatalf("api token after project deletion: got mode=%q ids=%v, want mode=\"projects\" ids=[]", tk.ProjectScopeMode, tk.ProjectIDs)
			}
		}
	}
	if !found {
		t.Fatalf("api token %d not found in GET /api-tokens", f.swProjTokID)
	}

	// Direct access and project creation remain 403.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), f.swProjTok, nil))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/contexts/%d/projects", f.ctxID), f.swProjTok, map[string]any{
		"title":       "Blocked After Deletion",
		"projectType": "software",
	}))
	assertForbidden(t, resp, body)
}

func TestProjectScope_E2E_LiveTokenPermissionUpdate(t *testing.T) {
	f := setupProjectScopeE2E(t)

	tokID, tok := issueAPITokenViaHTTP(t, f.env, map[string]any{
		"name":             "live-update-tok",
		"scopes":           []string{"projects:read", "tasks:read"},
		"projectScopeMode": "project_type",
		"projectType":      "software",
	})
	patchURL := fmt.Sprintf("/api/v1/api-tokens/%d", tokID)

	// Initial state: software project allowed, generic project and inbox forbidden, tasks:write forbidden.
	resp, body := doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), tok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("initial GET swProj: got %d; body: %s", resp.StatusCode, body)
	}
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), tok, nil))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/inbox", tok, nil))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", f.swProj.ID), tok, map[string]any{
		"title": "Blocked write",
	}))
	assertForbidden(t, resp, body)

	perms := mcpPermissions(t, f.env.app, tok)
	if perms.FullAccess {
		t.Fatalf("initial FullAccess = true, want false")
	}
	if !slices.Equal(perms.GrantedScopes, []string{"projects:read", "tasks:read"}) {
		t.Fatalf("initial GrantedScopes = %v", perms.GrantedScopes)
	}
	if perms.ProjectScopeMode != model.ProjectScopeProjectType || perms.ProjectType == nil || *perms.ProjectType != model.ProjectTypeSoftware {
		t.Fatalf("initial ProjectScope = (%q, %v), want (project_type, software)", perms.ProjectScopeMode, perms.ProjectType)
	}

	// Switch token to explicit genProj + tasks:write via PATCH.
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodPatch, patchURL, map[string]any{
		"scopes":           []string{"projects:read", "tasks:read", "tasks:write"},
		"projectScopeMode": "projects",
		"projectIds":       []int64{f.genProj.ID},
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH to projects: got %d; body: %s", resp.StatusCode, body)
	}

	// Immediately enforced: genProj allowed + writable, swProj and inbox forbidden.
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID), tok, nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("after PATCH GET genProj: got %d; body: %s", resp.StatusCode, body)
	}
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID), tok, nil))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, "/api/v1/inbox", tok, nil))
	assertForbidden(t, resp, body)
	resp, body = doReq(t, f.env.app, tokenReq(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", f.genProj.ID), tok, map[string]any{
		"title": "Allowed after PATCH",
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("after PATCH POST genProj task: got %d; body: %s", resp.StatusCode, body)
	}

	perms = mcpPermissions(t, f.env.app, tok)
	if perms.FullAccess {
		t.Fatalf("after PATCH FullAccess = true, want false")
	}
	if !slices.Equal(perms.GrantedScopes, []string{"projects:read", "tasks:read", "tasks:write"}) {
		t.Fatalf("after PATCH GrantedScopes = %v", perms.GrantedScopes)
	}
	if perms.ProjectScopeMode != model.ProjectScopeProjects || perms.ProjectType != nil || !slices.Equal(perms.ProjectIDs, []int64{f.genProj.ID}) {
		t.Fatalf("after PATCH ProjectScope = (%q, %v, %v)", perms.ProjectScopeMode, perms.ProjectType, perms.ProjectIDs)
	}

	// Widen token to wildcard + all projects via PATCH.
	resp, body = doReq(t, f.env.app, f.env.authedReq(t, http.MethodPatch, patchURL, map[string]any{
		"scopes":           []string{"*"},
		"projectScopeMode": "all",
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH to all: got %d; body: %s", resp.StatusCode, body)
	}

	// Immediately enforced: both projects and inbox are accessible, MCP reports fullAccess=true.
	for _, path := range []string{
		fmt.Sprintf("/api/v1/projects/%d", f.swProj.ID),
		fmt.Sprintf("/api/v1/projects/%d", f.genProj.ID),
		"/api/v1/inbox",
	} {
		resp, body = doReq(t, f.env.app, tokenReq(http.MethodGet, path, tok, nil))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("after widen GET %s: got %d; body: %s", path, resp.StatusCode, body)
		}
	}

	perms = mcpPermissions(t, f.env.app, tok)
	if !perms.FullAccess {
		t.Fatalf("after widen FullAccess = false, want true")
	}
	if !slices.Equal(perms.GrantedScopes, []string{"*"}) {
		t.Fatalf("after widen GrantedScopes = %v", perms.GrantedScopes)
	}
	if perms.ProjectScopeMode != model.ProjectScopeAll || perms.ProjectType != nil || len(perms.ProjectIDs) != 0 {
		t.Fatalf("after widen ProjectScope = (%q, %v, %v)", perms.ProjectScopeMode, perms.ProjectType, perms.ProjectIDs)
	}
}
