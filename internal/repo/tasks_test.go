package repo

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/model"
)

type taskFixture struct {
	db         *sql.DB
	contexts   *ContextRepo
	projects   *ProjectRepo
	sections   *ProjectSectionRepo
	labels     *LabelRepo
	tasks      *TaskRepo
	tlabels    *TaskLabelsRepo
	trelations *TaskRelationsRepo
	contextID  int64
	projectID  int64
	sectionID  int64
}

func newTaskFixture(t *testing.T) *taskFixture {
	t.Helper()
	d := setupTestDB(t)
	cr := NewContextRepo(d)
	plr := NewProjectLabelsRepo(d)
	pr := NewProjectRepo(d, plr)
	sr := NewProjectSectionRepo(d)
	lr := NewLabelRepo(d)
	tlr := NewTaskLabelsRepo(d)
	trr := NewTaskRelationsRepo(d)
	tr := NewTaskRepo(d, tlr, trr)

	ctx := context.Background()
	c, err := cr.Create(ctx, "work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	p, err := pr.Create(ctx, CreateProject{ContextID: c.ID, Title: "alpha", Color: "blue"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	s, err := sr.Create(ctx, p.ID, "section")
	if err != nil {
		t.Fatalf("create section: %v", err)
	}
	return &taskFixture{
		db:         d,
		contexts:   cr,
		projects:   pr,
		sections:   sr,
		labels:     lr,
		tasks:      tr,
		tlabels:    tlr,
		trelations: trr,
		contextID:  c.ID,
		projectID:  p.ID,
		sectionID:  s.ID,
	}
}

func TestPlacement_Validate(t *testing.T) {
	inboxID := int64(1)
	ctxID := int64(2)
	projID := int64(3)
	secID := int64(4)
	parID := int64(5)

	tests := []struct {
		name string
		p    Placement
		ok   bool
	}{
		{"inbox only", Placement{InboxID: &inboxID}, true},
		{"context only", Placement{ContextID: &ctxID}, true},
		{"context + project", Placement{ContextID: &ctxID, ProjectID: &projID}, true},
		{"context + project + section", Placement{ContextID: &ctxID, ProjectID: &projID, SectionID: &secID}, true},
		{"context + parent", Placement{ContextID: &ctxID, ParentID: &parID}, true},
		{"both inbox and context", Placement{InboxID: &inboxID, ContextID: &ctxID}, false},
		{"neither", Placement{}, false},
		{"inbox with project", Placement{InboxID: &inboxID, ProjectID: &projID}, false},
		{"inbox with parent", Placement{InboxID: &inboxID, ParentID: &parID}, false},
		{"section without project", Placement{ContextID: &ctxID, SectionID: &secID}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.p.Validate()
			if tc.ok && err != nil {
				t.Errorf("expected ok, got %v", err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidPlacement) {
				t.Errorf("expected ErrInvalidPlacement, got %v", err)
			}
		})
	}
}

func TestTaskRepo_Create_Inbox(t *testing.T) {
	f := newTaskFixture(t)
	inboxID := int64(1)
	task, err := f.tasks.Create(context.Background(), CreateTask{
		Placement: Placement{InboxID: &inboxID},
		Title:     "buy milk",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if task.InboxID == nil || *task.InboxID != 1 {
		t.Errorf("inbox_id mismatch: %+v", task.InboxID)
	}
	if task.Status != model.TaskStatusOpen {
		t.Errorf("status: got %s, want open", task.Status)
	}
	if task.Priority != model.PriorityNone {
		t.Errorf("priority: got %s, want no-priority", task.Priority)
	}
}

func TestTaskRepo_Create_AllPlacements(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	t1, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "in context",
	})
	if err != nil {
		t.Fatalf("ctx-only: %v", err)
	}
	t2, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "in project",
	})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	t3, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, SectionID: &f.sectionID},
		Title:     "in section",
	})
	if err != nil {
		t.Fatalf("section: %v", err)
	}
	if t1.ProjectID != nil || t2.SectionID != nil || t3.SectionID == nil {
		t.Errorf("placement bleed: %+v / %+v / %+v", t1, t2, t3)
	}
}

