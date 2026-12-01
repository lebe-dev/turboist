package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/lebe-dev/turboist/internal/logging"
	"github.com/lebe-dev/turboist/internal/model"
)

// CascadeDueAt propagates a parent task's due date to every open descendant
// subtask (any depth). Moving a parent to another day moves the work under it
// too, so the subtree does not stay behind on the day the parent left.
func (s *TaskService) CascadeDueAt(ctx context.Context, parentID int64, dueAt time.Time, dueHasTime bool) error {
	const op = "service.TaskService.CascadeDueAt"
	log := logging.FromContext(ctx)
	log.DebugContext(ctx, op, slog.Int64("task_id", parentID), slog.String("due_at", model.FormatUTC(dueAt)))
	return s.tasks.CascadeDueAtToDescendants(ctx, parentID, dueAt, dueHasTime)
}
