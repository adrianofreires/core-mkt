-- Invoices that come back every month or every year, for a client without a contract here. Each time is an invoice of its own, so that
-- what the client already has never changes when the next ones do.
CREATE TABLE invoice_repeats (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    invoice_id UUID NOT NULL, -- the last one that exists, which the next one copies
    months SMALLINT NOT NULL CHECK (months IN (1, 12)),
    day SMALLINT NOT NULL CHECK (day BETWEEN 1 AND 31),
    base DATE NOT NULL, -- the day that the rule gave to the last one, which somebody may have put off
    lag SMALLINT NOT NULL DEFAULT 0, -- the months from the day when it is due to the month of the work
    until DATE NULL,
    born_on DATE NULL, -- when the next one is created, or nothing after the last one
    set_by UUID NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, invoice_id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_invoice_repeats_born ON invoice_repeats (tenant_id, born_on) WHERE born_on IS NOT NULL;
ALTER TABLE invoice_repeats ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_repeats FORCE ROW LEVEL SECURITY;

ALTER TABLE invoices
    ADD COLUMN series_id UUID NULL,
    ADD COLUMN mailed_on DATE NULL, -- when the system looked at whether to send it, which it does once
    ADD CONSTRAINT invoices_series_check CHECK (series_id IS NULL OR source IS NULL), -- what a contract charges comes back with it
    ADD CONSTRAINT invoices_series_fkey FOREIGN KEY (tenant_id, series_id) REFERENCES invoice_repeats (tenant_id, id) ON DELETE SET NULL (series_id),
    DROP CONSTRAINT invoices_alone_check; -- one that the system created stays so after somebody ends the repetition
CREATE INDEX idx_invoices_series ON invoices (tenant_id, series_id) WHERE series_id IS NOT NULL;
CREATE INDEX idx_invoices_to_mail ON invoices (tenant_id, due_on) WHERE alone AND mailed_on IS NULL;

CREATE POLICY invoice_repeats_select ON invoice_repeats FOR SELECT TO erp_app
    USING (core.rls_actor() = 'system' OR EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = invoice_repeats.tenant_id AND i.series_id = invoice_repeats.id));
CREATE POLICY invoice_repeats_insert ON invoice_repeats FOR INSERT TO erp_app WITH CHECK (core.rls_actor() = 'system');
CREATE POLICY invoice_repeats_update ON invoice_repeats FOR UPDATE TO erp_app USING (core.rls_actor() = 'system') WITH CHECK (core.rls_actor() = 'system');
CREATE POLICY invoice_repeats_delete ON invoice_repeats FOR DELETE TO erp_app USING (core.rls_actor() = 'system');

-- Whether the system also sends what it created. Without the row it is off.
CREATE TABLE auto_mails (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    set_by UUID NOT NULL, -- in whose name it sends them
    set_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
ALTER TABLE auto_mails ENABLE ROW LEVEL SECURITY;
ALTER TABLE auto_mails FORCE ROW LEVEL SECURITY;
CREATE POLICY auto_mails_select ON auto_mails FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'system'));
CREATE POLICY auto_mails_insert ON auto_mails FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all' AND set_by = core.rls_membership_id());
CREATE POLICY auto_mails_delete ON auto_mails FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all');

DROP POLICY invoices_update ON invoices;
CREATE POLICY invoices_update ON invoices FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR core.rls_actor() = 'system')
    WITH CHECK (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR core.rls_actor() = 'system');
