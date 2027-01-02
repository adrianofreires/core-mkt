-- EM-154: a client allows the next charges of what repeats, such as an invoice of every month, and the system charges them.

-- What a client said yes to, in the page of a link. The service keeps the card, and here is only how it calls it.
CREATE TABLE core.gateway_agreements (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    gateway_id UUID NOT NULL,
    client_id UUID NOT NULL,
    record_key TEXT NOT NULL CHECK (record_key <> ''), -- such as finance.invoice
    series_id UUID NOT NULL, -- what repeats, as the module calls it
    charge_id UUID NOT NULL, -- the payment with which the client said yes
    way TEXT NOT NULL CHECK (way <> ''),
    amount BIGINT NOT NULL CHECK (amount > 0), -- the most that each charge may be, which the client read
    currency CHAR(3) NOT NULL,
    yearly BOOLEAN NOT NULL,
    email TEXT NOT NULL CHECK (CHAR_LENGTH(email) BETWEEN 3 AND 254), -- who hears before each charge
    locale TEXT NOT NULL CHECK (locale <> ''),
    author_id UUID NOT NULL, -- a membership: who sent the link
    state TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'on', 'off')), -- it waits until that payment is made
    payer_id TEXT NOT NULL DEFAULT '',
    kept_id TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL DEFAULT '', -- such as Visa 4242
    said_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    agreed_at TIMESTAMPTZ NULL,
    ended_at TIMESTAMPTZ NULL,
    ended_by TEXT NOT NULL DEFAULT '' CHECK (ended_by IN ('', 'client', 'team', 'other', 'over', 'service', 'unpaid')), -- other is a newer one
    forgotten_at TIMESTAMPTZ NULL, -- the service erased the card
    next_at TIMESTAMPTZ NULL, -- when the worker looks at it
    UNIQUE (tenant_id, id),
    CHECK ((state = 'off') = (ended_at IS NOT NULL) AND (state = 'off') = (ended_by <> '')),
    CHECK (state <> 'on' OR agreed_at IS NOT NULL AND payer_id <> '' AND kept_id <> ''),
    FOREIGN KEY (tenant_id, gateway_id) REFERENCES core.gateways (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, charge_id) REFERENCES core.gateway_charges (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_gateway_agreements_on ON core.gateway_agreements (tenant_id, record_key, series_id) WHERE state = 'on';
CREATE UNIQUE INDEX idx_core_gateway_agreements_charge ON core.gateway_agreements (tenant_id, charge_id);
CREATE INDEX idx_core_gateway_agreements_next ON core.gateway_agreements (tenant_id, next_at) WHERE next_at IS NOT NULL;

ALTER TABLE core.gateway_agreements ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.gateway_agreements FORCE ROW LEVEL SECURITY;
CREATE POLICY gateway_agreements_block_preview_insert ON core.gateway_agreements AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_agreements_block_preview_update ON core.gateway_agreements AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_agreements_block_preview_delete ON core.gateway_agreements AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY gateway_agreements_system ON core.gateway_agreements FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE DELETE, TRUNCATE ON core.gateway_agreements FROM erp_app;

-- A charge that the system made by itself. Each record has one try for each yes of the client.
ALTER TABLE core.gateway_charges ADD COLUMN agreement_id UUID NULL;
ALTER TABLE core.gateway_charges ADD CONSTRAINT gateway_charges_agreement_fkey FOREIGN KEY (tenant_id, agreement_id) REFERENCES core.gateway_agreements (tenant_id, id) ON DELETE CASCADE;
CREATE UNIQUE INDEX idx_core_gateway_charges_agreement ON core.gateway_charges (tenant_id, agreement_id, record_id) WHERE agreement_id IS NOT NULL;

-- What an e-mail said about the automatic payment, so that nobody is charged without hearing of that amount before.
ALTER TABLE core.pay_mails ADD COLUMN agreement_id UUID NULL;
ALTER TABLE core.pay_mails ADD COLUMN auto TEXT NOT NULL DEFAULT '' CHECK (auto IN ('', 'takes', 'more', 'refused', 'late', 'off'));
ALTER TABLE core.pay_mails ADD COLUMN auto_amount BIGINT NULL CHECK (auto_amount > 0);
ALTER TABLE core.pay_mails ADD CONSTRAINT pay_mails_agreement_check CHECK ((auto <> '') = (agreement_id IS NOT NULL) AND (auto <> '') = (auto_amount IS NOT NULL));
ALTER TABLE core.pay_mails ADD CONSTRAINT pay_mails_agreement_fkey FOREIGN KEY (tenant_id, agreement_id) REFERENCES core.gateway_agreements (tenant_id, id) ON DELETE CASCADE;
CREATE INDEX idx_core_pay_mails_agreement ON core.pay_mails (tenant_id, agreement_id) WHERE agreement_id IS NOT NULL;
