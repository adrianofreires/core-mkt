-- What the bank says of an account. A line keeps which entry it is, so that the next file asks only about what is new.

CREATE TABLE statements (
    id UUID PRIMARY KEY, -- from the browser, so that the same request sent twice counts once
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    account_id UUID NOT NULL,
    file_name TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT '' CHECK (LENGTH(source) <= 4), -- the end of the number of the account, when the file has it
    undone_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, id, account_id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_statements_account ON statements (tenant_id, account_id, created_at DESC);

-- A transfer is a line in the statements of both of its accounts. Without the entry there is no line, and the next file asks
-- about it again.
CREATE TABLE statement_lines (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    statement_id UUID NOT NULL,
    account_id UUID NOT NULL,
    day DATE NOT NULL,
    amount BIGINT NOT NULL CHECK (amount <> 0), -- minor units of the account, negative when the money left
    text TEXT NOT NULL,
    alike TEXT NOT NULL, -- the text without what changes each time, to suggest the same answer
    bank_id TEXT NOT NULL,
    how TEXT NOT NULL CHECK (how IN ('made', 'paid', 'linked', 'left')),
    entry_id UUID NULL,
    was_account_id UUID NULL, -- of an entry that the statement paid, to take it back
    UNIQUE (tenant_id, account_id, entry_id),
    CHECK ((how = 'left') = (entry_id IS NULL)),
    CHECK ((how = 'paid') = (was_account_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, statement_id, account_id) REFERENCES statements (tenant_id, id, account_id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, entry_id) REFERENCES entries (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_statement_lines_day ON statement_lines (tenant_id, account_id, day);
CREATE INDEX idx_statement_lines_alike ON statement_lines (tenant_id, alike);
CREATE INDEX idx_statement_lines_entry ON statement_lines (tenant_id, entry_id) WHERE entry_id IS NOT NULL;
CREATE INDEX idx_statement_lines_statement ON statement_lines (tenant_id, statement_id);

ALTER TABLE statements ENABLE ROW LEVEL SECURITY;
ALTER TABLE statements FORCE ROW LEVEL SECURITY;
ALTER TABLE statement_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE statement_lines FORCE ROW LEVEL SECURITY;

-- A statement shows every payment of the account, so it is for who sees the whole agency. The module also asks for the
-- permission to see salaries.
CREATE POLICY statements_all ON statements FOR ALL TO erp_app
    USING (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]));
CREATE POLICY statement_lines_all ON statement_lines FOR ALL TO erp_app
    USING (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_actor() = 'agency_member' AND core.rls_in_scope(NULL, NULL, ARRAY[]::uuid[]));
