-- +goose Up
ALTER TABLE api_tokens ADD COLUMN project_scope_mode TEXT NOT NULL DEFAULT 'all'
    CHECK (project_scope_mode IN ('all', 'project_type', 'projects'));
ALTER TABLE api_tokens ADD COLUMN project_scope_type TEXT
    CHECK (project_scope_type IS NULL OR project_scope_type IN ('generic', 'software'));
CREATE TABLE api_token_projects (
    token_id   INTEGER NOT NULL REFERENCES api_tokens(id) ON DELETE CASCADE,
    project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    PRIMARY KEY (token_id, project_id)
);
CREATE INDEX idx_api_token_projects_project_id ON api_token_projects(project_id);

-- +goose Down
DROP TABLE IF EXISTS api_token_projects;
ALTER TABLE api_tokens DROP COLUMN project_scope_type;
ALTER TABLE api_tokens DROP COLUMN project_scope_mode;