func TestTaskRepo_Create_InvalidPlacement(t *testing.T) {
	f := newTaskFixture(t)
	_, err := f.tasks.Create(context.Background(), CreateTask{Title: "no placement"})
	if !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("expected ErrInvalidPlacement, got %v", err)
	}
}

func TestTaskRepo_Create_SubtaskInheritsViaParent(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	parent, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "parent",
	})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	child, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, ParentID: &parent.ID},
		Title:     "child",
	})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if child.ParentID == nil || *child.ParentID != parent.ID {
		t.Errorf("parent_id: %+v", child.ParentID)
	}
}

func TestTaskRepo_Update_BasicFields(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	task, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "old",
	})
	newTitle := "new"
	highPri := model.PriorityHigh
	completed := model.TaskStatusCompleted
	got, err := f.tasks.Update(ctx, task.ID, TaskUpdate{
		Title:    &newTitle,
		Priority: &highPri,
		Status:   &completed,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if got.Title != "new" || got.Priority != model.PriorityHigh || got.Status != model.TaskStatusCompleted {
		t.Errorf("update: %+v", got)
	}
}

func TestTaskRepo_SetPinnedAndDelete(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	task, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "pin me",
	})
	if err := f.tasks.SetPinned(ctx, task.ID, true); err != nil {
		t.Fatalf("pin: %v", err)
	}
	got, _ := f.tasks.Get(ctx, task.ID)
	if !got.IsPinned || got.PinnedAt == nil {
		t.Errorf("expected pinned, got %+v", got)
	}
	if err := f.tasks.Delete(ctx, task.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := f.tasks.Get(ctx, task.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestTaskRepo_Delete_CascadesSubtasks(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	parent, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "p",
	})
	child, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &parent.ID},
		Title:     "c",
	})
	grandchild, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &child.ID},
		Title:     "gc",
	})
	if err := f.tasks.Delete(ctx, parent.ID); err != nil {
		t.Fatalf("delete parent: %v", err)
	}
	for _, id := range []int64{child.ID, grandchild.ID} {
		if _, err := f.tasks.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("expected cascade for %d, got %v", id, err)
		}
	}
}

func TestTaskRepo_Move_AcrossProjects(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	other, _ := f.projects.Create(ctx, CreateProject{ContextID: f.contextID, Title: "other", Color: "red"})

	parent, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "parent",
	})
	child, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, ParentID: &parent.ID},
		Title:     "child",
	})
	if err := f.tasks.Move(ctx, parent.ID, Placement{ContextID: &f.contextID, ProjectID: &other.ID}); err != nil {
		t.Fatalf("move: %v", err)
	}
	gotParent, _ := f.tasks.Get(ctx, parent.ID)
	gotChild, _ := f.tasks.Get(ctx, child.ID)
	if gotParent.ProjectID == nil || *gotParent.ProjectID != other.ID {
		t.Errorf("parent project: %+v", gotParent.ProjectID)
	}
	// Subtasks stay in their current project — only the moved task itself relocates.
	if gotChild.ProjectID == nil || *gotChild.ProjectID != f.projectID {
		t.Errorf("child project: got %+v, want unchanged %d", gotChild.ProjectID, f.projectID)
	}
	if gotChild.ParentID == nil || *gotChild.ParentID != parent.ID {
		t.Errorf("child parent link: got %+v, want %d", gotChild.ParentID, parent.ID)
	}
}

func TestTaskRepo_Move_RejectsCycle(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	a, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "a",
	})
	b, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &a.ID},
		Title:     "b",
	})
	// Move a under b — would create a cycle.
	err := f.tasks.Move(ctx, a.ID, Placement{ContextID: &f.contextID, ParentID: &b.ID})
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("expected ErrCycle, got %v", err)
	}
}

func TestTaskRepo_Move_RejectsSubtaskInInbox(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	parent, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "p",
	})
	child, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &parent.ID},
		Title:     "c",
	})
	inboxID := int64(1)
	err := f.tasks.Move(ctx, child.ID, Placement{InboxID: &inboxID, ParentID: &parent.ID})
	if !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("expected ErrInvalidPlacement, got %v", err)
	}
}

