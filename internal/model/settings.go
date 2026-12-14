package model

// HarpoonKind discriminates the entity a harpoon reference points at.
type HarpoonKind string

const (
	HarpoonKindTask    HarpoonKind = "task"
	HarpoonKindProject HarpoonKind = "project"
)

// HarpoonRef is a single harpooned entity. It is stored verbatim in
// UserSettings.Harpoon; the human-readable title is hydrated on read rather
// than persisted, so it never goes stale.
type HarpoonRef struct {
	Kind HarpoonKind `json:"kind"`
	ID   int64       `json:"id"`
}

// Pinned-limit bounds. DefaultMaxPinned is what migration 048 writes into
// existing rows and what a settings blob missing the key falls back to;
// MinMaxPinned/MaxMaxPinned bound what the user may set from the UI.
const (
	DefaultMaxPinned = 10
	MinMaxPinned     = 1
	MaxMaxPinned     = 50
)

// UserSettings holds user-configurable application preferences persisted on the server.
type UserSettings struct {
	WeeklyUnplannedExcludedLabelIDs []int64 `json:"weeklyUnplannedExcludedLabelIds"`
	BugLabelIDs                     []int64 `json:"bugLabelIds"`
	// BugButtonEnabled shows a dedicated bug button next to the capture button.
	// Off by default, because filing bugs is not what every workspace uses.
	BugButtonEnabled bool   `json:"bugButtonEnabled"`
	Locale           string `json:"locale"`
	PublicView       bool   `json:"publicView"`
	BannerText       string `json:"bannerText"`
	BannerPublished  bool   `json:"bannerPublished"`

	// BannerDayPart narrows the Today banner to a single day phase. Empty means
	// "all day" (no restriction); otherwise the banner is shown only while that
	// phase is active — it stays hidden until the phase begins and disappears
	// once it is over. DayPartNone is not a valid value here.
	BannerDayPart DayPart `json:"bannerDayPart"`

	CalendarEnabled        bool `json:"calendarEnabled"`
	CalendarHidePastEvents bool `json:"calendarHidePastEvents"`
	TroikiEnabled          bool `json:"troikiEnabled"`

	// MaxPinnedTasks and MaxPinnedProjects cap how many tasks / projects may be
	// pinned at once — the two caps are independent. Enforced by
	// service.PinService on every pin; lowering a cap below the current count
	// never unpins anything, it only blocks further pins.
	MaxPinnedTasks    int `json:"maxPinnedTasks"`
	MaxPinnedProjects int `json:"maxPinnedProjects"`

	// Harpoon is the ordered "jump pair": at most two references the user can
	// quickly hop between. Order is significant — slot 0 is the first member,
	// slot 1 the second. Adding a third reference evicts slot 0 (FIFO).
	Harpoon []HarpoonRef `json:"harpoon,omitempty"`

	// TodayLockUntil is the moment the Today focus lock ends, as a
	// model.FormatUTC string; empty means the lock was never turned on. While
	// the moment is still ahead, no task may land on Today in a project that has
	// no open task there already (service.TodayLockService). It is written only
	// through POST /today/lock — PATCH /settings does not accept it, so the lock
	// cannot be lifted before it runs out.
	TodayLockUntil string `json:"todayLockUntil,omitempty"`

	// WeekLockEnabled controls whether the weekly lock button is shown on the Planning screen.
	WeekLockEnabled bool `json:"weekLockEnabled"`

	// WeekLockUntil is the moment the weekly lock ends (next Monday 00:00), as a
	// model.FormatUTC string; empty means the lock was never turned on.
	WeekLockUntil string `json:"weekLockUntil,omitempty"`
}
