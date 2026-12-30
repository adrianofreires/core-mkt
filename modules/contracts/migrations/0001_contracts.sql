-- What an agency agreed with its clients (EM-103): the services, what each one costs, and when it is charged. Amounts are
-- in minor units, and percentages in hundredths, so 200 is 2%.

CREATE TABLE contracts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    client_id UUID NOT NULL,
    payer_id UUID NULL, -- another client who pays, or nobody else
    company_id UUID NULL, -- of the agency. Only the Core reads its companies, and it never deletes one
    type_id TEXT NOT NULL DEFAULT '',
    owner_id UUID NOT NULL, -- the membership that answers for it
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    starts_on DATE NOT NULL,
    ends_on DATE NULL,
    at_end TEXT NOT NULL DEFAULT 'warn' CHECK (at_end IN ('warn', 'renew', 'open')),
    -- When the monthly amount is due: see sdk.Deal.
    every INTEGER NOT NULL DEFAULT 1 CHECK (every IN (1, 3, 6, 12)),
    due_day INTEGER NOT NULL DEFAULT 10 CHECK (due_day BETWEEN 1 AND 31),
    due_when TEXT NOT NULL DEFAULT 'before' CHECK (due_when IN ('before', 'after')),
    part TEXT NOT NULL DEFAULT 'start' CHECK (part IN ('start', 'days', 'skip')),
    split INTEGER NOT NULL DEFAULT 1 CHECK (split BETWEEN 1 AND 60),
    split_from DATE NULL,
    fine INTEGER NOT NULL DEFAULT 0 CHECK (fine BETWEEN 0 AND 10000),
    interest INTEGER NOT NULL DEFAULT 0 CHECK (interest BETWEEN 0 AND 10000), -- for each month
    grace_days INTEGER NOT NULL DEFAULT 0 CHECK (grace_days BETWEEN 0 AND 90),
    discount INTEGER NOT NULL DEFAULT 0 CHECK (discount BETWEEN 0 AND 10000), -- for whoever pays on time
    state TEXT NOT NULL DEFAULT 'draft' CHECK (state IN ('draft')),
    revision INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code),
    CHECK (ends_on >= starts_on),
    CHECK (payer_id <> client_id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, payer_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_contracts_list ON contracts (tenant_id, id DESC);
CREATE INDEX idx_contracts_client ON contracts (tenant_id, client_id);
CREATE INDEX idx_contracts_payer ON contracts (tenant_id, payer_id) WHERE payer_id IS NOT NULL;
CREATE INDEX idx_contracts_owner ON contracts (tenant_id, owner_id);

ALTER TABLE contracts ENABLE ROW LEVEL SECURITY;
ALTER TABLE contracts FORCE ROW LEVEL SECURITY;
-- The system counts what uses a service or a type, also in contracts that the person does not see.
CREATE POLICY contracts_select ON contracts FOR SELECT TO erp_app
    USING (core.rls_actor() = 'system' OR core.rls_in_scope(client_id, created_by, ARRAY[owner_id]));
CREATE POLICY contracts_insert ON contracts FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, ARRAY[owner_id]));
CREATE POLICY contracts_update ON contracts FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[owner_id]))
    WITH CHECK (core.rls_in_scope(client_id, created_by, ARRAY[owner_id]));
CREATE POLICY contracts_delete ON contracts FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[owner_id]));

-- The services of a contract, as they were when somebody wrote them: a change to the catalog never comes here.
CREATE TABLE contract_lines (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    position INTEGER NOT NULL,
    service_id UUID NULL, -- of the catalog of the Core, which only it reads
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    includes TEXT NOT NULL DEFAULT '',
    excludes TEXT NOT NULL DEFAULT '',
    term TEXT NOT NULL DEFAULT '',
    needs TEXT NOT NULL DEFAULT '',
    money TEXT NOT NULL CHECK (money IN ('agency', 'others')),
    bill TEXT NOT NULL CHECK (bill IN ('month', 'once', 'share')),
    quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 9999),
    price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    percent INTEGER NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 10000),
    base TEXT NOT NULL DEFAULT '',
    least BIGINT NOT NULL DEFAULT 0 CHECK (least >= 0),
    PRIMARY KEY (tenant_id, contract_id, position),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_contract_lines_service ON contract_lines (tenant_id, service_id) WHERE service_id IS NOT NULL;

-- The parts of what is charged once, for a contract where somebody wrote them by hand. The others are calculated.
CREATE TABLE installments (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    position INTEGER NOT NULL,
    due_on DATE NOT NULL,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (tenant_id, contract_id, position),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE
);

-- How many pieces per month go to each channel. The channels are of another module, which may be off or lose one, so the
-- name stays here too.
CREATE TABLE contract_pieces (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    position INTEGER NOT NULL,
    channel TEXT NOT NULL,
    name TEXT NOT NULL,
    count INTEGER NOT NULL CHECK (count BETWEEN 1 AND 999),
    PRIMARY KEY (tenant_id, contract_id, channel),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE
);

-- What somebody changed. The amounts of a change are only for who sees the values, and the module checks it.
CREATE TABLE activity (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    actor_id UUID NOT NULL, -- a membership
    action TEXT NOT NULL,
    before TEXT NOT NULL DEFAULT '',
    after TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, actor_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_activity_contract ON activity (tenant_id, contract_id, id DESC);

-- The kinds of contract that the agency writes. One that never changed them has no rows here, and uses those of the module.
CREATE TABLE types (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id ~ '^[a-z0-9-]{1,40}$'),
    name TEXT NULL CHECK (LENGTH(TRIM(name)) > 0), -- without one, it has the translated name of the module
    position INTEGER NOT NULL,
    off BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, id)
);
ALTER TABLE types ENABLE ROW LEVEL SECURITY;
ALTER TABLE types FORCE ROW LEVEL SECURITY;
CREATE POLICY types_all ON types FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());

DO $$
DECLARE
    tbl TEXT;
BEGIN
    -- Whoever sees the contract.
    FOREACH tbl IN ARRAY ARRAY['contract_lines', 'installments', 'contract_pieces', 'activity']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_select', tbl, tbl, tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO erp_app
            WITH CHECK (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_insert', tbl, tbl, tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR DELETE TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_delete', tbl, tbl, tbl);
    END LOOP;
END
$$;
CREATE POLICY activity_own ON activity AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (actor_id = core.rls_membership_id());