func TestTaskRepo_Counters(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	inboxID := int64(1)
	if _, err := f.tasks.Create(ctx, CreateTask{Placement: Placement{InboxID: &inboxID}, Title: "i1"}); err != nil {
		t.Fatalf("inbox: %v", err)
	}
	week := model.PlanStateWeek
	t1, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "w",
		PlanState: week,
	})
	backlog := model.PlanStateBacklog
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "b",
		PlanState: backlog,
	}); err != nil {
		t.Fatalf("backlog: %v", err)
	}
	if err := f.tasks.SetPinned(ctx, t1.ID, true); err != nil {
		t.Fatalf("pin: %v", err)
	}

	if got, _ := f.tasks.CountInbox(ctx); got != 1 {
		t.Errorf("inbox: got %d, want 1", got)
	}
	if got, _ := f.tasks.CountWeek(ctx); got != 1 {
		t.Errorf("week: got %d, want 1", got)
	}
	if got, _ := f.tasks.CountBacklog(ctx); got != 1 {
		t.Errorf("backlog: got %d, want 1", got)
	}
	if got, _ := f.tasks.CountPinnedTasks(ctx); got != 1 {
		t.Errorf("pinned tasks: got %d, want 1", got)
	}
}

func TestTaskRepo_TroikiCategory_RoundTrip(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	task, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "t",
	})
	if task.TroikiCategory != nil {
		t.Errorf("default troiki: got %v, want nil", task.TroikiCategory)
	}

	imp := model.TroikiCategoryImportant
	updated, err := f.tasks.Update(ctx, task.ID, TaskUpdate{TroikiCategory: &imp})
	if err != nil {
		t.Fatalf("set important: %v", err)
	}
	if updated.TroikiCategory == nil || *updated.TroikiCategory != model.TroikiCategoryImportant {
		t.Errorf("after set: got %v, want important", updated.TroikiCategory)
	}

	got, err := f.tasks.Get(ctx, task.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.TroikiCategory == nil || *got.TroikiCategory != model.TroikiCategoryImportant {
		t.Errorf("after refetch: got %v, want important", got.TroikiCategory)
	}

	cleared, err := f.tasks.Update(ctx, task.ID, TaskUpdate{TroikiCategoryClear: true})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if cleared.TroikiCategory != nil {
		t.Errorf("after clear: got %v, want nil", cleared.TroikiCategory)
	}
}

func TestTaskRepo_ListByTroikiCategory(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	imp := model.TroikiCategoryImportant
	med := model.TroikiCategoryMedium

	a, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "a"})
	b, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "b"})
	c, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "c"})

	if _, err := f.tasks.Update(ctx, a.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("a: %v", err)
	}
	if _, err := f.tasks.Update(ctx, b.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("b: %v", err)
	}
	if _, err := f.tasks.Update(ctx, c.ID, TaskUpdate{TroikiCategory: &med}); err != nil {
		t.Fatalf("c: %v", err)
	}

	items, total, err := f.tasks.ListByTroikiCategory(ctx, model.TroikiCategoryImportant)
	if err != nil {
		t.Fatalf("list important: %v", err)
	}
	if total != 2 {
		t.Errorf("total: got %d, want 2", total)
	}
	if len(items) != 2 {
		t.Errorf("len: got %d, want 2", len(items))
	}
	for _, it := range items {
		if it.TroikiCategory == nil || *it.TroikiCategory != model.TroikiCategoryImportant {
			t.Errorf("filter: got %v", it.TroikiCategory)
		}
	}

	count, err := f.tasks.CountOpenByTroikiCategory(ctx, model.TroikiCategoryImportant)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Errorf("count: got %d, want 2", count)
	}

	completed := model.TaskStatusCompleted
	if _, err := f.tasks.Update(ctx, a.ID, TaskUpdate{Status: &completed}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	count, _ = f.tasks.CountOpenByTroikiCategory(ctx, model.TroikiCategoryImportant)
	if count != 1 {
		t.Errorf("count after complete: got %d, want 1", count)
	}
}

