package httpapi

import "fmt"

// Error code constants matching the API.md error table.
const (
	CodeValidationFailed       = "validation_failed"
	CodeAuthInvalid            = "auth_invalid"
	CodeAuthExpired            = "auth_expired"
	CodeAuthRateLimited        = "auth_rate_limited"
	CodeForbidden              = "forbidden"
	CodeNotFound               = "not_found"
	CodeConflict               = "conflict"
	CodeSetupAlreadyDone       = "setup_already_done"
	CodeLimitExceeded          = "limit_exceeded"
	CodeForbiddenPlacement     = "forbidden_placement"
	CodeRecurrenceInvalid      = "recurrence_invalid"
	CodeTroikiSlotFull         = "troiki_slot_full"
	CodeTaskBlocked            = "task_blocked"
	CodeTodayLocked            = "today_locked"
	CodeWeekLocked             = "week_locked"
	CodeProjectLocked          = "project_locked"
	CodeTOTPInvalidCode        = "totp_invalid_code"
	CodeTOTPAlreadyEnabled     = "totp_already_enabled"
	CodeTOTPNotEnabled         = "totp_not_enabled"
	CodeInternalError          = "internal_error"
	CodeSetupRequired          = "setup_required"
	CodeCalendarReauthRequired = "calendar_reauth_required"
	CodeIdempotencyInFlight    = "idempotency_in_flight"
	CodePasskeyCeremony        = "passkey_ceremony_invalid"
	CodePasskeyExists          = "passkey_exists"
	CodeSyncEpochMismatch      = "sync_epoch_mismatch"
	CodeSyncCursorExpired      = "sync_cursor_expired"
	CodeInboxProcessingOff     = "inbox_processing_disabled"
	CodeInboxNothingPending    = "inbox_processing_nothing_pending"
	CodeLinkPreviewTimeout     = "link_preview_timeout"
	CodeLinkPreviewUnavailable = "link_preview_unavailable"
)

// AppError is a structured API error carrying an HTTP status, code, message, and optional details.
type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Details    any
	// Internal is the underlying cause. Surfaced via Unwrap and logged by the
	// central error handler for 5xx responses; never sent to clients.
	Internal error
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Internal != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Internal)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap is nil-safe because a typed nil *AppError can still sit in an error
// interface, and errors.As / errors.Is walk the chain through it.
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Internal
}

// WithCause attaches the underlying error so the central handler can log it.
// The cause is intentionally not added to Details — it stays server-side only.
func (e *AppError) WithCause(err error) *AppError {
	e.Internal = err
	return e
}

func newErr(status int, code, msg string, details ...any) *AppError {
	var d any
	if len(details) > 0 {
		d = details[0]
	}
	return &AppError{HTTPStatus: status, Code: code, Message: msg, Details: d}
}

func ErrValidation(msg string, details ...any) *AppError {
	return newErr(400, CodeValidationFailed, msg, details...)
}

// ErrUnprocessable signals that the request parsed cleanly but violates a
// semantic rule (e.g. API-token scopes that fail auth.ValidateScopes). Maps
// to HTTP 422 with the validation_failed code so frontend error handling
// stays uniform with field-level ErrValidation.
func ErrUnprocessable(msg string, details ...any) *AppError {
	return newErr(422, CodeValidationFailed, msg, details...)
}

func ErrAuthInvalid(msg string) *AppError {
	return newErr(401, CodeAuthInvalid, msg)
}

func ErrAuthExpired() *AppError {
	return newErr(401, CodeAuthExpired, "access token expired")
}

func ErrAuthRateLimited() *AppError {
	return newErr(429, CodeAuthRateLimited, "too many requests")
}

func ErrForbidden(msg string) *AppError {
	return newErr(403, CodeForbidden, msg)
}

func ErrNotFound(msg string) *AppError {
	return newErr(404, CodeNotFound, msg)
}

func ErrConflict(msg string) *AppError {
	return newErr(409, CodeConflict, msg)
}

func ErrSetupAlreadyDone() *AppError {
	return newErr(410, CodeSetupAlreadyDone, "setup already completed")
}

func ErrLimitExceeded(msg string, details ...any) *AppError {
	return newErr(422, CodeLimitExceeded, msg, details...)
}

func ErrForbiddenPlacement(msg string) *AppError {
	return newErr(422, CodeForbiddenPlacement, msg)
}

func ErrRecurrenceInvalid(msg string) *AppError {
	return newErr(422, CodeRecurrenceInvalid, msg)
}

func ErrTroikiSlotFull(msg string) *AppError {
	return newErr(409, CodeTroikiSlotFull, msg)
}

// ErrTaskBlocked signals a refused completion: the task has at least one open
// task blocking it. blockerIDs travels in details so the client can name and link
// the blockers instead of just saying "blocked".
func ErrTaskBlocked(msg string, blockerIDs []int64) *AppError {
	return newErr(409, CodeTaskBlocked, msg, map[string]any{"blockerIds": blockerIDs})
}

// ErrTodayLocked signals a write the Today focus lock refused: it would have put
// a task on Today in a project that has no open task there, or finished work of a
// project that is not part of the day. lockedUntil says when the lock ends;
// projectId is the project the task belongs to or would have landed in, null for
// the inbox or a bare context.
func ErrTodayLocked(lockedUntil string, projectID *int64) *AppError {
	return newErr(409, CodeTodayLocked, "today is locked to the projects already planned for it",
		map[string]any{"lockedUntil": lockedUntil, "projectId": projectID})
}

