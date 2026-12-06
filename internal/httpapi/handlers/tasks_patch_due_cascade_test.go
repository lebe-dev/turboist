package handlers_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/model"
)

// Moving a parent to another day moves the open work under it, at any depth.
func TestTaskPatch_SetDue_CascadesToSubtasks(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	child := createTestSubtask(t, e, parent.ID, "Child")
	grandchild := createTestSubtask(t, e, child.ID, "Grandchild")

	day := time.Now().Add(48 * time.Hour)
	updated := patchTask(t, e, parent.ID, map[string]any{"dueAt": model.FormatUTC(day)})

	if updated.DueAt == nil {
		t.Fatal("parent dueAt: got nil, want a date")
	}
	for _, id := range []int64{child.ID, grandchild.ID} {
		got := fetchTask(t, e, id)
		if got.DueAt == nil || *got.DueAt != *updated.DueAt {
			t.Errorf("task %q dueAt: got %v, want %s", got.Title, got.DueAt, *updated.DueAt)
		}
		if got.DueHasTime {
			t.Errorf("task %q dueHasTime: got true, want false", got.Title)
		}
	}
}

// A subtask scheduled for a day of its own follows the parent to the new day and
// picks up the parent's time flag with it.
func TestTaskPatch_SetDue_OverwritesSubtaskDue(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	child := createTestSubtask(t, e, parent.ID, "Child")
	later := time.Now().Add(72 * time.Hour)
	patchTask(t, e, child.ID, map[string]any{"dueAt": model.FormatUTC(later), "dueHasTime": true})

	day := time.Now().Add(24 * time.Hour)
	updated := patchTask(t, e, parent.ID, map[string]any{"dueAt": model.FormatUTC(day), "dueHasTime": true})

	got := fetchTask(t, e, child.ID)
	if got.DueAt == nil || *got.DueAt != *updated.DueAt {
		t.Errorf("child dueAt: got %v, want %s", got.DueAt, *updated.DueAt)
	}
	if !got.DueHasTime {
		t.Error("child dueHasTime: got false, want true")
	}
}

// Finished work is history, not something to reschedule with its parent.
func TestTaskPatch_SetDue_LeavesFinishedSubtasksAlone(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	child := createTestSubtask(t, e, parent.ID, "Child")
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost,
		fmt.Sprintf("/api/v1/tasks/%d/complete", child.ID), nil))
	if resp.StatusCode != 200 {
		t.Fatalf("complete child: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	own := time.Now().Add(72 * time.Hour)
	patchTask(t, e, child.ID, map[string]any{"dueAt": model.FormatUTC(own)})
	before := fetchTask(t, e, child.ID)

	patchTask(t, e, parent.ID, map[string]any{"dueAt": model.FormatUTC(time.Now().Add(24 * time.Hour))})

	after := fetchTask(t, e, child.ID)
	if after.DueAt == nil || before.DueAt == nil || *after.DueAt != *before.DueAt {
		t.Errorf("completed child dueAt: got %v, want unchanged %v", after.DueAt, before.DueAt)
	}
}

// Repeating the date a parent already had is not a move: the subtasks keep the
// days they were scheduled for.
func TestTaskPatch_RepeatDue_LeavesSubtasksAlone(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	child := createTestSubtask(t, e, parent.ID, "Child")

	day := time.Now().Add(24 * time.Hour)
	first := patchTask(t, e, parent.ID, map[string]any{"dueAt": model.FormatUTC(day)})
	if first.DueAt == nil {
		t.Fatal("parent dueAt: got nil, want a date")
	}
	own := time.Now().Add(72 * time.Hour)
	patchTask(t, e, child.ID, map[string]any{"dueAt": model.FormatUTC(own)})
	before := fetchTask(t, e, child.ID)

	patchTask(t, e, parent.ID, map[string]any{"dueAt": *first.DueAt})

	after := fetchTask(t, e, child.ID)
	if after.DueAt == nil || before.DueAt == nil || *after.DueAt != *before.DueAt {
		t.Errorf("child dueAt: got %v, want unchanged %v", after.DueAt, before.DueAt)
	}
}

// Clearing a parent's date is not a move to another day, so the subtasks keep
// the days they were scheduled for.
func TestTaskPatch_ClearDue_LeavesSubtaskDue(t *testing.T) {
	e := setupAPIEnv(t)
	ctx := createTestContext(t, e, "Work")
	parent := createTestTask(t, e, ctx.ID, "Parent")
	child := createTestSubtask(t, e, parent.ID, "Child")
	schedule(t, e, parent.ID)
	schedule(t, e, child.ID)
	before := fetchTask(t, e, child.ID)

	patchTask(t, e, parent.ID, map[string]any{"dueAt": nil})

	after := fetchTask(t, e, child.ID)
	if after.DueAt == nil || before.DueAt == nil || *after.DueAt != *before.DueAt {
		t.Errorf("child dueAt: got %v, want unchanged %v", after.DueAt, before.DueAt)
	}
}