func TestTaskRepo_SetTroikiCategoryIfRoom_RejectsSubtask(t *testing.T) {
	// The atomic helper must guard against a concurrent Move reparenting the
	// task between the service-level read and the write. Without parent_id in
	// WHERE, a subtask could be silently categorised.
	f := newTaskFixture(t)
	ctx := context.Background()

	parent, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "parent"})
	pid := parent.ID
	child, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &pid},
		Title:     "child",
	})

	ok, err := f.tasks.SetTroikiCategoryIfRoom(ctx, child.ID, model.TroikiCategoryImportant, 3)
	if err != nil {
		t.Fatalf("set if room: %v", err)
	}
	if ok {
		t.Fatal("set if room: should reject subtasks")
	}
	got, _ := f.tasks.Get(ctx, child.ID)
	if got.TroikiCategory != nil {
		t.Errorf("category leaked onto subtask: got %v", got.TroikiCategory)
	}
}

func TestTaskRepo_SetTroikiCategoryIfRoom_RejectsNonOpen(t *testing.T) {
	// A task whose status flipped to completed/cancelled between read and write
	// must not be (re)categorised — it's not eligible for a slot.
	f := newTaskFixture(t)
	ctx := context.Background()

	tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "x"})
	completed := model.TaskStatusCompleted
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{Status: &completed}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	ok, err := f.tasks.SetTroikiCategoryIfRoom(ctx, tk.ID, model.TroikiCategoryImportant, 3)
	if err != nil {
		t.Fatalf("set if room: %v", err)
	}
	if ok {
		t.Fatal("set if room: should reject non-open tasks")
	}
}

func TestTaskRepo_ReopenIfTroikiRoom(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	imp := model.TroikiCategoryImportant
	tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "x"})
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("set cat: %v", err)
	}
	completed := model.TaskStatusCompleted
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{Status: &completed}); err != nil {
		t.Fatalf("complete: %v", err)
	}

	ok, err := f.tasks.ReopenIfTroikiRoom(ctx, tk.ID, model.TroikiCategoryImportant, 3)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if !ok {
		t.Fatal("reopen: should succeed when capacity is available")
	}
	got, _ := f.tasks.Get(ctx, tk.ID)
	if got.Status != model.TaskStatusOpen {
		t.Errorf("status: got %q, want open", got.Status)
	}
}

func TestTaskRepo_ReopenIfTroikiRoom_RejectsWhenFull(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	imp := model.TroikiCategoryImportant
	tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "orig"})
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("set cat: %v", err)
	}
	completed := model.TaskStatusCompleted
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{Status: &completed}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	// Refill the slot.
	for range 3 {
		t2, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "fill"})
		if _, err := f.tasks.Update(ctx, t2.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
			t.Fatalf("fill cat: %v", err)
		}
	}

	ok, err := f.tasks.ReopenIfTroikiRoom(ctx, tk.ID, model.TroikiCategoryImportant, 3)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if ok {
		t.Fatal("reopen: should fail when slot is at capacity")
	}
	got, _ := f.tasks.Get(ctx, tk.ID)
	if got.Status != model.TaskStatusCompleted {
		t.Errorf("status after rejected reopen: got %q, want completed", got.Status)
	}
}

func TestTaskRepo_ReopenIfTroikiRoom_NotFound(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	_, err := f.tasks.ReopenIfTroikiRoom(ctx, 9999, model.TroikiCategoryImportant, 3)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err: got %v, want ErrNotFound", err)
	}
}

