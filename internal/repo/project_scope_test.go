package repo

import (
	"context"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/model"
)

func TestProjectScopeCond_Predicates(t *testing.T) {
	bg := context.Background()

	if cond, args := projectScopeCond(bg, "p"); cond != "" || args != nil {
		t.Fatalf("absent scope: got (%q, %v), want (\"\", nil)", cond, args)
	}
	if cond, args := taskProjectScopeCond(bg, "t"); cond != "" || args != nil {
		t.Fatalf("absent task scope: got (%q, %v), want (\"\", nil)", cond, args)
	}

	allCtx := model.WithProjectScope(bg, model.ProjectScope{Mode: model.ProjectScopeAll})
	if cond, args := projectScopeCond(allCtx, "p"); cond != "" || args != nil {
		t.Fatalf("all scope: got (%q, %v), want (\"\", nil)", cond, args)
	}
	if cond, args := taskProjectScopeCond(allCtx, ""); cond != "" || args != nil {
		t.Fatalf("all task scope: got (%q, %v), want (\"\", nil)", cond, args)
	}

	sw := model.ProjectTypeSoftware
	typeCtx := model.WithProjectScope(bg, model.ProjectScope{
		Mode:        model.ProjectScopeProjectType,
		ProjectType: &sw,
	})
	if cond, args := projectScopeCond(typeCtx, "p"); cond != "p.project_type = ?" || len(args) != 1 || args[0] != "software" {
		t.Fatalf("project_type project cond: got (%q, %v)", cond, args)
	}
	if cond, args := taskProjectScopeCond(typeCtx, "t"); cond != "t.project_id IS NOT NULL AND t.project_id IN (SELECT id FROM projects WHERE project_type = ?)" || len(args) != 1 || args[0] != "software" {
		t.Fatalf("project_type task cond: got (%q, %v)", cond, args)
	}

	idsCtx := model.WithProjectScope(bg, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{3, 7},
	})
	if cond, args := projectScopeCond(idsCtx, ""); cond != "id IN (?,?)" || len(args) != 2 || args[0] != int64(3) || args[1] != int64(7) {
		t.Fatalf("projects cond: got (%q, %v)", cond, args)
	}
	if cond, args := taskProjectScopeCond(idsCtx, "t"); cond != "t.project_id IS NOT NULL AND t.project_id IN (?,?)" || len(args) != 2 || args[0] != int64(3) || args[1] != int64(7) {
		t.Fatalf("projects task cond: got (%q, %v)", cond, args)
	}

	emptyCtx := model.WithProjectScope(bg, model.ProjectScope{
		Mode:       model.ProjectScopeProjects,
		ProjectIDs: []int64{},
	})
	if cond, args := projectScopeCond(emptyCtx, "p"); cond != "1 = 0" || args != nil {
		t.Fatalf("empty projects cond: got (%q, %v), want (\"1 = 0\", nil)", cond, args)
	}
	if cond, args := taskProjectScopeCond(emptyCtx, "t"); cond != "1 = 0" || args != nil {
		t.Fatalf("empty projects task cond: got (%q, %v), want (\"1 = 0\", nil)", cond, args)
	}
}

