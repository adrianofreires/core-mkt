-- EM-110: the months of a price index that somebody of the agency searched. They are public numbers, and each agency keeps its
-- own, so that no search says anything to another one. A month that is not out has no row.
CREATE TABLE core.index_months (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    module_id TEXT NOT NULL, -- the Country Pack
    name TEXT NOT NULL,
    month DATE NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    rate INTEGER NOT NULL CHECK (rate > -10000 AND rate < 10000), -- hundredths of a percent
    asked_on DATE NOT NULL, -- on the clock of the agency
    PRIMARY KEY (tenant_id, module_id, name, month)
);
ALTER TABLE core.index_months ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.index_months FORCE ROW LEVEL SECURITY;
CREATE POLICY index_months_block_preview_insert ON core.index_months AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY index_months_block_preview_update ON core.index_months AS RESTRICTIVE FOR UPDATE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY index_months_block_preview_delete ON core.index_months AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY index_months_system ON core.index_months FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE TRUNCATE ON core.index_months FROM erp_app;
