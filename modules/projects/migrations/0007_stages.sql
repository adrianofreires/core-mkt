-- Stages divide a project into steps with their own dates, and a task may be in one (EM-68).

CREATE TABLE stages (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    about TEXT NOT NULL DEFAULT '',
    color TEXT NOT NULL CHECK (color ~ '^#[0-9A-F]{6}$'),
    starts_on DATE NULL,
    due_on DATE NULL CHECK (due_on >= starts_on),
    position INTEGER NOT NULL,
    -- The due date about which its lead already knows that it passed.
    told_late DATE NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, project_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_stages_due ON stages (tenant_id, due_on) WHERE due_on IS NOT NULL;

ALTER TABLE stages ENABLE ROW LEVEL SECURITY;
ALTER TABLE stages FORCE ROW LEVEL SECURITY;
-- Whoever sees a project sees its stages. The module checks who may change them.
CREATE POLICY stages_all ON stages FOR ALL TO erp_app
    USING (core.rls_actor() = 'system' OR EXISTS (SELECT 1 FROM projects p WHERE p.id = stages.project_id))
    WITH CHECK (core.rls_actor() = 'system' OR EXISTS (SELECT 1 FROM projects p WHERE p.id = stages.project_id));
REVOKE UPDATE ON stages FROM erp_app;
GRANT UPDATE (name, about, color, starts_on, due_on, position, told_late) ON stages TO erp_app;

-- A task is only in a stage of its own project, and a subtask is where its task is.
ALTER TABLE tasks
    ADD COLUMN stage_id UUID NULL,
    ADD CHECK (stage_id IS NULL OR project_id IS NOT NULL AND parent_id IS NULL),
    ADD FOREIGN KEY (tenant_id, project_id, stage_id) REFERENCES stages (tenant_id, project_id, id) ON DELETE SET NULL (stage_id);
CREATE INDEX idx_tasks_stage ON tasks (tenant_id, stage_id) WHERE stage_id IS NOT NULL;
GRANT UPDATE (stage_id) ON tasks TO erp_app;
