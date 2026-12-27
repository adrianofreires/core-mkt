-- What a project, a task, or a checklist may start with (EM-70).

CREATE TABLE templates (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('project', 'task', 'checklist')),
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    -- What it is for, or the description of the task that starts with it.
    about TEXT NOT NULL DEFAULT '',
    -- The module reads and writes it whole. It names other templates by their ID, and one that someone deleted
    -- counts as not there.
    content JSONB NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id)
);
CREATE UNIQUE INDEX idx_templates_name ON templates (tenant_id, kind, LOWER(name));

ALTER TABLE templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE templates FORCE ROW LEVEL SECURITY;
-- Everyone in the team may start with one. Who may change them has a permission, which the module checks.
CREATE POLICY templates_all ON templates FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());
