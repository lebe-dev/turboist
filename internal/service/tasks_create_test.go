package service_test

import (
	"context"
	"sort"
	"testing"

	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
)

func setupTaskService(t *testing.T, autoLabels []model.AutoLabelRule) (*service.TaskService, *repo.TaskRepo, *repo.ContextRepo, *repo.LabelRepo, *repo.ProjectRepo) {
	t.Helper()
	d := setupTestDB(t)
	tlabels := repo.NewTaskLabelsRepo(d)
	tasks := repo.NewTaskRepo(d, tlabels, repo.NewTaskRelationsRepo(d))
	plabels := repo.NewProjectLabelsRepo(d)
	projects := repo.NewProjectRepo(d, plabels)
	labels := repo.NewLabelRepo(d)
	ctxs := repo.NewContextRepo(d)
	appSettings := repo.NewAppSettingsRepo(d)
	if autoLabels != nil {
		if err := appSettings.Set(context.Background(), &model.AppSettings{AutoLabels: autoLabels}); err != nil {
			t.Fatalf("seed app settings: %v", err)
		}
	}
	auto := service.NewAutoLabelsService(labels, appSettings)
	svc := service.NewTaskService(tasks, projects, tlabels, auto)
	return svc, tasks, ctxs, labels, projects
}

func TestTaskService_Create_NoLabels(t *testing.T) {
	svc, _, ctxs, _, _ := setupTaskService(t, nil)
	ctx := context.Background()

	c, _ := ctxs.Create(ctx, "work", "blue", false)
	cid := c.ID

	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid},
		Title:     "simple",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if task.Title != "simple" {
		t.Errorf("title: got %q", task.Title)
	}
	if len(task.Labels) != 0 {
		t.Errorf("labels: got %v, want empty", task.Labels)
	}
}

func TestTaskService_Create_WithExplicitLabels(t *testing.T) {
	svc, _, ctxs, labels, _ := setupTaskService(t, nil)
	ctx := context.Background()

	_, _ = labels.Create(ctx, "x", "blue", false)
	c, _ := ctxs.Create(ctx, "work", "blue", false)
	cid := c.ID

	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid},
		Title:     "t",
	}, []string{"x"}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(task.Labels) != 1 || task.Labels[0].Name != "x" {
		t.Errorf("labels: got %v, want [x]", task.Labels)
	}
}

func TestTaskService_Create_WithAutoLabel(t *testing.T) {
	d := setupTestDB(t)
	tlabels := repo.NewTaskLabelsRepo(d)
	tasks := repo.NewTaskRepo(d, tlabels, repo.NewTaskRelationsRepo(d))
	plabels := repo.NewProjectLabelsRepo(d)
	projects := repo.NewProjectRepo(d, plabels)
	labels := repo.NewLabelRepo(d)
	ctxs := repo.NewContextRepo(d)
	appSettings := repo.NewAppSettingsRepo(d)
	ctx := context.Background()

	urgentLabel, err := labels.Create(ctx, "urgent", "red", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	if err := appSettings.Set(ctx, &model.AppSettings{AutoLabels: []model.AutoLabelRule{
		{Mask: "urgent", LabelIDs: []int64{urgentLabel.ID}, IgnoreCase: true},
	}}); err != nil {
		t.Fatalf("seed app settings: %v", err)
	}
	auto := service.NewAutoLabelsService(labels, appSettings)
	svc := service.NewTaskService(tasks, projects, tlabels, auto)

	c, _ := ctxs.Create(ctx, "work", "blue", false)
	cid := c.ID

	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid},
		Title:     "urgent thing",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(task.Labels) != 1 || task.Labels[0].Name != "urgent" {
		t.Errorf("labels: got %v, want [urgent]", task.Labels)
	}
}

// taskLabelNames returns the sorted label names of a task.
func taskLabelNames(task *model.Task) []string {
	names := make([]string, len(task.Labels))
	for i, l := range task.Labels {
		names[i] = l.Name
	}
	sort.Strings(names)
	return names
}

func TestTaskService_Create_InheritsProjectLabels(t *testing.T) {
	svc, _, ctxs, labels, projects := setupTaskService(t, nil)
	ctx := context.Background()

	garden, err := labels.Create(ctx, "garden", "green", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	p, err := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := projects.SetLabels(ctx, p.ID, []int64{garden.ID}); err != nil {
		t.Fatalf("attach project labels: %v", err)
	}

	cid, pid := c.ID, p.ID
	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "plant",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := taskLabelNames(task); len(got) != 1 || got[0] != "garden" {
		t.Errorf("labels: got %v, want [garden]", got)
	}
}

func TestTaskService_Create_InheritsParentLabels(t *testing.T) {
	svc, _, ctxs, labels, _ := setupTaskService(t, nil)
	ctx := context.Background()

	if _, err := labels.Create(ctx, "alpha", "blue", false); err != nil {
		t.Fatalf("seed label: %v", err)
	}
	if _, err := labels.Create(ctx, "beta", "blue", false); err != nil {
		t.Fatalf("seed label: %v", err)
	}
	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	cid := c.ID
	parent, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid},
		Title:     "parent",
	}, []string{"alpha", "beta"}, nil)
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}

	parentID := parent.ID
	child, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ParentID: &parentID},
		Title:     "child",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if got := taskLabelNames(child); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Errorf("labels: got %v, want [alpha beta]", got)
	}
}

