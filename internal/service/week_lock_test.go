package service_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
)

// The fixture clock: 14:00 in Moscow on Wednesday 2026-11-11.
// The week runs from Monday 2026-11-09 00:00 Moscow to Monday 2026-11-16 00:00 Moscow
// (2026-11-15T21:00:00.000Z).
var (
	weekLockEnd        = time.Date(2026, 11, 15, 21, 0, 0, 0, time.UTC)
	dueBeforeWeekEnd   = time.Date(2026, 11, 15, 20, 59, 0, 0, time.UTC)
	dueAtWeekEnd       = weekLockEnd
	dueNextWeekTuesday = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
)

type weekLockFixture struct {
	lock         *service.WeekLockService
	todayLock    *service.TodayLockService
	tasks        *repo.TaskRepo
	users        *repo.UserRepo
	projectsRepo *repo.ProjectRepo
	ctxID        int64
	now          *time.Time
}

func setupWeekLock(t *testing.T) *weekLockFixture {
	t.Helper()
	d := setupTestDB(t)
	tlabels := repo.NewTaskLabelsRepo(d)
	trelations := repo.NewTaskRelationsRepo(d)
	tasks := repo.NewTaskRepo(d, tlabels, trelations)
	projects := repo.NewProjectRepo(d, repo.NewProjectLabelsRepo(d))
	users := repo.NewUserRepo(d)
	if _, err := users.Create(context.Background(), "admin", "h"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	ctxs := repo.NewContextRepo(d)
	c, err := ctxs.Create(context.Background(), "work", "blue", false)
	if err != nil {
		t.Fatalf("create context: %v", err)
	}
	now := lockNow
	wlock := service.NewWeekLockService(users, tasks, lockLoc).WithClock(func() time.Time { return now })
	tlock := service.NewTodayLockService(users, tasks, lockLoc).WithClock(func() time.Time { return now })
	return &weekLockFixture{
		lock:         wlock,
		todayLock:    tlock,
		tasks:        tasks,
		users:        users,
		projectsRepo: projects,
		ctxID:        c.ID,
		now:          &now,
	}
}

func (f *weekLockFixture) project(t *testing.T, title string) int64 {
	t.Helper()
	p, err := f.projectsRepo.Create(context.Background(), repo.CreateProject{ContextID: f.ctxID, Title: title, Color: "blue"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return p.ID
}

func (f *weekLockFixture) taskIn(t *testing.T, projectID *int64, due *time.Time, plan model.PlanState) *model.Task {
	t.Helper()
	var pl repo.Placement
	if projectID != nil {
		cid := f.ctxID
		pl = repo.Placement{ContextID: &cid, ProjectID: projectID}
	} else {
		inbox := int64(1)
		pl = repo.Placement{InboxID: &inbox}
	}
	task, err := f.tasks.Create(context.Background(), repo.CreateTask{
		Placement: pl,
		Title:     "t",
		DueAt:     due,
		PlanState: plan,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return task
}

func (f *weekLockFixture) turnOn(t *testing.T) {
	t.Helper()
	if _, err := f.lock.Lock(context.Background()); err != nil {
		t.Fatalf("lock: %v", err)
	}
}

func assertWeekLocked(t *testing.T, err error, wantProject *int64) {
	t.Helper()
	var locked *service.WeekLockedError
	if !errors.As(err, &locked) {
		t.Fatalf("err: got %v, want WeekLockedError", err)
	}
	if !locked.Until.Equal(weekLockEnd) {
		t.Errorf("until: got %v, want %v", locked.Until, weekLockEnd)
	}
	if (locked.ProjectID == nil) != (wantProject == nil) ||
		(wantProject != nil && *locked.ProjectID != *wantProject) {
		t.Errorf("project: got %v, want %v", locked.ProjectID, wantProject)
	}
}

func TestWeekLock_LockEndsAtNextMondayMidnightInServerZone(t *testing.T) {
	f := setupWeekLock(t)
	until, err := f.lock.Lock(context.Background())
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if !until.Equal(weekLockEnd) {
		t.Fatalf("until: got %v, want %v", until, weekLockEnd)
	}
	s, err := f.users.GetSettings(context.Background(), service.SingleUserID)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if s.WeekLockUntil != "2026-11-15T21:00:00.000Z" {
		t.Errorf("stored: got %q, want %q", s.WeekLockUntil, "2026-11-15T21:00:00.000Z")
	}
}

func TestWeekLock_SundayStaysInSameWeekBoundary(t *testing.T) {
	f := setupWeekLock(t)
	// Sunday 2026-11-15 23:30 Moscow is 2026-11-15T20:30Z, still before 21:00Z.
	*f.now = time.Date(2026, 11, 15, 23, 30, 0, 0, lockLoc)
	until, err := f.lock.Lock(context.Background())
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if !until.Equal(weekLockEnd) {
		t.Errorf("sunday until: got %v, want %v", until, weekLockEnd)
	}
}

func TestWeekLock_NotActiveBeforeFirstLock(t *testing.T) {
	f := setupWeekLock(t)
	_, active, err := f.lock.ActiveUntil(context.Background())
	if err != nil || active {
		t.Fatalf("expected inactive, got active=%v err=%v", active, err)
	}
}

func TestWeekLock_LockingAgainKeepsTheRunningLock(t *testing.T) {
	f := setupWeekLock(t)
	f.turnOn(t)
	// Advance to next Monday, but LockWeekUntil keeps existing if now <= until.
	// Move clock slightly forward within the same week; second lock returns same end.
	*f.now = lockNow.Add(48 * time.Hour)
	until, err := f.lock.Lock(context.Background())
	if err != nil {
		t.Fatalf("second lock: %v", err)
	}
	if !until.Equal(weekLockEnd) {
		t.Errorf("until: got %v, want %v", until, weekLockEnd)
	}
}

func TestWeekLock_ExpiresAtMondayMidnightAndCanBeTurnedOnAgain(t *testing.T) {
	f := setupWeekLock(t)
	f.turnOn(t)
	*f.now = weekLockEnd
	_, active, err := f.lock.ActiveUntil(context.Background())
	if err != nil || active {
		t.Fatalf("at boundary expected inactive, got active=%v err=%v", active, err)
	}
	nextEnd := time.Date(2026, 11, 22, 21, 0, 0, 0, time.UTC)
	until, err := f.lock.Lock(context.Background())
	if err != nil {
		t.Fatalf("relock: %v", err)
	}
	if !until.Equal(nextEnd) {
		t.Errorf("relock until: got %v, want %v", until, nextEnd)
	}
}

func TestWeekLock_UnreadableValueIsIgnored(t *testing.T) {
	f := setupWeekLock(t)
	s, err := f.users.GetSettings(context.Background(), service.SingleUserID)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	s.WeekLockUntil = "not a time"
	if err := f.users.SetSettings(context.Background(), service.SingleUserID, s); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	_, active, err := f.lock.ActiveUntil(context.Background())
	if err != nil || active {
		t.Fatalf("unreadable value should be inactive, got active=%v err=%v", active, err)
	}
}

func TestWeekLock_AllowedProjectsIncludesWeekPlannedAndExempt(t *testing.T) {
	f := setupWeekLock(t)
	planned := f.project(t, "planned")
	exempt := f.project(t, "exempt")
	other := f.project(t, "other")
	f.taskIn(t, &planned, nil, model.PlanStateWeek)
	f.taskIn(t, &other, ptrTime(dueToday), model.PlanStateNone)
	yes := true
	if _, err := f.projectsRepo.Update(context.Background(), exempt, repo.ProjectUpdate{WeekLockExempt: &yes}); err != nil {
		t.Fatalf("exempt: %v", err)
	}
	f.turnOn(t)

	_, active, ids, err := f.lock.AllowedProjects(context.Background())
	if err != nil || !active {
		t.Fatalf("allowed projects: active=%v err=%v", active, err)
	}
	if !slices.Contains(ids, planned) || !slices.Contains(ids, exempt) || slices.Contains(ids, other) {
		t.Errorf("allowed ids = %v, want [%d, %d] and not %d", ids, planned, exempt, other)
	}
}

func TestWeekLock_CurrentWeekSchedulingRestriction(t *testing.T) {
	f := setupWeekLock(t)
	planned := f.project(t, "planned")
	exempt := f.project(t, "exempt")
	other := f.project(t, "other")
	f.taskIn(t, &planned, nil, model.PlanStateWeek)
	yes := true
	if _, err := f.projectsRepo.Update(context.Background(), exempt, repo.ProjectUpdate{WeekLockExempt: &yes}); err != nil {
		t.Fatalf("exempt: %v", err)
	}
	f.turnOn(t)

	// Allowed project in current week: allowed.
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &planned, DueAt: ptrTime(dueBeforeWeekEnd), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("planned project in current week: %v", err)
	}
	// Exempt project in current week: allowed.
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &exempt, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("exempt project in current week: %v", err)
	}
	// Non-allowed project in current week: refused.
	assertWeekLocked(t, f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &other, DueAt: ptrTime(dueBeforeWeekEnd), Status: model.TaskStatusOpen,
	}), &other)
	// Inbox in current week: refused.
	assertWeekLocked(t, f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: nil, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}), nil)
	// Non-allowed project at or after weekLockUntil: allowed.
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &other, DueAt: ptrTime(dueAtWeekEnd), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("non-allowed at weekLockUntil: %v", err)
	}
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &other, DueAt: ptrTime(dueNextWeekTuesday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("non-allowed next week: %v", err)
	}
	// Non-allowed undated: allowed.
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &other, DueAt: nil, Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("non-allowed undated: %v", err)
	}
}