// ErrWeekLocked signals a write or completion the weekly lock refused.
func ErrWeekLocked(lockedUntil string, projectID *int64) *AppError {
	return newErr(409, CodeWeekLocked, "week is locked to the projects planned for it",
		map[string]any{"lockedUntil": lockedUntil, "projectId": projectID})
}

// ErrProjectLocked signals a write or completion refused by a project work lock.
func ErrProjectLocked(until string, projectID int64) *AppError {
	return newErr(409, CodeProjectLocked, "project work is locked",
		map[string]any{"until": until, "projectId": projectID})
}

// ErrIdempotencyInFlight signals that a request carrying an Idempotency-Key
// arrived while an earlier request with the same key is still executing (its
// reservation has status 0). The client should retry after a short delay rather
// than treat this as a permanent failure.
func ErrIdempotencyInFlight() *AppError {
	return newErr(409, CodeIdempotencyInFlight, "duplicate request in flight")
}

// ErrInboxProcessingDisabled refuses a manual Inbox processing run on an
// installation where INBOX_PROCESSING_ENABLED is not set.
func ErrInboxProcessingDisabled() *AppError {
	return newErr(409, CodeInboxProcessingOff, "inbox processing is disabled")
}

// ErrInboxNothingPending refuses a manual Inbox processing run when no open Inbox
// task needs a decision — an empty Inbox, or only tasks the processor already
// kept or could not place.
func ErrInboxNothingPending() *AppError {
	return newErr(409, CodeInboxNothingPending, "nothing in the inbox to process")
}

// ErrLinkPreviewTimeout signals that the linked page did not answer before the
// preview deadline. The client should save the draft without metadata.
func ErrLinkPreviewTimeout() *AppError {
	return newErr(504, CodeLinkPreviewTimeout, "link preview timed out")
}

// ErrLinkPreviewUnavailable signals that link previews are disabled or that the
// page could not be read. The client should save the draft without metadata.
func ErrLinkPreviewUnavailable() *AppError {
	return newErr(503, CodeLinkPreviewUnavailable, "link preview is unavailable")
}

func ErrInternal(msg string) *AppError {
	return newErr(500, CodeInternalError, msg)
}

// ErrCalendarReauthRequired signals that a connected calendar account's stored
// authorization is no longer valid (OAuth refresh token revoked or expired) and
// the user must reconnect the account. Maps to 409 so it is treated as an
// expected, client-actionable state rather than a 500 server failure — which
// also keeps it out of Sentry, since SentryMiddleware only reports 400 and 5xx.
func ErrCalendarReauthRequired() *AppError {
	return newErr(409, CodeCalendarReauthRequired, "calendar authorization expired; reconnect required")
}

// ErrSetupRequired signals that the instance has no admin user yet — the
// frontend should redirect to /setup. Returned by SetupCheckMiddleware before
// auth runs, so callers do not need a token.
func ErrSetupRequired() *AppError {
	return newErr(503, CodeSetupRequired, "setup required")
}

func ErrTOTPInvalidCode() *AppError {
	return newErr(401, CodeTOTPInvalidCode, "invalid TOTP code")
}

func ErrTOTPAlreadyEnabled() *AppError {
	return newErr(409, CodeTOTPAlreadyEnabled, "TOTP already enabled")
}

func ErrTOTPNotEnabled() *AppError {
	return newErr(409, CodeTOTPNotEnabled, "TOTP not enabled")
}

// ErrPasskeyCeremonyInvalid marks a begin→finish pair the server can no longer
// match: the challenge expired, was already consumed, or the process restarted.
// The client's remedy is to start the ceremony again.
func ErrPasskeyCeremonyInvalid() *AppError {
	return newErr(400, CodePasskeyCeremony, "passkey ceremony expired or unknown")
}

// ErrPasskeyExists is returned when the authenticator offered a credential this
// account already has registered.
func ErrPasskeyExists() *AppError {
	return newErr(409, CodePasskeyExists, "passkey already registered")
}

func ErrTOTPTicketInvalid() *AppError {
	return newErr(401, CodeAuthInvalid, "invalid or expired OTP ticket")
}

// ErrSyncEpochMismatch tells a replica that the change history it was resuming
// against has been replaced — a restore rewrote the data wholesale — so its
// cursor means nothing any more. The current epoch travels in details so the
// client can stamp the full re-sync that has to follow.
func ErrSyncEpochMismatch(current int64) *AppError {
	return newErr(409, CodeSyncEpochMismatch, "sync epoch mismatch", map[string]any{"epoch": current})
}

// ErrSyncCursorExpired tells a replica that the changes it still needs have
// already been pruned from the log, so no sequence of delta pulls can catch it
// up. Same remedy as an epoch mismatch: take a full snapshot. The epoch and the
// oldest change still retained travel in details.
func ErrSyncCursorExpired(epoch, oldestRetained int64) *AppError {
	return newErr(410, CodeSyncCursorExpired, "sync cursor expired", map[string]any{
		"epoch":          epoch,
		"oldestRetained": oldestRetained,
	})
}
