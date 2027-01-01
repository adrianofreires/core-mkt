-- What a person says of an entry beside the bank, when no file does: that the bank shows it, or that it will show it only after
-- the day of a check.
CREATE TABLE marks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    account_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    check_id UUID NULL, -- that the entry comes after, or nothing when somebody saw it in the bank
    amount BIGINT NOT NULL CHECK (amount <> 0), -- what it moved in the account: with another amount, nobody said anything of it
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE NULLS NOT DISTINCT (tenant_id, account_id, entry_id, check_id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, entry_id) REFERENCES entries (tenant_id, id) ON DELETE CASCADE
);
ALTER TABLE checks ADD CONSTRAINT checks_tenant_id_id_key UNIQUE (tenant_id, id);
ALTER TABLE marks ADD FOREIGN KEY (tenant_id, check_id) REFERENCES checks (tenant_id, id) ON DELETE CASCADE;
CREATE INDEX idx_marks_entry ON marks (tenant_id, entry_id);
CREATE INDEX idx_marks_check ON marks (tenant_id, check_id) WHERE check_id IS NOT NULL;

ALTER TABLE marks ENABLE ROW LEVEL SECURITY;
ALTER TABLE marks FORCE ROW LEVEL SECURITY;
CREATE POLICY marks_all ON marks FOR ALL TO erp_app
    USING (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]));