func TestTaskRepo_Move_ClearsTroikiCategoryWhenBecomingSubtask(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	parent, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "parent"})
	tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "categorised"})

	imp := model.TroikiCategoryImportant
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("set cat: %v", err)
	}

	if err := f.tasks.Move(ctx, tk.ID, Placement{ContextID: &f.contextID, ParentID: &parent.ID}); err != nil {
		t.Fatalf("move: %v", err)
	}

	got, err := f.tasks.Get(ctx, tk.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.TroikiCategory != nil {
		t.Errorf("category after reparenting: got %v, want nil", *got.TroikiCategory)
	}
	if got.ParentID == nil || *got.ParentID != parent.ID {
		t.Errorf("parent_id: got %v, want %d", got.ParentID, parent.ID)
	}

	// Counter must reflect that the slot is now free.
	count, _ := f.tasks.CountOpenByTroikiCategory(ctx, model.TroikiCategoryImportant)
	if count != 0 {
		t.Errorf("important count after reparent: got %d, want 0", count)
	}
}

func TestTaskRepo_Move_KeepsTroikiCategoryWhenStayingRoot(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	other, err := f.contexts.Create(ctx, "other", "red", false)
	if err != nil {
		t.Fatalf("create other context: %v", err)
	}
	tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "categorised"})

	imp := model.TroikiCategoryImportant
	if _, err := f.tasks.Update(ctx, tk.ID, TaskUpdate{TroikiCategory: &imp}); err != nil {
		t.Fatalf("set cat: %v", err)
	}

	if err := f.tasks.Move(ctx, tk.ID, Placement{ContextID: &other.ID}); err != nil {
		t.Fatalf("move: %v", err)
	}

	got, err := f.tasks.Get(ctx, tk.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.TroikiCategory == nil || *got.TroikiCategory != model.TroikiCategoryImportant {
		t.Errorf("category after lateral move: got %v, want important", got.TroikiCategory)
	}
}

func TestTaskRepo_Sort_PinnedAndPriority(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	low := model.PriorityLow
	high := model.PriorityHigh
	a, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "a-low", Priority: low})
	time.Sleep(2 * time.Millisecond)
	b, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "b-high", Priority: high})
	time.Sleep(2 * time.Millisecond)
	c, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "c-low", Priority: low})
	if err := f.tasks.SetPinned(ctx, a.ID, true); err != nil {
		t.Fatalf("pin: %v", err)
	}

	items, total, err := f.tasks.ListByContext(ctx, f.contextID, true, TaskFilter{}, Page{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 3 {
		t.Errorf("total: got %d, want 3", total)
	}
	// pinned first → a; then by priority (b high) > then c (low, newer than... a but a was pinned).
	if items[0].ID != a.ID {
		t.Errorf("first should be pinned a, got %d", items[0].ID)
	}
	if items[1].ID != b.ID {
		t.Errorf("second by priority should be b, got %d", items[1].ID)
	}
	if items[2].ID != c.ID {
		t.Errorf("third should be c, got %d", items[2].ID)
	}
}

// completeAt is a test helper: flips a task to completed with an explicit
// completion timestamp, mirroring what CompleteService does on the wire.
func (f *taskFixture) completeAt(t *testing.T, id int64, at time.Time) {
	t.Helper()
	completed := model.TaskStatusCompleted
	if _, err := f.tasks.Update(context.Background(), id, TaskUpdate{Status: &completed, CompletedAt: &at}); err != nil {
		t.Fatalf("complete task %d: %v", id, err)
	}
}

func TestTaskRepo_ListCompletedInRange_OrdersByCompletionRecency(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	base := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC)

	// Created oldest-first, but completed in a scrambled order.
	older, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "older"})
	middle, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "middle"})
	newer, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "newer"})

	f.completeAt(t, middle.ID, base.Add(24*time.Hour))
	f.completeAt(t, newer.ID, base.Add(48*time.Hour))
	f.completeAt(t, older.ID, base)

	items, total, err := f.tasks.ListCompletedInRange(ctx, base.Add(-time.Hour), base.Add(72*time.Hour), TaskFilter{}, Page{Limit: 50})
	if err != nil {
		t.Fatalf("list completed: %v", err)
	}
	if total != 3 {
		t.Fatalf("total: got %d, want 3", total)
	}
	wantOrder := []int64{newer.ID, middle.ID, older.ID}
	for i, want := range wantOrder {
		if items[i].ID != want {
			t.Errorf("position %d: got id %d, want %d", i, items[i].ID, want)
		}
	}
}

