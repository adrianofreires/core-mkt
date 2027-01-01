-- EM-150: money that goes back to a client by the service that received it.

-- How much of a payment already went back, as the service says, so that the module hears of each part once.
ALTER TABLE core.gateway_payments ADD COLUMN back BIGINT NOT NULL DEFAULT 0 CHECK (back BETWEEN 0 AND gross);

-- What the service said the last time. The money of a card takes weeks, so there is no payment yet, and the team already sees it.
ALTER TABLE core.gateway_charges ADD COLUMN way TEXT NOT NULL DEFAULT '';
ALTER TABLE core.gateway_charges ADD COLUMN gross BIGINT NULL CHECK (gross > 0);
ALTER TABLE core.gateway_charges ADD COLUMN fee BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0);
ALTER TABLE core.gateway_charges ADD COLUMN paid_on DATE NULL;
ALTER TABLE core.gateway_charges ADD COLUMN day DATE NULL; -- when the rest is in the balance
ALTER TABLE core.gateway_charges ADD COLUMN disputed BOOLEAN NOT NULL DEFAULT FALSE; -- the client contested it with their bank

-- What a person asked for. Nobody asks for another one of the same charge while the service did not end this one, so that no money
-- goes back twice.
CREATE TABLE core.gateway_refunds (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    charge_id UUID NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0),
    reason TEXT NOT NULL CHECK (CHAR_LENGTH(reason) BETWEEN 1 AND 300), -- for the team alone
    state TEXT NOT NULL DEFAULT 'asked' CHECK (state IN ('asked', 'done', 'denied')),
    denied INTEGER NOT NULL CHECK (denied >= 0), -- how many the service had already given up on
    link TEXT NOT NULL DEFAULT '', -- where the client says in which account they want the money
    asked_by UUID NOT NULL, -- a membership
    asked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, charge_id) REFERENCES core.gateway_charges (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, asked_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_gateway_refunds_asked ON core.gateway_refunds (tenant_id, charge_id) WHERE state = 'asked';
CREATE INDEX idx_core_gateway_refunds_charge ON core.gateway_refunds (tenant_id, charge_id, asked_at);

ALTER TABLE core.gateway_refunds ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.gateway_refunds FORCE ROW LEVEL SECURITY;
CREATE POLICY gateway_refunds_block_preview_insert ON core.gateway_refunds AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_refunds_block_preview_update ON core.gateway_refunds AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY gateway_refunds_block_preview_delete ON core.gateway_refunds AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY gateway_refunds_system ON core.gateway_refunds FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE TRUNCATE ON core.gateway_refunds FROM erp_app;
