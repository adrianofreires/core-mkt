-- Repetition of tasks and projects, and what the system creates for it (EM-63).

-- A row for each series. It belongs to the last record that was born, and moves on with it.
CREATE TABLE repeats (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    project_id UUID NULL,
    task_id UUID NULL CHECK (num_nonnulls(project_id, task_id) = 1),
    rule JSONB NOT NULL, -- sdk.RepeatRule
    base DATE NOT NULL, -- the date that the rule gave to this turn, even if someone put it off
    span INTEGER NOT NULL DEFAULT 0 CHECK (span BETWEEN 0 AND 3650), -- days from the start to the due date
    turn INTEGER NOT NULL DEFAULT 1 CHECK (turn > 0),
    born_on DATE NULL, -- when the next one is created, or empty when it waits for this one, or is the last
    -- The project that came after that of the task. The turns that fall in its time are born there.
    into_project UUID NULL CHECK (into_project IS NULL OR task_id IS NOT NULL),
    set_by UUID NOT NULL, -- a membership
    UNIQUE (tenant_id, project_id),
    UNIQUE (tenant_id, task_id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, task_id) REFERENCES tasks (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, into_project) REFERENCES projects (tenant_id, id) ON DELETE SET NULL (into_project),
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_repeats_born ON repeats (tenant_id, born_on) WHERE born_on IS NOT NULL;

ALTER TABLE repeats ENABLE ROW LEVEL SECURITY;
ALTER TABLE repeats FORCE ROW LEVEL SECURITY;
CREATE POLICY repeats_all ON repeats FOR ALL TO erp_app
    USING (core.rls_actor() = 'system'
        OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = repeats.task_id)
        OR EXISTS (SELECT 1 FROM projects p WHERE p.id = repeats.project_id))
    WITH CHECK (core.rls_actor() = 'system' OR set_by = core.rls_membership_id() AND (
        EXISTS (SELECT 1 FROM tasks t WHERE t.id = repeats.task_id)
        OR EXISTS (SELECT 1 FROM projects p WHERE p.id = repeats.project_id)));

-- The system creates the next one, for the same author, and the people who do it may not see each other's.
ALTER POLICY projects_select ON projects
    USING (core.rls_actor() = 'system' OR core.rls_in_scope(client_id, created_by, team));
-- Locking a row needs the policy of a change.
ALTER POLICY projects_update ON projects
    USING (core.rls_actor() = 'system' OR core.rls_in_scope(client_id, created_by, team));
ALTER POLICY projects_insert ON projects
    WITH CHECK (core.rls_actor() = 'system' OR created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, team));
ALTER POLICY tasks_insert ON tasks
    WITH CHECK (core.rls_actor() = 'system' OR created_by = core.rls_user_id() AND author_id = core.rls_membership_id() AND core.rls_actor() = 'agency_member'
        AND CASE WHEN parent_id IS NOT NULL THEN fits_parent(parent_id, project_id, client_id)
            ELSE (project_id IS NULL OR EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id))
                AND (client_id IS NULL OR core.rls_in_scope(client_id, created_by, '{}')) END);
