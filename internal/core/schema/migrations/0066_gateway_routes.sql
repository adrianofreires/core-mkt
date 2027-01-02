-- EM-157: who receives each way to pay, in each company and currency of an agency.

-- Without a row, the order is that of before: the service for fewer currencies goes first, among those that started with the way. A row
-- without a service says that nobody receives in that way.
CREATE TABLE core.gateway_routes (
    tenant_id UUID NOT NULL REFERENCES core.tenants (id) ON DELETE CASCADE,
    record_key TEXT NOT NULL CHECK (record_key <> ''),
    company_id UUID NULL,
    way TEXT NOT NULL CHECK (way <> ''),
    currency CHAR(3) NOT NULL,
    gateway_id UUID NULL,
    chosen_by UUID NOT NULL, -- a membership
    chosen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE NULLS NOT DISTINCT (tenant_id, record_key, company_id, way, currency),
    FOREIGN KEY (tenant_id, gateway_id) REFERENCES core.gateways (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE core.gateway_routes ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.gateway_routes FORCE ROW LEVEL SECURITY;
CREATE POLICY gateway_routes_block_preview_insert ON core.gateway_routes AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_routes_block_preview_update ON core.gateway_routes AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_routes_block_preview_delete ON core.gateway_routes AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY gateway_routes_system ON core.gateway_routes FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE TRUNCATE ON core.gateway_routes FROM erp_app;
