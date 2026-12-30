-- What a contract may start with (EM-104): its type, its services, and its text. Whoever uses a template gets a copy.
CREATE TABLE templates (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    type_id TEXT NOT NULL DEFAULT '',
    -- IDs of the catalog, which only the Core reads. One that somebody deleted counts as not there.
    services UUID[] NOT NULL DEFAULT '{}',
    body TEXT NOT NULL DEFAULT '', -- the small HTML of sdk.PaperText
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX idx_templates_name ON templates (tenant_id, LOWER(name));

ALTER TABLE templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE templates FORCE ROW LEVEL SECURITY;
-- Everyone in the team may start with one. Who may change them has a permission, which the module checks.
CREATE POLICY templates_all ON templates FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());

-- With which one a contract began, only to count them. A change to the template never comes here.
ALTER TABLE contracts ADD COLUMN template_id UUID NULL;
ALTER TABLE contracts ADD CONSTRAINT contracts_template_fkey
    FOREIGN KEY (tenant_id, template_id) REFERENCES templates (tenant_id, id) ON DELETE SET NULL (template_id);
CREATE INDEX idx_contracts_template ON contracts (tenant_id, template_id) WHERE template_id IS NOT NULL;
