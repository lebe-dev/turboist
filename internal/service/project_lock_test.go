package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/db"
	"github.com/lebe-dev/turboist/internal/model"
	"github.com/lebe-dev/turboist/internal/repo"
	"github.com/lebe-dev/turboist/internal/service"
)

type projectLockFixture struct {
	projects *repo.ProjectRepo
	tasks    *repo.TaskRepo
	users    *repo.UserRepo
	lock     *service.ProjectLockService
	today    *service.TodayLockService
	week     *service.WeekLockService
	loc      *time.Location
	now      *time.Time
	ctxID    int64
}

func setupProjectLock(t *testing.T) *projectLockFixture {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "project_lock.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.RunMigrations(context.Background(), d); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	users := repo.NewUserRepo(d)
	if _, err := users.Create(context.Background(), "admin", "hash"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	ctxs := repo.NewContextRepo(d)
	c, err := ctxs.Create(context.Background(), "work", "blue", false)
	if err != nil {
		t.Fatalf("seed context: %v", err)
	}
	projects := repo.NewProjectRepo(d, repo.NewProjectLabelsRepo(d))
	tasks := repo.NewTaskRepo(d, repo.NewTaskLabelsRepo(d), repo.NewTaskRelationsRepo(d))

	// UTC+3 so server-timezone midnight normalization is visibly distinct from UTC.
	loc := time.FixedZone("MSK", 3*60*60)
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, loc)
	clock := func() time.Time { return now }

	return &projectLockFixture{
		projects: projects,
		tasks:    tasks,
		users:    users,
		lock:     service.NewProjectLockService(projects, loc).WithClock(clock),
		today:    service.NewTodayLockService(users, tasks, loc).WithClock(clock),
		week:     service.NewWeekLockService(users, tasks, loc).WithClock(clock),
		loc:      loc,
		now:      &now,
		ctxID:    c.ID,
	}
}

func (f *projectLockFixture) project(t *testing.T, title string) *model.Project {
	t.Helper()
	p, err := f.projects.Create(context.Background(), repo.CreateProject{
		ContextID: f.ctxID,
		Title:     title,
		Color:     "blue",
	})
	if err != nil {
		t.Fatalf("create project %s: %v", title, err)
	}
	return p
}

func assertProjectLocked(t *testing.T, err error, wantProject int64, wantUntil time.Time) {
	t.Helper()
	var locked *service.ProjectLockedError
	if !errors.As(err, &locked) {
		t.Fatalf("err: got %v, want ProjectLockedError", err)
	}
	if locked.ProjectID != wantProject {
		t.Errorf("projectID: got %d, want %d", locked.ProjectID, wantProject)
	}
	if !locked.Until.Equal(wantUntil) {
		t.Errorf("until: got %v, want %v", locked.Until, wantUntil)
	}
}

func TestProjectLock_NormalizesToServerMidnightUTC(t *testing.T) {
	f := setupProjectLock(t)
	p := f.project(t, "alpha")

	// Pass an afternoon timestamp on Dec 25 in UTC+3; must normalize to Dec 25 00:00 UTC+3 = Dec 24 21:00 UTC.
	reqUntil := time.Date(2026, 12, 25, 16, 45, 0, 0, f.loc)
	wantUntil := time.Date(2026, 12, 24, 21, 0, 0, 0, time.UTC)

	updated, err := f.lock.Lock(context.Background(), p.ID, reqUntil)
	if err != nil {
		t.Fatalf("Lock: %v", err)
	}
	if updated.WorkLockedUntil == nil || !updated.WorkLockedUntil.Equal(wantUntil) {
		t.Fatalf("WorkLockedUntil: got %v, want %v", updated.WorkLockedUntil, wantUntil)
	}

	until, active, err := f.lock.ActiveUntil(context.Background(), p.ID)
	if err != nil || !active || !until.Equal(wantUntil) {
		t.Fatalf("ActiveUntil: until=%v active=%v err=%v", until, active, err)
	}
}

