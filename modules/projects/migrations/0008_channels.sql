-- Where the work of a task is published, how many pieces each place needs, and when it goes live (EM-69).

-- An agency that never changed its channels has no rows here, and uses those of the module.
CREATE TABLE channels (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id ~ '^[a-z0-9-]{1,40}$'),
    name TEXT NULL CHECK (LENGTH(TRIM(name)) > 0), -- without one, it has the translated name of the module
    position INTEGER NOT NULL,
    -- The tasks that have it keep it, and no other one gets it.
    off BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, id)
);

ALTER TABLE channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE channels FORCE ROW LEVEL SECURITY;
-- Who may change them has a permission of its own, which the module checks.
CREATE POLICY channels_all ON channels FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());

ALTER TABLE tasks
    -- Such as [{"channel": "instagram", "count": 4}], in the order that the person chose.
    ADD COLUMN pieces JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(pieces) = 'array'),
    -- The date and the time on the clock of the agency, whatever its time zone becomes. It is no instant.
    ADD COLUMN airs_at TIMESTAMP(0) WITHOUT TIME ZONE NULL,
    -- A subtask is a step of the work, and the work is published once.
    ADD CHECK (parent_id IS NULL OR pieces = '[]' AND airs_at IS NULL);
CREATE INDEX idx_tasks_pieces ON tasks (tenant_id, project_id) WHERE pieces <> '[]';
GRANT UPDATE (pieces, airs_at) ON tasks TO erp_app;
