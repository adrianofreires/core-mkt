-- ADR-04 / EM-59: the filters that each person keeps for the lists that they use.

CREATE TABLE core.saved_filters (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    list_key TEXT NOT NULL CHECK (LENGTH(TRIM(list_key)) > 0), -- such as projects.task
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) BETWEEN 1 AND 60),
    -- The chosen values of each filter. It may name records, but it gives access to none.
    filters JSONB NOT NULL CHECK (jsonb_typeof(filters) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_core_saved_filters_name ON core.saved_filters (tenant_id, membership_id, list_key, LOWER(name));

ALTER TABLE core.saved_filters ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.saved_filters FORCE ROW LEVEL SECURITY;
CREATE POLICY saved_filters_block_preview_insert ON core.saved_filters AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY saved_filters_block_preview_update ON core.saved_filters AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY saved_filters_block_preview_delete ON core.saved_filters AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());

-- Nobody else reads them, not even an owner.
CREATE POLICY saved_filters_person ON core.saved_filters
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());
