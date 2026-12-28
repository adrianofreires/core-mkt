-- Ideas of campaigns. The search_path of a migration is the schema of the module, mod_example.

CREATE TABLE ideas (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    description TEXT NOT NULL DEFAULT '',
    client_id UUID NULL, -- empty for an idea for the agency itself
    lead_id UUID NOT NULL, -- a membership
    status TEXT NOT NULL CHECK (status IN ('open', 'approved', 'dropped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_ideas_list ON ideas (tenant_id, id DESC);

ALTER TABLE ideas ENABLE ROW LEVEL SECURITY;
ALTER TABLE ideas FORCE ROW LEVEL SECURITY;

-- The Core already keeps agencies apart. These say who sees what inside one: core.rls_in_scope gives a
-- data scope the same meaning in every module.
CREATE POLICY ideas_select ON ideas FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[lead_id]));
CREATE POLICY ideas_insert ON ideas FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, ARRAY[lead_id]));
CREATE POLICY ideas_update ON ideas FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[lead_id]))
    WITH CHECK (core.rls_in_scope(client_id, created_by, ARRAY[lead_id]));
CREATE POLICY ideas_delete ON ideas FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[lead_id]));
