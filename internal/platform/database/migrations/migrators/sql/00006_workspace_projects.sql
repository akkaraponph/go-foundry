-- +goose Up
ALTER TABLE projects
    ADD CONSTRAINT chk_projects_name CHECK (btrim(name) <> '' AND char_length(name) <= 200),
    ADD CONSTRAINT chk_projects_description CHECK (char_length(description) <= 2000),
    ADD CONSTRAINT chk_projects_status CHECK (status IN ('active', 'archived')),
    ADD CONSTRAINT fk_projects_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_projects_tenant_id UNIQUE (tenant_id, id);

ALTER TABLE milestones
    ADD CONSTRAINT chk_milestones_title CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    ADD CONSTRAINT chk_milestones_description CHECK (char_length(description) <= 2000),
    ADD CONSTRAINT fk_milestones_project FOREIGN KEY (tenant_id, project_id)
        REFERENCES projects(tenant_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT uq_milestones_tenant_project_id UNIQUE (tenant_id, project_id, id);

ALTER TABLE todos
    ADD CONSTRAINT chk_todos_milestone_requires_project CHECK (milestone_id IS NULL OR project_id IS NOT NULL),
    ADD CONSTRAINT fk_todos_project FOREIGN KEY (tenant_id, project_id)
        REFERENCES projects(tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_todos_milestone FOREIGN KEY (tenant_id, project_id, milestone_id)
        REFERENCES milestones(tenant_id, project_id, id) ON DELETE SET NULL (milestone_id);

-- Clear both columns together before the project FK and milestone cascade run.
-- Keeping this operation in the database also covers deletes outside the API.
-- +goose StatementBegin
CREATE FUNCTION clear_deleted_project_from_todos() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog
AS $$
BEGIN
    EXECUTE format(
        'UPDATE %I.todos SET project_id = NULL, milestone_id = NULL WHERE tenant_id = $1 AND project_id = $2',
        TG_TABLE_SCHEMA
    ) USING OLD.tenant_id, OLD.id;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER clear_deleted_project_from_todos
    BEFORE DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION clear_deleted_project_from_todos();

ALTER TABLE projects ENABLE ROW LEVEL SECURITY;
CREATE POLICY projects_tenant_isolation ON projects
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

ALTER TABLE milestones ENABLE ROW LEVEL SECURITY;
CREATE POLICY milestones_tenant_isolation ON milestones
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

-- +goose Down
DROP POLICY milestones_tenant_isolation ON milestones;
ALTER TABLE milestones DISABLE ROW LEVEL SECURITY;
DROP POLICY projects_tenant_isolation ON projects;
ALTER TABLE projects DISABLE ROW LEVEL SECURITY;

DROP TRIGGER clear_deleted_project_from_todos ON projects;
DROP FUNCTION clear_deleted_project_from_todos();

ALTER TABLE todos
    DROP CONSTRAINT fk_todos_milestone,
    DROP CONSTRAINT fk_todos_project,
    DROP CONSTRAINT chk_todos_milestone_requires_project;
ALTER TABLE milestones
    DROP CONSTRAINT uq_milestones_tenant_project_id,
    DROP CONSTRAINT fk_milestones_project,
    DROP CONSTRAINT chk_milestones_description,
    DROP CONSTRAINT chk_milestones_title;
ALTER TABLE projects
    DROP CONSTRAINT uq_projects_tenant_id,
    DROP CONSTRAINT fk_projects_tenant,
    DROP CONSTRAINT chk_projects_status,
    DROP CONSTRAINT chk_projects_description,
    DROP CONSTRAINT chk_projects_name;
