-- EM-159: on which days the system reminds the clients of an invoice, counted from the day when it is due. Without the row it is off.
CREATE TABLE auto_reminders (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    days SMALLINT[] NOT NULL CHECK (CARDINALITY(days) BETWEEN 1 AND 20),
    set_by UUID NOT NULL, -- in whose name they go
    set_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ran_on DATE NULL, -- it looks once a day
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
ALTER TABLE auto_reminders ENABLE ROW LEVEL SECURITY;
ALTER TABLE auto_reminders FORCE ROW LEVEL SECURITY;
CREATE POLICY auto_reminders_select ON auto_reminders FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'system'));
CREATE POLICY auto_reminders_insert ON auto_reminders FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all' AND set_by = core.rls_membership_id());
CREATE POLICY auto_reminders_update ON auto_reminders FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system') WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY auto_reminders_delete ON auto_reminders FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all');

ALTER TABLE invoices
    ADD COLUMN quiet BOOLEAN NOT NULL DEFAULT FALSE, -- nobody reminds the client of this one
    ADD COLUMN reminded_step SMALLINT NULL, -- the last reminder that had its turn, and the day when the invoice was due then
    ADD COLUMN reminded_due DATE NULL,
    ADD CONSTRAINT invoices_reminded_check CHECK ((reminded_step IS NULL) = (reminded_due IS NULL));
