-- +goose Up
-- week_lock_exempt marks a project the weekly lock never keeps out: work for
-- the current week may be scheduled or completed in it even when it has no
-- open week-planned task. The existing trg_changelog_projects_upd trigger covers the column.
ALTER TABLE projects ADD COLUMN week_lock_exempt INTEGER NOT NULL DEFAULT 0 CHECK (week_lock_exempt IN (0, 1));

-- +goose Down
ALTER TABLE projects DROP COLUMN week_lock_exempt;