func TestProjectScope_RepoQueries(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	// Fixture creates project "alpha" (generic) in f.contextID.
	// Create a software project and a second generic project.
	swType := model.ProjectTypeSoftware
	genType := model.ProjectTypeGeneric
	pGen1 := f.projectID
	pSw, err := f.projects.Create(ctx, CreateProject{
		ContextID: f.contextID,
		Title:     "beta-sw",
		Color:     "green",
		Type:      swType,
	})
	if err != nil {
		t.Fatalf("create software project: %v", err)
	}
	pGen2, err := f.projects.Create(ctx, CreateProject{
		ContextID: f.contextID,
		Title:     "gamma-gen",
		Color:     "red",
		Type:      genType,
	})
	if err != nil {
		t.Fatalf("create generic project 2: %v", err)
	}

	// Pin both pSw and pGen2, and set troiki category on them.
	if err := f.projects.SetPinned(ctx, pSw.ID, true); err != nil {
		t.Fatalf("pin pSw: %v", err)
	}
	if err := f.projects.SetPinned(ctx, pGen2.ID, true); err != nil {
		t.Fatalf("pin pGen2: %v", err)
	}
	if _, err := f.projects.Update(ctx, pSw.ID, ProjectUpdate{TroikiCategory: ptr(model.TroikiCategoryImportant)}); err != nil {
		t.Fatalf("troiki pSw: %v", err)
	}
	if _, err := f.projects.Update(ctx, pGen2.ID, ProjectUpdate{TroikiCategory: ptr(model.TroikiCategoryImportant)}); err != nil {
		t.Fatalf("troiki pGen2: %v", err)
	}

	// Sections for pSw and pGen2.
	secSw, err := f.sections.Create(ctx, pSw.ID, "sec-sw")
	if err != nil {
		t.Fatalf("create section sw: %v", err)
	}
	secGen2, err := f.sections.Create(ctx, pGen2.ID, "sec-gen2")
	if err != nil {
		t.Fatalf("create section gen2: %v", err)
	}

	// Shared label on projects and tasks.
	lbl, err := f.labels.Create(ctx, "shared-lbl", "blue", false)
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	plRepo := NewProjectLabelsRepo(f.db)
	if err := plRepo.SetForProject(ctx, pSw.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("label pSw: %v", err)
	}
	if err := plRepo.SetForProject(ctx, pGen2.ID, []int64{lbl.ID}); err != nil {
		t.Fatalf("label pGen2: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayDue := todayStart.Add(10 * time.Hour)
	tomorrowDue := todayStart.Add(34 * time.Hour)
	overdueDue := todayStart.Add(-24 * time.Hour)
	weekEnd := todayStart.Add(7 * 24 * time.Hour)

	createScopedTask := func(contextID, projectID, sectionID, inboxID *int64, title string, due *time.Time, plan model.PlanState, pinned bool, troiki *model.TroikiCategory) *model.Task {
		t.Helper()
		task, err := f.tasks.Create(ctx, CreateTask{
			Placement: Placement{
				ContextID: contextID,
				ProjectID: projectID,
				SectionID: sectionID,
				InboxID:   inboxID,
			},
			Title:     title,
			DueAt:     due,
			PlanState: plan,
		})
		if err != nil {
			t.Fatalf("create task %q: %v", title, err)
		}
		if troiki != nil {
			if _, err := f.tasks.Update(ctx, task.ID, TaskUpdate{TroikiCategory: troiki}); err != nil {
				t.Fatalf("troiki task %q: %v", title, err)
			}
		}
		if pinned {
			if err := f.tasks.SetPinned(ctx, task.ID, true); err != nil {
				t.Fatalf("pin task %q: %v", title, err)
			}
		}
		if err := f.tlabels.SetForTask(ctx, task.ID, []int64{lbl.ID}); err != nil {
			t.Fatalf("label task %q: %v", title, err)
		}
		return task
	}

	// Create tasks in pSw, pGen1, pGen2, plus an inbox task and a bare context task.
	tSwToday := createScopedTask(&f.contextID, &pSw.ID, &secSw.ID, nil, "match sw today", &todayDue, model.PlanStateWeek, true, ptr(model.TroikiCategoryImportant))
	_ = createScopedTask(&f.contextID, &pSw.ID, nil, nil, "match sw tomorrow", &tomorrowDue, model.PlanStateNone, false, nil)
	_ = createScopedTask(&f.contextID, &pSw.ID, nil, nil, "match sw overdue", &overdueDue, model.PlanStateBacklog, false, nil)

	tGen1Today := createScopedTask(&f.contextID, &pGen1, &f.sectionID, nil, "match gen1 today", &todayDue, model.PlanStateWeek, true, ptr(model.TroikiCategoryImportant))
	_ = createScopedTask(&f.contextID, &pGen2.ID, &secGen2.ID, nil, "match gen2 backlog", &overdueDue, model.PlanStateBacklog, true, nil)

	inboxID := int64(1)
	_ = createScopedTask(nil, nil, nil, &inboxID, "match inbox", nil, model.PlanStateNone, false, nil)
	_ = createScopedTask(&f.contextID, nil, nil, nil, "match bare context", nil, model.PlanStateNone, false, nil)

	// Completed tasks for ActivityStats and ListCompletedInRange.
	completedAt := todayStart.Add(-2 * time.Hour)
	tSwDone := createScopedTask(&f.contextID, &pSw.ID, nil, nil, "match sw done", nil, model.PlanStateNone, false, nil)
	if _, err := f.tasks.Update(ctx, tSwDone.ID, TaskUpdate{Status: ptr(model.TaskStatusCompleted), CompletedAt: &completedAt}); err != nil {
		t.Fatalf("complete sw task: %v", err)
	}
	tGen2Done := createScopedTask(&f.contextID, &pGen2.ID, nil, nil, "match gen2 done", nil, model.PlanStateNone, false, nil)
	if _, err := f.tasks.Update(ctx, tGen2Done.ID, TaskUpdate{Status: ptr(model.TaskStatusCompleted), CompletedAt: &completedAt}); err != nil {
		t.Fatalf("complete gen2 task: %v", err)
	}

	// Cross-project relation: tGen1Today blocks tSwToday.
	if _, err := f.trelations.Create(ctx, tGen1Today.ID, tSwToday.ID, model.RelationTypeBlocks); err != nil {
		t.Fatalf("create relation: %v", err)
	}

	search := NewSearchRepo(f.tasks, f.projects)

	allCtx := model.WithProjectScope(ctx, model.ProjectScope{Mode: model.ProjectScopeAll})
	swCtx := model.WithProjectScope(ctx, model.ProjectScope{Mode: model.ProjectScopeProjectType, ProjectType: &swType})
	projCtx := model.WithProjectScope(ctx, model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{pSw.ID}})
	emptyCtx := model.WithProjectScope(ctx, model.ProjectScope{Mode: model.ProjectScopeProjects, ProjectIDs: []int64{}})

	// 1. Projects list / label / troiki / stats / search.
	assertProjectCount := func(name string, c context.Context, want int) {
		t.Helper()
		items, total, err := f.projects.List(c, ProjectListFilter{}, Page{Limit: 100})
		if err != nil {
			t.Fatalf("%s List: %v", name, err)
		}
		if total != want || len(items) != want {
			t.Errorf("%s List: got len=%d total=%d, want %d", name, len(items), total, want)
		}
	}
	assertProjectCount("all", allCtx, 3)
	assertProjectCount("project_type(sw)", swCtx, 1)
	assertProjectCount("projects(pSw)", projCtx, 1)
	assertProjectCount("empty", emptyCtx, 0)

	if _, total, err := f.projects.ListByLabel(swCtx, lbl.ID, Page{Limit: 100}); err != nil || total != 1 {
		t.Errorf("ListByLabel(sw): got total=%d err=%v, want 1", total, err)
	}
	if _, total, err := f.projects.ListByLabel(emptyCtx, lbl.ID, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListByLabel(empty): got total=%d err=%v, want 0", total, err)
	}

	if _, total, err := f.projects.ListByTroikiCategory(swCtx, model.TroikiCategoryImportant); err != nil || total != 1 {
		t.Errorf("projects.ListByTroikiCategory(sw): got total=%d err=%v, want 1", total, err)
	}
	if n, err := f.projects.CountOpenByTroikiCategory(emptyCtx, model.TroikiCategoryImportant); err != nil || n != 0 {
		t.Errorf("projects.CountOpenByTroikiCategory(empty): got %d err=%v, want 0", n, err)
	}

	if _, total, err := search.SearchProjects(swCtx, "gen", Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("SearchProjects(sw, 'gen'): got total=%d err=%v, want 0", total, err)
	}
	if _, total, err := search.SearchProjects(swCtx, "beta", Page{Limit: 100}); err != nil || total != 1 {
		t.Errorf("SearchProjects(sw, 'beta'): got total=%d err=%v, want 1", total, err)
	}
	if _, total, err := search.SearchProjects(emptyCtx, "beta", Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("SearchProjects(empty, 'beta'): got total=%d err=%v, want 0", total, err)
	}

	if acts, err := f.projects.ActivityStats(swCtx, labelUsageRanges(now)); err != nil || len(acts) != 1 || acts[0].ProjectID != pSw.ID {
		t.Errorf("ActivityStats(sw): got %+v err=%v, want only pSw", acts, err)
	}
	if acts, err := f.projects.ActivityStats(emptyCtx, labelUsageRanges(now)); err != nil || len(acts) != 0 {
		t.Errorf("ActivityStats(empty): got %+v err=%v, want empty", acts, err)
	}

	// 2. Sections.
	if _, total, err := f.sections.ListByProject(swCtx, pGen2.ID, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListByProject(sw, pGen2): got total=%d err=%v, want 0", total, err)
	}
	if _, total, err := f.sections.ListByProject(swCtx, pSw.ID, Page{Limit: 100}); err != nil || total != 1 {
		t.Errorf("ListByProject(sw, pSw): got total=%d err=%v, want 1", total, err)
	}

	// 3. Task views & counters.
	checkTasks := func(name string, c context.Context, wantToday, wantTomorrow, wantOverdue, wantWeek, wantBacklog, wantPinned, wantCompleted, wantInbox, wantSearch int) {
		t.Helper()
		if _, total, err := f.tasks.ListToday(c, todayStart, TaskFilter{}, Page{Limit: 100}); err != nil || total != wantToday {
			t.Errorf("%s ListToday: got %d err=%v, want %d", name, total, err, wantToday)
		}
		if _, total, err := f.tasks.ListTomorrow(c, todayStart, TaskFilter{}, Page{Limit: 100}); err != nil || total != wantTomorrow {
			t.Errorf("%s ListTomorrow: got %d err=%v, want %d", name, total, err, wantTomorrow)
		}
		if _, total, err := f.tasks.ListOverdue(c, todayStart, TaskFilter{}, Page{Limit: 100}); err != nil || total != wantOverdue {
			t.Errorf("%s ListOverdue: got %d err=%v, want %d", name, total, err, wantOverdue)
		}
		if items, total, err := f.tasks.ListWeek(c, todayStart, weekEnd, TaskFilter{}); err != nil || total != wantWeek || len(items) < wantWeek {
			t.Errorf("%s ListWeek: got len=%d total=%d err=%v, want total=%d", name, len(items), total, err, wantWeek)
		}
		if _, total, err := f.tasks.ListBacklog(c, TaskFilter{}); err != nil || total != wantBacklog {
			t.Errorf("%s ListBacklog: got %d err=%v, want %d", name, total, err, wantBacklog)
		}
		if _, total, err := f.tasks.ListPinned(c, TaskFilter{}); err != nil || total != wantPinned {
			t.Errorf("%s ListPinned: got %d err=%v, want %d", name, total, err, wantPinned)
		}
		if _, total, err := f.tasks.ListCompletedInRange(c, todayStart.Add(-24*time.Hour), todayStart, TaskFilter{}, Page{Limit: 100}); err != nil || total != wantCompleted {
			t.Errorf("%s ListCompletedInRange: got %d err=%v, want %d", name, total, err, wantCompleted)
		}
		if _, total, err := f.tasks.ListInbox(c, TaskFilter{}, Page{Limit: 100}); err != nil || total != wantInbox {
			t.Errorf("%s ListInbox: got %d err=%v, want %d", name, total, err, wantInbox)
		}
		if _, total, err := search.SearchTasks(c, "match", Page{Limit: 100}); err != nil || total != wantSearch {
			t.Errorf("%s SearchTasks: got %d err=%v, want %d", name, total, err, wantSearch)
		}
	}

	checkTasks("all", allCtx, 2, 1, 2, 2, 2, 3, 2, 1, 9)
	checkTasks("project_type(sw)", swCtx, 1, 1, 1, 1, 1, 1, 1, 0, 4)
	checkTasks("projects(pSw)", projCtx, 1, 1, 1, 1, 1, 1, 1, 0, 4)
	checkTasks("empty", emptyCtx, 0, 0, 0, 0, 0, 0, 0, 0, 0)

	// Sub-lists: context, project, section, label, troiki, ListByProjectIDs.
	if _, total, err := f.tasks.ListByContext(swCtx, f.contextID, true, TaskFilter{}, Page{Limit: 100}); err != nil || total != 4 {
		t.Errorf("ListByContext(sw, withinProject=true): got %d err=%v, want 4", total, err)
	}
	if _, total, err := f.tasks.ListByContext(swCtx, f.contextID, false, TaskFilter{}, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListByContext(sw, withinProject=false): got %d err=%v, want 0", total, err)
	}
	if _, total, err := f.tasks.ListByProject(swCtx, pGen1, TaskFilter{}, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListByProject(sw, pGen1): got %d err=%v, want 0", total, err)
	}
	if _, total, err := f.tasks.ListBySection(swCtx, f.sectionID, TaskFilter{}, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListBySection(sw, f.sectionID): got %d err=%v, want 0", total, err)
	}
	if _, total, err := f.tasks.ListByLabel(swCtx, lbl.ID, TaskFilter{}, Page{Limit: 100}); err != nil || total != 4 {
		t.Errorf("ListByLabel(sw): got %d err=%v, want 4", total, err)
	}
	if _, total, err := f.tasks.ListByLabel(emptyCtx, lbl.ID, TaskFilter{}, Page{Limit: 100}); err != nil || total != 0 {
		t.Errorf("ListByLabel(empty): got %d err=%v, want 0", total, err)
	}
	if _, total, err := f.tasks.ListByTroikiCategory(swCtx, model.TroikiCategoryImportant); err != nil || total != 1 {
		t.Errorf("tasks.ListByTroikiCategory(sw): got %d err=%v, want 1", total, err)
	}
	if byProj, err := f.tasks.ListByProjectIDs(swCtx, []int64{pSw.ID, pGen1}); err != nil || len(byProj[pSw.ID]) != 4 || len(byProj[pGen1]) != 0 {
		t.Errorf("ListByProjectIDs(sw): got pSw=%d pGen1=%d err=%v", len(byProj[pSw.ID]), len(byProj[pGen1]), err)
	}

	// Scalar counts.
	checkCounts := func(name string, c context.Context, wWeek, wBacklog, wInbox, wOverdue, wPinT, wPinP, wTroiki int) {
		t.Helper()
		if n, err := f.tasks.CountWeek(c); err != nil || n != wWeek {
			t.Errorf("%s CountWeek: got %d err=%v, want %d", name, n, err, wWeek)
		}
		if n, err := f.tasks.CountBacklog(c); err != nil || n != wBacklog {
			t.Errorf("%s CountBacklog: got %d err=%v, want %d", name, n, err, wBacklog)
		}
		if n, err := f.tasks.CountInbox(c); err != nil || n != wInbox {
			t.Errorf("%s CountInbox: got %d err=%v, want %d", name, n, err, wInbox)
		}
		if n, err := f.tasks.CountOverdue(c, todayStart); err != nil || n != wOverdue {
			t.Errorf("%s CountOverdue: got %d err=%v, want %d", name, n, err, wOverdue)
		}
		if n, err := f.tasks.CountPinnedTasks(c); err != nil || n != wPinT {
			t.Errorf("%s CountPinnedTasks: got %d err=%v, want %d", name, n, err, wPinT)
		}
		if n, err := f.tasks.CountPinnedProjects(c); err != nil || n != wPinP {
			t.Errorf("%s CountPinnedProjects: got %d err=%v, want %d", name, n, err, wPinP)
		}
		if n, err := f.tasks.CountOpenByTroikiCategory(c, model.TroikiCategoryImportant); err != nil || n != wTroiki {
			t.Errorf("%s tasks.CountOpenByTroikiCategory: got %d err=%v, want %d", name, n, err, wTroiki)
		}
	}
	checkCounts("all", allCtx, 2, 2, 1, 2, 3, 2, 2)
	checkCounts("project_type(sw)", swCtx, 1, 1, 0, 1, 1, 1, 1)
	checkCounts("projects(pSw)", projCtx, 1, 1, 0, 1, 1, 1, 1)
	checkCounts("empty", emptyCtx, 0, 0, 0, 0, 0, 0, 0)

	// 4. Label UsageStats: all labels returned, counts scoped.
	usageSw, err := f.labels.UsageStats(swCtx, labelUsageRanges(now), todayStart, 100)
	if err != nil || len(usageSw) != 1 || usageSw[0].TotalTasks != 4 || usageSw[0].Projects != 1 {
		t.Errorf("UsageStats(sw): got %+v err=%v, want TotalTasks=4 Projects=1", usageSw, err)
	}
	usageEmpty, err := f.labels.UsageStats(emptyCtx, labelUsageRanges(now), todayStart, 100)
	if err != nil || len(usageEmpty) != 1 || usageEmpty[0].TotalTasks != 0 || usageEmpty[0].Projects != 0 {
		t.Errorf("UsageStats(empty): got %+v err=%v, want TotalTasks=0 Projects=0", usageEmpty, err)
	}

	// 5. Task relations: ListForTask hides disallowed peer, RelationSummary stays truthful.
	gotSwTask, err := f.tasks.GetWithRelations(swCtx, tSwToday.ID)
	if err != nil {
		t.Fatalf("GetWithRelations(sw): %v", err)
	}
	if len(gotSwTask.Relations) != 0 {
		t.Errorf("GetWithRelations(sw): expected disallowed peer omitted from Relations, got %+v", gotSwTask.Relations)
	}
	if gotSwTask.RelationSummary.BlockedByOpen != 1 {
		t.Errorf("GetWithRelations(sw): expected BlockedByOpen=1 preserved, got %+v", gotSwTask.RelationSummary)
	}
	gotAllTask, err := f.tasks.GetWithRelations(allCtx, tSwToday.ID)
	if err != nil {
		t.Fatalf("GetWithRelations(all): %v", err)
	}
	if len(gotAllTask.Relations) != 1 {
		t.Errorf("GetWithRelations(all): expected 1 relation, got %d", len(gotAllTask.Relations))
	}
}
