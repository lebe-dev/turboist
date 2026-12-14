-- +goose Up
-- work_locked_until stores the UTC RFC3339 timestamp until which a project's
-- work lock is active (00:00 of the selected unlock date in the server timezone).
-- The existing trg_changelog_projects_upd trigger covers the column.
ALTER TABLE projects ADD COLUMN work_locked_until TEXT;

-- +goose Down
ALTER TABLE projects DROP COLUMN work_locked_until;