func TestWeekLock_RescheduleExistingCurrentWeekTaskWithinSameProjectIsAllowed(t *testing.T) {
	f := setupWeekLock(t)
	other := f.project(t, "other")
	third := f.project(t, "third")
	existing := f.taskIn(t, &other, ptrTime(dueToday), model.PlanStateNone)
	f.turnOn(t)

	// Moving due date to Sunday in same project: allowed.
	if err := f.lock.Check(context.Background(), existing, service.WeekPlacement{
		TaskID: existing.ID, ProjectID: &other, DueAt: ptrTime(dueSunday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("reschedule within same project: %v", err)
	}
	// Changing project while keeping due date in current week: refused.
	assertWeekLocked(t, f.lock.Check(context.Background(), existing, service.WeekPlacement{
		TaskID: existing.ID, ProjectID: &third, DueAt: ptrTime(dueSunday), Status: model.TaskStatusOpen,
	}), &third)
}

func TestWeekLock_WeekPlanFreezeAndBacklogAllowance(t *testing.T) {
	f := setupWeekLock(t)
	planned := f.project(t, "planned")
	other := f.project(t, "other")
	alreadyWeek := f.taskIn(t, &planned, nil, model.PlanStateWeek)
	notWeek := f.taskIn(t, &planned, nil, model.PlanStateNone)
	f.turnOn(t)

	// Creating new task with planState = week: refused even in allowed project.
	assertWeekLocked(t, f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &planned, PlanState: model.PlanStateWeek, Status: model.TaskStatusOpen,
	}), &planned)

	// Moving existing task into planState = week: refused.
	assertWeekLocked(t, f.lock.Check(context.Background(), notWeek, service.WeekPlacement{
		TaskID: notWeek.ID, ProjectID: &planned, PlanState: model.PlanStateWeek, Status: model.TaskStatusOpen,
	}), &planned)

	// Updating task already in planState = week (keeping week): allowed.
	if err := f.lock.Check(context.Background(), alreadyWeek, service.WeekPlacement{
		TaskID: alreadyWeek.ID, ProjectID: &planned, PlanState: model.PlanStateWeek, Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("existing week task update: %v", err)
	}

	// Moving or creating in backlog: allowed.
	if err := f.lock.Check(context.Background(), notWeek, service.WeekPlacement{
		TaskID: notWeek.ID, ProjectID: &other, PlanState: model.PlanStateBacklog, Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("backlog move: %v", err)
	}
}

func TestWeekLock_CheckCompletion(t *testing.T) {
	f := setupWeekLock(t)
	planned := f.project(t, "planned")
	exempt := f.project(t, "exempt")
	other := f.project(t, "other")
	plannedTask := f.taskIn(t, &planned, nil, model.PlanStateWeek)
	otherInPlanned := f.taskIn(t, &planned, nil, model.PlanStateNone)
	otherTask := f.taskIn(t, &other, ptrTime(dueToday), model.PlanStateNone)
	inboxTask := f.taskIn(t, nil, nil, model.PlanStateNone)
	yes := true
	if _, err := f.projectsRepo.Update(context.Background(), exempt, repo.ProjectUpdate{WeekLockExempt: &yes}); err != nil {
		t.Fatalf("exempt: %v", err)
	}
	exemptTask := f.taskIn(t, &exempt, nil, model.PlanStateNone)
	f.turnOn(t)

	if err := f.lock.CheckCompletion(context.Background(), plannedTask); err != nil {
		t.Errorf("complete planned task: %v", err)
	}
	if err := f.lock.CheckCompletion(context.Background(), otherInPlanned); err != nil {
		t.Errorf("complete non-week task in planned project: %v", err)
	}
	if err := f.lock.CheckCompletion(context.Background(), exemptTask); err != nil {
		t.Errorf("complete exempt task: %v", err)
	}
	assertWeekLocked(t, f.lock.CheckCompletion(context.Background(), otherTask), &other)
	assertWeekLocked(t, f.lock.CheckCompletion(context.Background(), inboxTask), nil)

	// Already closed task is allowed.
	closed := *otherTask
	closed.Status = model.TaskStatusCompleted
	if err := f.lock.CheckCompletion(context.Background(), &closed); err != nil {
		t.Errorf("complete already closed task: %v", err)
	}
}

func TestWeekLock_CompositionWithTodayLock(t *testing.T) {
	f := setupWeekLock(t)
	todayExemptOnly := f.project(t, "today-exempt")
	weekPlannedOnly := f.project(t, "week-planned")
	bothAllowed := f.project(t, "both")

	yes := true
	if _, err := f.projectsRepo.Update(context.Background(), todayExemptOnly, repo.ProjectUpdate{TodayLockExempt: &yes}); err != nil {
		t.Fatalf("today exempt: %v", err)
	}
	if _, err := f.projectsRepo.Update(context.Background(), bothAllowed, repo.ProjectUpdate{TodayLockExempt: &yes, WeekLockExempt: &yes}); err != nil {
		t.Fatalf("both exempt: %v", err)
	}
	f.taskIn(t, &weekPlannedOnly, nil, model.PlanStateWeek)

	if _, err := f.todayLock.Lock(context.Background()); err != nil {
		t.Fatalf("today lock: %v", err)
	}
	f.turnOn(t)

	// Today-exempt only: TodayLock allows, WeekLock refuses.
	if err := f.todayLock.Check(context.Background(), nil, service.TodayPlacement{
		ProjectID: &todayExemptOnly, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("today lock should allow today-exempt: %v", err)
	}
	assertWeekLocked(t, f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &todayExemptOnly, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}), &todayExemptOnly)

	// Week-planned only (no Today tasks): WeekLock allows, TodayLock refuses.
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &weekPlannedOnly, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("week lock should allow week-planned: %v", err)
	}
	assertTodayLocked(t, f.todayLock.Check(context.Background(), nil, service.TodayPlacement{
		ProjectID: &weekPlannedOnly, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}), &weekPlannedOnly)

	// Both allowed: both pass.
	if err := f.todayLock.Check(context.Background(), nil, service.TodayPlacement{
		ProjectID: &bothAllowed, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("today lock should allow both: %v", err)
	}
	if err := f.lock.Check(context.Background(), nil, service.WeekPlacement{
		ProjectID: &bothAllowed, DueAt: ptrTime(dueToday), Status: model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("week lock should allow both: %v", err)
	}
}
