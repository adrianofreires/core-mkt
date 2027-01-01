-- The invoices that came from a contract. Key names the charge, and there is one invoice for each, unless somebody cancelled it.
ALTER TABLE invoices
    ADD COLUMN source TEXT NULL CHECK (LENGTH(source) BETWEEN 1 AND 200),
    ADD COLUMN source_id UUID NULL, -- the contract
    ADD COLUMN discount INTEGER NOT NULL DEFAULT 0 CHECK (discount BETWEEN 0 AND 9999), -- hundredths of a percent of the work, for who pays until the due date
    ADD CONSTRAINT invoices_source_pair_check CHECK ((source IS NULL) = (source_id IS NULL));
CREATE UNIQUE INDEX idx_invoices_source ON invoices (tenant_id, source) WHERE source IS NOT NULL AND void_reason IS NULL;
CREATE INDEX idx_invoices_source_id ON invoices (tenant_id, source_id, number DESC) WHERE source_id IS NOT NULL;

-- The charges that somebody decided not to make here, such as one that the agency charged somewhere else.
CREATE TABLE passed (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    source TEXT NOT NULL CHECK (LENGTH(source) BETWEEN 1 AND 200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, source)
);
ALTER TABLE passed ENABLE ROW LEVEL SECURITY;
ALTER TABLE passed FORCE ROW LEVEL SECURITY;
CREATE POLICY passed_select ON passed FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'system'));
CREATE POLICY passed_insert ON passed FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND created_by = core.rls_user_id());
CREATE POLICY passed_delete ON passed FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member');
