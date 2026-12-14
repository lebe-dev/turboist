package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/lebe-dev/turboist/internal/httpapi/dto"
	"github.com/lebe-dev/turboist/internal/model"
)

func nextMondayUTCMidnightWire() string {
	now := time.Now().UTC()
	daysFromMonday := (int(now.Weekday()) + 6) % 7
	start := time.Date(now.Year(), now.Month(), now.Day()-daysFromMonday, 0, 0, 0, 0, time.UTC)
	return model.FormatUTC(start.AddDate(0, 0, 7))
}

func lockWeek(t *testing.T, e *apiEnv) string {
	t.Helper()
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPost, "/api/v1/week/lock", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("lock week: got %d, want 200; body: %s", resp.StatusCode, body)
	}
	var out struct {
		LockedUntil string `json:"lockedUntil"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("parse lock: %v", err)
	}
	return out.LockedUntil
}

func assertWeekLockedResponse(t *testing.T, resp *http.Response, body []byte, wantProject *int64) {
	t.Helper()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status: got %d, want 409; body: %s", resp.StatusCode, body)
	}
	var got lockErrBody
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if got.Error.Code != "week_locked" {
		t.Errorf("code: got %q, want week_locked", got.Error.Code)
	}
	if got.Error.Details.LockedUntil != nextMondayUTCMidnightWire() {
		t.Errorf("lockedUntil: got %q, want %q", got.Error.Details.LockedUntil, nextMondayUTCMidnightWire())
	}
	if (got.Error.Details.ProjectID == nil) != (wantProject == nil) ||
		(wantProject != nil && *got.Error.Details.ProjectID != *wantProject) {
		t.Errorf("projectId: got %v, want %v", got.Error.Details.ProjectID, wantProject)
	}
}

func TestWeekLock_EndpointAndSettingsAndConfig(t *testing.T) {
	e := setupAPIEnv(t)

	// Idle state before lock.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/week/lock", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /week/lock: %d %s", resp.StatusCode, body)
	}
	var state struct {
		Active      bool    `json:"active"`
		LockedUntil *string `json:"lockedUntil"`
		ProjectIDs  []int64 `json:"projectIds"`
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("parse state: %v", err)
	}
	if state.Active || state.LockedUntil != nil || len(state.ProjectIDs) != 0 {
		t.Fatalf("expected idle state, got %+v", state)
	}

	// Lock and check idempotency.
	until := lockWeek(t, e)
	if until != nextMondayUTCMidnightWire() {
		t.Errorf("lockedUntil: got %q, want %q", until, nextMondayUTCMidnightWire())
	}
	if again := lockWeek(t, e); again != until {
		t.Errorf("second lock: got %q, want %q", again, until)
	}

	// Settings PATCH enables weekLockEnabled and ignores weekLockUntil.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, "/api/v1/settings", map[string]any{
		"weekLockEnabled": true,
		"weekLockUntil":   nil,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /settings: %d %s", resp.StatusCode, body)
	}
	var settings struct {
		WeekLockEnabled bool    `json:"weekLockEnabled"`
		WeekLockUntil   *string `json:"weekLockUntil"`
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatalf("parse settings: %v", err)
	}
	if !settings.WeekLockEnabled {
		t.Errorf("weekLockEnabled: got false, want true")
	}
	if settings.WeekLockUntil == nil || *settings.WeekLockUntil != until {
		t.Errorf("weekLockUntil after patch: got %v, want %q", settings.WeekLockUntil, until)
	}

	// Config also exposes weekLockEnabled and weekLockUntil.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/config", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /config: %d %s", resp.StatusCode, body)
	}
	var cfg struct {
		Settings struct {
			WeekLockEnabled bool    `json:"weekLockEnabled"`
			WeekLockUntil   *string `json:"weekLockUntil"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	if !cfg.Settings.WeekLockEnabled || cfg.Settings.WeekLockUntil == nil || *cfg.Settings.WeekLockUntil != until {
		t.Errorf("config settings mismatch: %+v", cfg.Settings)
	}
}

func TestWeekLock_EnforcementAcrossEndpoints(t *testing.T) {
	e := setupAPIEnv(t)
	c := createTestContext(t, e, "Work")
	planned := createTestProject(t, e, c.ID, "Planned")
	exempt := createTestProject(t, e, c.ID, "Exempt")
	other := createTestProject(t, e, c.ID, "Other")

	// Set exempt flag via PATCH /projects/:id.
	resp, body := doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/projects/%d", exempt.ID), map[string]any{
		"weekLockExempt": true,
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /projects: %d %s", resp.StatusCode, body)
	}
	var updatedProj dto.ProjectDTO
	if err := json.Unmarshal(body, &updatedProj); err != nil {
		t.Fatalf("parse project: %v", err)
	}
	if !updatedProj.WeekLockExempt {
		t.Errorf("weekLockExempt: got false, want true")
	}

	// Plan one task in planned for the week before locking.
	plannedTask := createInProject(t, e, planned.ID, map[string]any{"title": "week task"})
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/plan", plannedTask.ID), map[string]any{
		"state": "week",
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan week before lock: %d %s", resp.StatusCode, body)
	}

	otherTask := createInProject(t, e, other.ID, map[string]any{"title": "other task"})

	lockWeek(t, e)

	// GET /week/lock lists planned and exempt, not other.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodGet, "/api/v1/week/lock", nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /week/lock: %d %s", resp.StatusCode, body)
	}
	var state struct {
		Active     bool    `json:"active"`
		ProjectIDs []int64 `json:"projectIds"`
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("parse state: %v", err)
	}
	if !state.Active || !slices.Contains(state.ProjectIDs, planned.ID) || !slices.Contains(state.ProjectIDs, exempt.ID) || slices.Contains(state.ProjectIDs, other.ID) {
		t.Errorf("unexpected state: %+v", state)
	}

	// Creating a task due today in other project is rejected with 409 week_locked.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", other.ID), map[string]any{
		"title": "blocked", "dueAt": todayWire(),
	}))
	assertWeekLockedResponse(t, resp, body, &other.ID)

	// Creating a task due next week in other project succeeds.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/tasks", other.ID), map[string]any{
		"title": "next week", "dueAt": nextWeekWire(),
	}))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create next week: got %d, want 201; body: %s", resp.StatusCode, body)
	}

	// Planning into week via POST /tasks/:id/plan is rejected.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/plan", otherTask.ID), map[string]any{
		"state": "week",
	}))
	assertWeekLockedResponse(t, resp, body, &other.ID)

	// Planning into week via PATCH /tasks/:id is rejected.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d", otherTask.ID), map[string]any{
		"planState": "week",
	}))
	assertWeekLockedResponse(t, resp, body, &other.ID)

	// Planning into backlog via POST /tasks/:id/plan succeeds.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/plan", otherTask.ID), map[string]any{
		"state": "backlog",
	}))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan backlog: got %d, want 200; body: %s", resp.StatusCode, body)
	}

	// Completing otherTask is rejected; completing plannedTask succeeds.
	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/complete", otherTask.ID), nil))
	assertWeekLockedResponse(t, resp, body, &other.ID)

	resp, body = doReq(t, e.app, e.authedReq(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/complete", plannedTask.ID), nil))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete plannedTask: got %d, want 200; body: %s", resp.StatusCode, body)
	}
}
