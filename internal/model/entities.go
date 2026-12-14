package model

import (
	"slices"
	"strconv"
	"time"
)

type Context struct {
	ID          int64
	Name        string
	Color       string
	IsFavourite bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Label struct {
	ID          int64
	Name        string
	Color       string
	Description string
	IsFavourite bool
	IsPrivate   bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Project struct {
	ID          int64
	ContextID   int64
	Title       string
	Description string
	Color       string
	Status      ProjectStatus
	Type        ProjectType
	IsPinned    bool
	PinnedAt    *time.Time
	IsPrivate   bool
	// TodayLockExempt keeps the Today focus lock from refusing work for today in this project.
	TodayLockExempt bool
	// WeekLockExempt keeps the weekly lock from refusing current-week work in this project.
	WeekLockExempt bool `json:"weekLockExempt"`
	// WorkLockedUntil is the UTC timestamp until which the project's work lock is active.
	WorkLockedUntil *time.Time
	TroikiCategory  *TroikiCategory
	Labels          []Label
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type ProjectSection struct {
	ID        int64
	ProjectID int64
	Title     string
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Task struct {
	ID          int64
	Title       string
	Description string

	InboxID   *int64
	ContextID *int64
	ProjectID *int64
	SectionID *int64
	ParentID  *int64

	Priority Priority
	Status   TaskStatus

	DueAt           *time.Time
	DueHasTime      bool
	DeadlineAt      *time.Time
	DeadlineHasTime bool

	DayPart   DayPart
	PlanState PlanState

	IsPinned bool
	PinnedAt *time.Time

	IsPrivate bool

	// IsComplex flags a task the user considers hard/demanding; surfaced in the
	// UI with a brain marker. Purely descriptive — no invariants attached.
	IsComplex bool

	CompletedAt *time.Time

	RecurrenceRule *string

	// SourceTaskID points snapshot rows back to the parent recurring task they
	// were created from. Nil for non-snapshot rows.
	SourceTaskID *int64

	PostponeCount int

	TroikiCategory *TroikiCategory

	// AutoSortedAt is set when the LLM Inbox processor filed the task out of the
	// Inbox; nil means a person placed it. Any manual move clears it.
	AutoSortedAt *time.Time

	// AutoSortUndecidedAt is set when the LLM Inbox processor looked at the task
	// but could not pick a project for it; such a task is not sent again until
	// its wording changes or it is moved.
	AutoSortUndecidedAt *time.Time

	Labels []Label

	// RelationSummary is the cheap rollup hydrated on every read path (single get
	// and every list view) so a blocked task can be rendered as such without
	// loading the relations themselves.
	RelationSummary TaskRelationSummary

	// Relations is hydrated only on the single-task detail path — list views would
	// pay for a join nobody reads there.
	Relations []TaskRelation

	CreatedAt time.Time
	UpdatedAt time.Time
}

// TaskRelation is one edge of the task graph, resolved relative to the task it
// was loaded for: Direction and Other describe the *peer* end, so the same stored
// row reads as "blocked by X" on one task and "blocks Y" on the other.
type TaskRelation struct {
	ID           int64
	SourceTaskID int64
	TargetTaskID int64
	Type         RelationType
	Direction    RelationDirection
	CreatedAt    time.Time
	Other        *Task
}

// TaskRelationSummary counts what a task's relations imply without listing them.
type TaskRelationSummary struct {
	// BlockedByOpen is how many still-open tasks block this one. Non-zero means
	// completion is refused.
	BlockedByOpen int
	// Total is every relation touching this task, both directions, both types.
	Total int
}

func (t *Task) URL(baseURL string) string {
	return baseURL + "/task/" + strconv.FormatInt(t.ID, 10)
}

type User struct {
	ID                   int64
	Username             string
	PasswordHash         string
	TroikiMediumCapacity int
	TroikiRestCapacity   int
	TroikiStarted        bool
	TOTPSecret           string
	TOTPEnabled          bool
	TOTPEnabledAt        *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// PasskeyCredential is one registered WebAuthn credential.
//
// Credential holds the JSON-serialised go-webauthn Credential Record; the model
// layer deliberately keeps it opaque so entities stay free of the WebAuthn
// library types. SignCount is mirrored out of that blob for cheap inspection.
type PasskeyCredential struct {
	ID           int64
	UserID       int64
	CredentialID string
	Name         string
	Credential   []byte
	SignCount    uint32
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

type Session struct {
	ID         int64
	UserID     int64
	TokenHash  string
	ClientKind ClientKind
	UserAgent  string
	IPAddress  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

func (s *Session) IsActive(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt)
}

type ProjectScope struct {
	Mode        ProjectScopeMode
	ProjectType *ProjectType
	ProjectIDs  []int64
}

// IsRestricted reports whether the scope narrows access beyond all projects.
func (s ProjectScope) IsRestricted() bool {
	return s.Mode != "" && s.Mode != ProjectScopeAll
}

// AllowsProject reports whether a project with the given ID and type is permitted by the scope.
func (s ProjectScope) AllowsProject(projectID int64, projectType ProjectType) bool {
	switch s.Mode {
	case "", ProjectScopeAll:
		return true
	case ProjectScopeProjectType:
		return s.ProjectType != nil && *s.ProjectType == projectType
	case ProjectScopeProjects:
		return slices.Contains(s.ProjectIDs, projectID)
	default:
		return false
	}
}

type APIToken struct {
	ID           int64
	UserID       int64
	Name         string
	TokenHash    string
	Scopes       []string
	ProjectScope ProjectScope
	CreatedAt    time.Time
}

// IdempotencyRecord is a reserved idempotency key. Status 0 means the request
// is still in flight (reserved before the handler ran); a non-zero Status plus
// Response is the stored 2xx result replayed on a duplicate request.
type IdempotencyRecord struct {
	Key       string
	UserID    int64
	Method    string
	Path      string
	Status    int
	Response  string
	CreatedAt time.Time
}
