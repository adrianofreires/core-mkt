-- The invoices that the system creates on its own, in an agency that turned it on. Without the row it is off.
CREATE TABLE auto_bills (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    set_by UUID NOT NULL, -- in whose name it creates them
    set_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ran_on DATE NULL, -- it looks once a day
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
ALTER TABLE auto_bills ENABLE ROW LEVEL SECURITY;
ALTER TABLE auto_bills FORCE ROW LEVEL SECURITY;
CREATE POLICY auto_bills_select ON auto_bills FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'system'));
CREATE POLICY auto_bills_insert ON auto_bills FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all' AND set_by = core.rls_membership_id());
CREATE POLICY auto_bills_update ON auto_bills FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system') WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY auto_bills_delete ON auto_bills FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all');

ALTER TABLE invoices
    ADD COLUMN alone BOOLEAN NOT NULL DEFAULT FALSE, -- nobody checked it before it existed
    ADD CONSTRAINT invoices_alone_check CHECK (NOT alone OR source IS NOT NULL);

DROP POLICY invoices_insert ON invoices;
CREATE POLICY invoices_insert ON invoices FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR alone AND core.rls_actor() = 'system'));
DROP POLICY entries_insert ON entries;
CREATE POLICY entries_insert ON entries FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND (bill_on IS NULL AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[])
        OR (bill_on IS NOT NULL OR series_id IS NOT NULL OR invoice_id IS NOT NULL) AND core.rls_actor() = 'system'));
