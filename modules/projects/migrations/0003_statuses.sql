-- The statuses of tasks that each agency chooses (EM-60).

-- An agency that never changed them has no rows here, and uses those of the module. A task has the id of
-- its status. The first one is always 'todo' and the last one 'done', whatever their names.
CREATE TABLE task_statuses (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id ~ '^[a-z0-9-]{1,40}$'),
    name TEXT NULL CHECK (LENGTH(TRIM(name)) > 0), -- without one, it has the translated name of the module
    kind TEXT NOT NULL CHECK (kind IN ('todo', 'doing', 'review', 'client', 'finished')),
    position INTEGER NOT NULL,
    -- The history of tasks still names what is no more.
    removed_at TIMESTAMPTZ NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, id),
    CHECK ((id = 'done') = (kind = 'finished')),
    CHECK (removed_at IS NULL OR id NOT IN ('todo', 'done'))
);
CREATE INDEX idx_tasks_status ON tasks (tenant_id, status);

ALTER TABLE tasks DROP CONSTRAINT tasks_status_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_status_check CHECK (status ~ '^[a-z0-9-]{1,40}$');

ALTER TABLE task_statuses ENABLE ROW LEVEL SECURITY;
ALTER TABLE task_statuses FORCE ROW LEVEL SECURITY;
-- Who may change them has a permission of its own, which the module checks.
CREATE POLICY task_statuses_all ON task_statuses FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());
REVOKE DELETE ON task_statuses FROM erp_app;

-- Taking a status away also moves the tasks that the person does not see (sdk.Tx.WholeAgency).
CREATE OR REPLACE FUNCTION sees_task(project UUID, client UUID, author UUID, people UUID[], followers UUID[], everyone BOOLEAN)
    RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT core.rls_actor() = 'system' OR core.rls_actor() = 'agency_member' AND (
        $6
        OR $3 = core.rls_user_id()
        OR core.rls_membership_id() = ANY($4)
        OR core.rls_membership_id() = ANY($5)
        OR ($2 IS NOT NULL AND core.rls_in_scope($2, $3, '{}'))
        OR ($1 IS NOT NULL AND EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = $1))
    )
$$;