// A recently-completed low-priority task must survive the page limit even when
// many higher-priority tasks were completed earlier in the window. This is the
// regression: the completed view used to order by priority/created_at, so a
// truncated result dropped "yesterday" rows that ranked low by priority.
func TestTaskRepo_ListCompletedInRange_RecentSurvivesLimit(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	high := model.PriorityHigh
	base := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// 5 high-priority tasks completed early in the window.
	for i := range 5 {
		tk, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "old-high", Priority: high})
		f.completeAt(t, tk.ID, base.Add(time.Duration(i)*time.Minute))
	}
	// One no-priority task completed most recently.
	recent, _ := f.tasks.Create(ctx, CreateTask{Placement: Placement{ContextID: &f.contextID}, Title: "recent-low"})
	f.completeAt(t, recent.ID, base.Add(72*time.Hour))

	items, total, err := f.tasks.ListCompletedInRange(ctx, base.Add(-time.Hour), base.Add(96*time.Hour), TaskFilter{}, Page{Limit: 3})
	if err != nil {
		t.Fatalf("list completed: %v", err)
	}
	if total != 6 {
		t.Errorf("total: got %d, want 6", total)
	}
	if len(items) != 3 {
		t.Fatalf("items: got %d, want 3 (page limit)", len(items))
	}
	if items[0].ID != recent.ID {
		t.Errorf("recent completion must lead the truncated page: got id %d, want %d", items[0].ID, recent.ID)
	}
}

func TestTaskRepo_ListByProjectIDs(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	p2, err := f.projects.Create(ctx, CreateProject{ContextID: f.contextID, Title: "p2", Color: "blue"})
	if err != nil {
		t.Fatalf("create p2: %v", err)
	}

	t1, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "t1",
	})
	t1id := t1.ID
	sub, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, ParentID: &t1id},
		Title:     "sub",
	})
	t2, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &p2.ID},
		Title:     "t2",
	})
	completed := model.TaskStatusCompleted
	done, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "done",
	})
	if _, err := f.tasks.Update(ctx, done.ID, TaskUpdate{Status: &completed}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	cancelled := model.TaskStatusCancelled
	skipped, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "skipped",
	})
	if _, err := f.tasks.Update(ctx, skipped.ID, TaskUpdate{Status: &cancelled}); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	got, err := f.tasks.ListByProjectIDs(ctx, []int64{f.projectID, p2.ID})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got[f.projectID]) != 3 {
		t.Errorf("p1 task count: got %d, want 3 (root+sub+completed; cancelled excluded)", len(got[f.projectID]))
	}
	if len(got[p2.ID]) != 1 || got[p2.ID][0].ID != t2.ID {
		t.Errorf("p2 tasks: got %+v, want [%d]", got[p2.ID], t2.ID)
	}

	ids := map[int64]bool{}
	for _, it := range got[f.projectID] {
		ids[it.ID] = true
	}
	if !ids[t1.ID] || !ids[sub.ID] || !ids[done.ID] {
		t.Errorf("expected root + subtask + completed in p1 result, got %v", ids)
	}
	if ids[skipped.ID] {
		t.Errorf("cancelled task %d should be excluded from troiki listing", skipped.ID)
	}
}

func TestTaskRepo_ListByProjectIDs_CancelledSubtreeExcluded(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	root, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID},
		Title:     "root",
	})
	rootID := root.ID
	child, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, ParentID: &rootID},
		Title:     "child",
	})
	childID := child.ID
	grandchild, _ := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &f.projectID, ParentID: &childID},
		Title:     "grandchild",
	})
	cancelled := model.TaskStatusCancelled
	if _, err := f.tasks.Update(ctx, root.ID, TaskUpdate{Status: &cancelled}); err != nil {
		t.Fatalf("cancel root: %v", err)
	}

	got, err := f.tasks.ListByProjectIDs(ctx, []int64{f.projectID})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, it := range got[f.projectID] {
		if it.ID == root.ID || it.ID == child.ID || it.ID == grandchild.ID {
			t.Errorf("descendant of cancelled root leaked into listing: id=%d", it.ID)
		}
	}
}

