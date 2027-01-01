-- When somebody compared the balance of an account here with that of the bank. What the account has here on that day is always
-- calculated again, so a change to an old entry shows by itself.
CREATE TABLE checks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    account_id UUID NOT NULL,
    day DATE NOT NULL,
    bank BIGINT NOT NULL, -- what the bank showed at the end of the day, in minor units of the account
    here BIGINT NOT NULL, -- what there was here
    eve BIGINT NULL, -- what there was here the day before, when the day was not over yet: more may still move on it
    statement_id UUID NULL, -- that said the balance, or nobody did and a person typed it
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, statement_id) REFERENCES statements (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_checks_account ON checks (tenant_id, account_id, day DESC, created_at DESC, id DESC);
CREATE INDEX idx_checks_statement ON checks (tenant_id, statement_id) WHERE statement_id IS NOT NULL;

ALTER TABLE checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE checks FORCE ROW LEVEL SECURITY;
CREATE POLICY checks_all ON checks FOR ALL TO erp_app
    USING (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]));
