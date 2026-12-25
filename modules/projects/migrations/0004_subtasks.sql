-- Subtasks: a task may be a part of another one (EM-61).

ALTER TABLE tasks
    ADD COLUMN parent_id UUID NULL,
    -- The name of the main task, because who only has a part does not see the main task.
    ADD COLUMN parent_title TEXT NULL,
    ADD COLUMN place INTEGER NOT NULL DEFAULT 0, -- among the parts of the same task
    ADD CHECK ((parent_id IS NULL) = (parent_title IS NULL)),
    -- Who sees a part follows from who sees the main task.
    ADD CHECK (parent_id IS NULL OR NOT everyone),
    -- A part has no parts: the main task of a part must be one with main = true.
    ADD COLUMN main BOOLEAN NOT NULL GENERATED ALWAYS AS (parent_id IS NULL) STORED,
    ADD COLUMN parent_main BOOLEAN NULL GENERATED ALWAYS AS (CASE WHEN parent_id IS NOT NULL THEN true END) STORED,
    ADD UNIQUE (tenant_id, id, main);
ALTER TABLE tasks
    ADD FOREIGN KEY (tenant_id, parent_id, parent_main) REFERENCES tasks (tenant_id, id, main) ON DELETE CASCADE;
CREATE INDEX idx_tasks_parent ON tasks (tenant_id, parent_id, place) WHERE parent_id IS NOT NULL;
GRANT UPDATE (parent_id, parent_title, place) ON tasks TO erp_app;

-- Whoever sees a task sees its parts. The function reads the main task with the policies of the person,
-- and stops there, because a main task has no parent.
CREATE FUNCTION sees_task(project UUID, client UUID, author UUID, people UUID[], followers UUID[], everyone BOOLEAN, parent UUID)
    RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT mod_projects.sees_task($1, $2, $3, $4, $5, $6)
        OR ($7 IS NOT NULL AND EXISTS (SELECT 1 FROM mod_projects.tasks t WHERE t.id = $7))
$$;

-- A part belongs to the same project, or client, as its main task.
CREATE FUNCTION fits_parent(parent UUID, project UUID, client UUID) RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT EXISTS (SELECT 1 FROM mod_projects.tasks t
        WHERE t.id = $1 AND t.project_id IS NOT DISTINCT FROM $2 AND t.client_id IS NOT DISTINCT FROM $3)
$$;

ALTER POLICY tasks_select ON tasks
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone, parent_id));
-- Whoever does the main task may not see its project, and still divides it.
ALTER POLICY tasks_insert ON tasks
    WITH CHECK (created_by = core.rls_user_id() AND author_id = core.rls_membership_id() AND core.rls_actor() = 'agency_member'
        AND CASE WHEN parent_id IS NOT NULL THEN fits_parent(parent_id, project_id, client_id)
            ELSE (project_id IS NULL OR EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id))
                AND (client_id IS NULL OR core.rls_in_scope(client_id, created_by, '{}')) END);
ALTER POLICY tasks_update ON tasks
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone, parent_id))
    WITH CHECK (sees_task(project_id, client_id, created_by, people, followers, everyone, parent_id));
ALTER POLICY tasks_delete ON tasks
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone, parent_id));