func TestTaskRepo_ListByProjectIDs_Empty(t *testing.T) {
	f := newTaskFixture(t)
	got, err := f.tasks.ListByProjectIDs(context.Background(), nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("empty input: got %d entries, want 0", len(got))
	}
}

func TestTaskRepo_CountWeek_IgnoresSubtasks(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	week := model.PlanStateWeek
	parent, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "parent",
	})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	// A subtask planned for the week on its own, under a parent that is not in the week.
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &parent.ID},
		Title:     "child",
		PlanState: week,
	}); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if got, _ := f.tasks.CountWeek(ctx); got != 0 {
		t.Errorf("week count: got %d, want 0 (only top-level tasks are counted)", got)
	}
}

func TestTaskRepo_CountBacklog_IgnoresSubtasks(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()
	backlog := model.PlanStateBacklog
	parent, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "parent",
	})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	// A subtask parked on its own, under a parent that is not in the backlog.
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ParentID: &parent.ID},
		Title:     "child",
		PlanState: backlog,
	}); err != nil {
		t.Fatalf("create child: %v", err)
	}
	if got, _ := f.tasks.CountBacklog(ctx); got != 0 {
		t.Errorf("backlog count: got %d, want 0 (only top-level tasks are counted)", got)
	}
}

func TestTaskRepo_WeekProjectIDs(t *testing.T) {
	f := newTaskFixture(t)
	ctx := context.Background()

	projWeek, err := f.projects.Create(ctx, CreateProject{ContextID: f.contextID, Title: "week", Color: "blue"})
	if err != nil {
		t.Fatalf("create week project: %v", err)
	}
	projExempt, err := f.projects.Create(ctx, CreateProject{ContextID: f.contextID, Title: "exempt", Color: "green"})
	if err != nil {
		t.Fatalf("create exempt project: %v", err)
	}
	yes := true
	if _, err := f.projects.Update(ctx, projExempt.ID, ProjectUpdate{WeekLockExempt: &yes}); err != nil {
		t.Fatalf("set exempt: %v", err)
	}
	projBacklog, err := f.projects.Create(ctx, CreateProject{ContextID: f.contextID, Title: "backlog", Color: "grey"})
	if err != nil {
		t.Fatalf("create backlog project: %v", err)
	}

	// Open task with plan_state = 'week' includes projWeek.
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &projWeek.ID},
		Title:     "planned",
		PlanState: model.PlanStateWeek,
	}); err != nil {
		t.Fatalf("create week task: %v", err)
	}
	// Completed task in projBacklog with plan_state = 'week' does not include it.
	doneTask, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &projBacklog.ID},
		Title:     "done",
		PlanState: model.PlanStateWeek,
	})
	if err != nil {
		t.Fatalf("create done task: %v", err)
	}
	completed := model.TaskStatusCompleted
	now := time.Now().UTC()
	if _, err := f.tasks.Update(ctx, doneTask.ID, TaskUpdate{Status: &completed, CompletedAt: &now}); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	// Open backlog task in projBacklog does not include it.
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID, ProjectID: &projBacklog.ID},
		Title:     "backlog",
		PlanState: model.PlanStateBacklog,
	}); err != nil {
		t.Fatalf("create backlog task: %v", err)
	}
	// Projectless task with plan_state = 'week' is ignored.
	if _, err := f.tasks.Create(ctx, CreateTask{
		Placement: Placement{ContextID: &f.contextID},
		Title:     "bare context",
		PlanState: model.PlanStateWeek,
	}); err != nil {
		t.Fatalf("create bare context task: %v", err)
	}

	ids, err := f.tasks.WeekProjectIDs(ctx)
	if err != nil {
		t.Fatalf("WeekProjectIDs: %v", err)
	}
	if len(ids) != 2 || ids[0] != projWeek.ID || ids[1] != projExempt.ID {
		t.Errorf("WeekProjectIDs: got %v, want [%d %d]", ids, projWeek.ID, projExempt.ID)
	}
}