func TestTaskService_Create_UntaggedParentBlocksProjectLabels(t *testing.T) {
	svc, _, ctxs, labels, projects := setupTaskService(t, nil)
	ctx := context.Background()

	garden, err := labels.Create(ctx, "garden", "green", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	p, err := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := projects.SetLabels(ctx, p.ID, []int64{garden.ID}); err != nil {
		t.Fatalf("attach project labels: %v", err)
	}

	cid, pid := c.ID, p.ID
	parent, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "parent",
	}, []string{}, nil)
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if len(parent.Labels) != 0 {
		t.Fatalf("parent labels: got %v, want none", taskLabelNames(parent))
	}

	parentID := parent.ID
	child, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid, ParentID: &parentID},
		Title:     "child",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if got := taskLabelNames(child); len(got) != 0 {
		t.Errorf("labels: got %v, want none (parent labels win over project labels)", got)
	}
}

func TestTaskService_Create_ExplicitEmptyLabelsDisableInheritance(t *testing.T) {
	svc, _, ctxs, labels, projects := setupTaskService(t, nil)
	ctx := context.Background()

	garden, err := labels.Create(ctx, "garden", "green", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	p, err := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := projects.SetLabels(ctx, p.ID, []int64{garden.ID}); err != nil {
		t.Fatalf("attach project labels: %v", err)
	}

	cid, pid := c.ID, p.ID
	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "untagged",
	}, []string{}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := taskLabelNames(task); len(got) != 0 {
		t.Errorf("labels: got %v, want none", got)
	}
}

func TestTaskService_Create_ExplicitLabelsReplaceProjectLabels(t *testing.T) {
	svc, _, ctxs, labels, projects := setupTaskService(t, nil)
	ctx := context.Background()

	garden, err := labels.Create(ctx, "garden", "green", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	if _, err := labels.Create(ctx, "urgent", "red", false); err != nil {
		t.Fatalf("seed label: %v", err)
	}
	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	p, err := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := projects.SetLabels(ctx, p.ID, []int64{garden.ID}); err != nil {
		t.Fatalf("attach project labels: %v", err)
	}

	cid, pid := c.ID, p.ID
	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "fix",
	}, []string{"urgent"}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := taskLabelNames(task); len(got) != 1 || got[0] != "urgent" {
		t.Errorf("labels: got %v, want [urgent]", got)
	}
}

func TestTaskService_Create_AutoLabelsAddToInheritedLabels(t *testing.T) {
	d := setupTestDB(t)
	tlabels := repo.NewTaskLabelsRepo(d)
	tasks := repo.NewTaskRepo(d, tlabels, repo.NewTaskRelationsRepo(d))
	plabels := repo.NewProjectLabelsRepo(d)
	projects := repo.NewProjectRepo(d, plabels)
	labels := repo.NewLabelRepo(d)
	ctxs := repo.NewContextRepo(d)
	appSettings := repo.NewAppSettingsRepo(d)
	ctx := context.Background()

	garden, err := labels.Create(ctx, "garden", "green", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	urgent, err := labels.Create(ctx, "urgent", "red", false)
	if err != nil {
		t.Fatalf("seed label: %v", err)
	}
	if err := appSettings.Set(ctx, &model.AppSettings{AutoLabels: []model.AutoLabelRule{
		{Mask: "urgent", LabelIDs: []int64{urgent.ID}, IgnoreCase: true},
	}}); err != nil {
		t.Fatalf("seed app settings: %v", err)
	}
	auto := service.NewAutoLabelsService(labels, appSettings)
	svc := service.NewTaskService(tasks, projects, tlabels, auto)

	c, err := ctxs.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	p, err := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := projects.SetLabels(ctx, p.ID, []int64{garden.ID}); err != nil {
		t.Fatalf("attach project labels: %v", err)
	}

	cid, pid := c.ID, p.ID
	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "urgent plant",
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := taskLabelNames(task); len(got) != 2 || got[0] != "garden" || got[1] != "urgent" {
		t.Errorf("labels: got %v, want [garden urgent]", got)
	}
}

func TestTaskService_PatchLabels(t *testing.T) {
	svc, tasks, ctxs, labels, _ := setupTaskService(t, nil)
	ctx := context.Background()

	a, _ := labels.Create(ctx, "a", "blue", false)
	b, _ := labels.Create(ctx, "b", "blue", false)
	c, _ := ctxs.Create(ctx, "work", "blue", false)
	cid := c.ID

	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid},
		Title:     "t",
	}, []string{"a"}, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(task.Labels) != 1 || task.Labels[0].ID != a.ID {
		t.Errorf("initial labels: got %v", task.Labels)
	}

	newLabels := []string{"b"}
	if err := svc.PatchLabels(ctx, task, "t", &newLabels, nil); err != nil {
		t.Fatalf("patch: %v", err)
	}
	got, _ := tasks.Get(ctx, task.ID)
	if len(got.Labels) != 1 || got.Labels[0].ID != b.ID {
		t.Errorf("after patch: got %v, want [b]", got.Labels)
	}
}

func TestTaskService_Create_InTroikiProject_PinsPriority(t *testing.T) {
	svc, _, ctxs, _, projects := setupTaskService(t, nil)
	ctx := context.Background()

	c, _ := ctxs.Create(ctx, "work", "blue", false)
	p, _ := projects.Create(ctx, repo.CreateProject{ContextID: c.ID, Title: "p", Color: "blue"})
	cat := model.TroikiCategoryImportant
	if _, err := projects.Update(ctx, p.ID, repo.ProjectUpdate{TroikiCategory: &cat}); err != nil {
		t.Fatalf("set category: %v", err)
	}

	cid := c.ID
	pid := p.ID
	task, err := svc.Create(ctx, repo.CreateTask{
		Placement: repo.Placement{ContextID: &cid, ProjectID: &pid},
		Title:     "t",
		Priority:  model.PriorityNone,
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if task.Priority != model.PriorityHigh {
		t.Errorf("priority: got %s, want high", task.Priority)
	}
}