func TestProjectLock_DurationBoundsAndExpiry(t *testing.T) {
	f := setupProjectLock(t)
	p := f.project(t, "alpha")
	ctx := context.Background()

	// Today (Dec 14 00:00) is before now (Dec 14 14:00) -> rejected.
	if _, err := f.lock.Lock(ctx, p.ID, time.Date(2026, 12, 14, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockInvalidUntil) {
		t.Errorf("today: got %v, want ErrProjectLockInvalidUntil", err)
	}
	// Past date -> rejected.
	if _, err := f.lock.Lock(ctx, p.ID, time.Date(2026, 12, 10, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockInvalidUntil) {
		t.Errorf("past: got %v, want ErrProjectLockInvalidUntil", err)
	}
	// More than 1 calendar month (Jan 15 00:00 when now is Dec 14 14:00) -> rejected.
	if _, err := f.lock.Lock(ctx, p.ID, time.Date(2027, 1, 15, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockExceedsMaxDuration) {
		t.Errorf("over 1 month: got %v, want ErrProjectLockExceedsMaxDuration", err)
	}
	// Exactly 1 calendar month (Jan 14 00:00) -> succeeds.
	maxDate := time.Date(2027, 1, 14, 0, 0, 0, 0, f.loc)
	updated, err := f.lock.Lock(ctx, p.ID, maxDate)
	if err != nil {
		t.Fatalf("exact 1 month: %v", err)
	}
	if !updated.WorkLockedUntil.Equal(maxDate.UTC()) {
		t.Errorf("until: got %v, want %v", updated.WorkLockedUntil, maxDate.UTC())
	}

	// At exact expiry moment, lock is no longer active.
	*f.now = maxDate.UTC()
	if _, active, err := f.lock.ActiveUntil(ctx, p.ID); err != nil || active {
		t.Errorf("at expiry: active=%v err=%v, want false/nil", active, err)
	}
}

func TestProjectLock_IrreversibleAndExtendable(t *testing.T) {
	f := setupProjectLock(t)
	p := f.project(t, "alpha")
	ctx := context.Background()

	first := time.Date(2026, 12, 20, 0, 0, 0, 0, f.loc)
	if _, err := f.lock.Lock(ctx, p.ID, first); err != nil {
		t.Fatalf("initial lock: %v", err)
	}

	// Shorter date rejected.
	if _, err := f.lock.Lock(ctx, p.ID, time.Date(2026, 12, 18, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockCannotShorten) {
		t.Errorf("shorten: got %v, want ErrProjectLockCannotShorten", err)
	}
	// Same date rejected.
	if _, err := f.lock.Lock(ctx, p.ID, first); !errors.Is(err, service.ErrProjectLockCannotShorten) {
		t.Errorf("same date: got %v, want ErrProjectLockCannotShorten", err)
	}
	// Extending beyond 1 month rejected.
	if _, err := f.lock.Lock(ctx, p.ID, time.Date(2027, 1, 20, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockExceedsMaxDuration) {
		t.Errorf("extend >1m: got %v, want ErrProjectLockExceedsMaxDuration", err)
	}
	// Extending within 1 month succeeds.
	extended := time.Date(2026, 12, 30, 0, 0, 0, 0, f.loc)
	updated, err := f.lock.Lock(ctx, p.ID, extended)
	if err != nil {
		t.Fatalf("extend: %v", err)
	}
	if !updated.WorkLockedUntil.Equal(extended.UTC()) {
		t.Errorf("extended until: got %v, want %v", updated.WorkLockedUntil, extended.UTC())
	}
}

func TestProjectLock_OnlyOpenProjectsCanBeLocked(t *testing.T) {
	f := setupProjectLock(t)
	p := f.project(t, "alpha")
	ctx := context.Background()

	for _, status := range []model.ProjectStatus{
		model.ProjectStatusArchived,
		model.ProjectStatusCompleted,
		model.ProjectStatusCancelled,
	} {
		if err := f.projects.UpdateStatus(ctx, p.ID, status); err != nil {
			t.Fatalf("update status %s: %v", status, err)
		}
		if _, err := f.lock.Lock(ctx, p.ID, time.Date(2026, 12, 20, 0, 0, 0, 0, f.loc)); !errors.Is(err, service.ErrProjectLockNotOpen) {
			t.Errorf("status %s: got %v, want ErrProjectLockNotOpen", status, err)
		}
	}
}

func TestProjectLock_CheckDueDateAndPlanStateRules(t *testing.T) {
	f := setupProjectLock(t)
	lockedProj := f.project(t, "locked")
	otherProj := f.project(t, "other")
	ctx := context.Background()

	untilLocal := time.Date(2026, 12, 25, 0, 0, 0, 0, f.loc)
	if _, err := f.lock.Lock(ctx, lockedProj.ID, untilLocal); err != nil {
		t.Fatalf("lock: %v", err)
	}
	until := untilLocal.UTC()

	dueToday := time.Date(2026, 12, 14, 15, 0, 0, 0, f.loc).UTC()
	dueAfterLock := time.Date(2027, 2, 1, 0, 0, 0, 0, f.loc).UTC()

	// Creating undated task in locked project: allowed.
	if err := f.lock.Check(ctx, nil, service.ProjectPlacement{
		ProjectID: &lockedProj.ID,
		PlanState: model.PlanStateNone,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("create undated: %v", err)
	}

	// Creating backlog task in locked project: allowed.
	if err := f.lock.Check(ctx, nil, service.ProjectPlacement{
		ProjectID: &lockedProj.ID,
		PlanState: model.PlanStateBacklog,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("create backlog: %v", err)
	}

	// Creating dated task (today or even after lock expiry): rejected.
	assertProjectLocked(t, f.lock.Check(ctx, nil, service.ProjectPlacement{
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)
	assertProjectLocked(t, f.lock.Check(ctx, nil, service.ProjectPlacement{
		ProjectID: &lockedProj.ID,
		DueAt:     &dueAfterLock,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)

	// Creating week-planned task in locked project: rejected.
	assertProjectLocked(t, f.lock.Check(ctx, nil, service.ProjectPlacement{
		ProjectID: &lockedProj.ID,
		PlanState: model.PlanStateWeek,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)

	// Editing metadata of an already-dated open task without changing dueAt: allowed.
	existingDated := &model.Task{
		ID:        10,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		PlanState: model.PlanStateNone,
		Status:    model.TaskStatusOpen,
	}
	if err := f.lock.Check(ctx, existingDated, service.ProjectPlacement{
		TaskID:    existingDated.ID,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		PlanState: model.PlanStateNone,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("edit non-date field of dated task: %v", err)
	}

	// Changing dueAt on an already-dated task: rejected.
	assertProjectLocked(t, f.lock.Check(ctx, existingDated, service.ProjectPlacement{
		TaskID:    existingDated.ID,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueAfterLock,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)

	// Clearing dueAt on an already-dated task: allowed.
	if err := f.lock.Check(ctx, existingDated, service.ProjectPlacement{
		TaskID:    existingDated.ID,
		ProjectID: &lockedProj.ID,
		DueAt:     nil,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("clear dueAt: %v", err)
	}

	// Moving dated task into locked project: rejected.
	otherDated := &model.Task{
		ID:        11,
		ProjectID: &otherProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusOpen,
	}
	assertProjectLocked(t, f.lock.Check(ctx, otherDated, service.ProjectPlacement{
		TaskID:    otherDated.ID,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)

	// Moving dated task OUT of locked project into unlocked project: allowed.
	if err := f.lock.Check(ctx, existingDated, service.ProjectPlacement{
		TaskID:    existingDated.ID,
		ProjectID: &otherProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("move dated task out: %v", err)
	}

	// Reopening a closed dated task in locked project: rejected.
	closedDated := &model.Task{
		ID:        12,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusCompleted,
	}
	assertProjectLocked(t, f.lock.Check(ctx, closedDated, service.ProjectPlacement{
		TaskID:    closedDated.ID,
		ProjectID: &lockedProj.ID,
		DueAt:     &dueToday,
		Status:    model.TaskStatusOpen,
	}), lockedProj.ID, until)

	// Reopening a closed undated task in locked project: allowed.
	closedUndated := &model.Task{
		ID:        13,
		ProjectID: &lockedProj.ID,
		Status:    model.TaskStatusCompleted,
	}
	if err := f.lock.Check(ctx, closedUndated, service.ProjectPlacement{
		TaskID:    closedUndated.ID,
		ProjectID: &lockedProj.ID,
		Status:    model.TaskStatusOpen,
	}); err != nil {
		t.Errorf("reopen undated task: %v", err)
	}
}

func TestProjectLock_CheckCompletionAndCompositionWithExemptions(t *testing.T) {
	f := setupProjectLock(t)
	ctx := context.Background()

	p := f.project(t, "exempt-but-locked")
	yes := true
	if _, err := f.projects.Update(ctx, p.ID, repo.ProjectUpdate{
		TodayLockExempt: &yes,
		WeekLockExempt:  &yes,
	}); err != nil {
		t.Fatalf("set exempt: %v", err)
	}

	untilLocal := time.Date(2026, 12, 25, 0, 0, 0, 0, f.loc)
	if _, err := f.lock.Lock(ctx, p.ID, untilLocal); err != nil {
		t.Fatalf("lock project: %v", err)
	}
	until := untilLocal.UTC()

	if _, err := f.today.Lock(ctx); err != nil {
		t.Fatalf("today lock: %v", err)
	}
	if _, err := f.week.Lock(ctx); err != nil {
		t.Fatalf("week lock: %v", err)
	}

	openTask := &model.Task{ID: 1, ProjectID: &p.ID, Status: model.TaskStatusOpen}
	closedTask := &model.Task{ID: 2, ProjectID: &p.ID, Status: model.TaskStatusCompleted}

	// TodayLock and WeekLock allow completion because of exemptions,
	// but ProjectLock still refuses it.
	if err := f.today.CheckCompletion(ctx, openTask); err != nil {
		t.Errorf("today lock should allow exempt project: %v", err)
	}
	if err := f.week.CheckCompletion(ctx, openTask); err != nil {
		t.Errorf("week lock should allow exempt project: %v", err)
	}
	assertProjectLocked(t, f.lock.CheckCompletion(ctx, openTask), p.ID, until)

	// Already-closed task completion check is a no-op.
	if err := f.lock.CheckCompletion(ctx, closedTask); err != nil {
		t.Errorf("closed task: %v", err)
	}
}
