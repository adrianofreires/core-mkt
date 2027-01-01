-- EM-149: the services that receive money for an agency, such as Asaas, and what they charged for it.

-- A service that somebody connected. Its key is in core.tenant_secrets, and no other table has it.
CREATE TABLE core.gateways (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider <> ''), -- such as asaas
    test BOOLEAN NOT NULL, -- the key is of the test environment, where no money is real
    record_key TEXT NOT NULL CHECK (record_key <> ''), -- what it charges, such as finance.invoice
    place_id UUID NOT NULL, -- where the money goes, as the module knows it
    ways TEXT[] NOT NULL CHECK (CARDINALITY(ways) > 0),
    account_name TEXT NOT NULL DEFAULT '', -- whose key it is, as the service says
    account_document TEXT NOT NULL DEFAULT '',
    hook_id TEXT NOT NULL DEFAULT '', -- the warnings that the service sends
    problem TEXT NOT NULL DEFAULT '' CHECK (problem IN ('', 'key', 'silent')), -- it refuses the key, or it stopped warning
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    author_id UUID NOT NULL, -- a membership, in whose name the payments are registered
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ NULL, -- nobody pays with it anymore, and the worker still has to take away what is open
    erased_at TIMESTAMPTZ NULL, -- its key is gone
    UNIQUE (tenant_id, id),
    CHECK (erased_at IS NULL OR closed_at IS NOT NULL),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_gateways_place ON core.gateways (tenant_id, provider, place_id) WHERE closed_at IS NULL;

-- A client, as a service knows them. print changes with their data.
CREATE TABLE core.gateway_payers (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    gateway_id UUID NOT NULL,
    client_id UUID NOT NULL,
    external_id TEXT NOT NULL CHECK (external_id <> ''),
    print TEXT NOT NULL,
    PRIMARY KEY (tenant_id, gateway_id, client_id),
    FOREIGN KEY (tenant_id, gateway_id) REFERENCES core.gateways (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);

-- What a service charged. The ID goes to the service with the charge, so that one whose answer got lost is still found.
CREATE TABLE core.gateway_charges (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    gateway_id UUID NOT NULL,
    record_key TEXT NOT NULL CHECK (record_key <> ''),
    record_id UUID NOT NULL,
    client_id UUID NOT NULL,
    external_id TEXT NULL CHECK (external_id <> ''),
    amount BIGINT NOT NULL CHECK (amount > 0),
    currency CHAR(3) NOT NULL,
    due_on DATE NOT NULL,
    stamp TEXT NOT NULL, -- with another one, the charge is not right anymore
    state TEXT NOT NULL DEFAULT 'making' CHECK (state IN ('making', 'open', 'coming', 'paid', 'ended')),
    next_at TIMESTAMPTZ NULL, -- when to ask the service about it again
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, gateway_id) REFERENCES core.gateways (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);
-- A client never has two charges of the same record to pay.
CREATE UNIQUE INDEX idx_core_gateway_charges_live ON core.gateway_charges (tenant_id, record_key, record_id) WHERE state IN ('making', 'open', 'coming');
CREATE UNIQUE INDEX idx_core_gateway_charges_external ON core.gateway_charges (tenant_id, gateway_id, external_id);
CREATE INDEX idx_core_gateway_charges_next ON core.gateway_charges (tenant_id, next_at) WHERE next_at IS NOT NULL;

-- The payment of a charge. There is one at most, so that no money ever enters twice.
CREATE TABLE core.gateway_payments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    charge_id UUID NOT NULL,
    way TEXT NOT NULL,
    gross BIGINT NOT NULL CHECK (gross > 0), -- what the client paid
    fee BIGINT NOT NULL CHECK (fee >= 0), -- what the service kept of it
    paid_on DATE NOT NULL,
    day DATE NOT NULL, -- when the rest was in the balance
    -- check waits for a person, and why is a text that says the reason.
    state TEXT NOT NULL CHECK (state IN ('registered', 'check', 'solved')),
    why TEXT NOT NULL DEFAULT '',
    solved_by UUID NULL, -- a membership
    solved_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, charge_id),
    CHECK ((state = 'check') <= (why <> '')),
    CHECK ((state = 'solved') = (solved_at IS NOT NULL)),
    FOREIGN KEY (tenant_id, charge_id) REFERENCES core.gateway_charges (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, solved_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_gateway_payments_check ON core.gateway_payments (tenant_id, created_at) WHERE state = 'check';

-- What a service said, once. Only its ID stays, never what it had: the worker asks the service about the charge (ADR-06).
CREATE TABLE core.inbound_webhook_events (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    gateway_id UUID NOT NULL,
    event_id TEXT NOT NULL CHECK (CHAR_LENGTH(event_id) BETWEEN 1 AND 200),
    charge_id UUID NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, gateway_id, event_id),
    FOREIGN KEY (tenant_id, charge_id) REFERENCES core.gateway_charges (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_inbound_webhook_events_received ON core.inbound_webhook_events (tenant_id, received_at);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['gateways', 'gateway_payers', 'gateway_charges', 'gateway_payments', 'inbound_webhook_events']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
        EXECUTE format('REVOKE TRUNCATE ON core.%I FROM erp_app', tbl);
    END LOOP;
END
$$;
REVOKE DELETE ON core.gateways, core.gateway_payers, core.gateway_charges, core.gateway_payments FROM erp_app;
REVOKE UPDATE ON core.inbound_webhook_events FROM erp_app;

-- The worker erases the key of a service that somebody disconnected, after it took away what was open there.
CREATE POLICY tenant_secrets_gateway_delete ON core.tenant_secrets
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND namespace = 'core.gateway');
