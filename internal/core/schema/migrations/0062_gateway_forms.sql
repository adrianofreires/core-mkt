-- EM-151: services whose form is in the page of the agency, and that give the agency another currency, such as Stripe.

-- The key that the browser of a client has. It only starts payments to the agency, and it is no secret.
ALTER TABLE core.gateways ADD COLUMN public_key TEXT NOT NULL DEFAULT '';

-- What the client paid, in the currency of the balance, when the service exchanged it. Then the fee is in that currency too.
ALTER TABLE core.gateway_charges ADD COLUMN settled BIGINT NULL CHECK (settled > 0);
ALTER TABLE core.gateway_charges ADD COLUMN settled_currency CHAR(3) NULL;
ALTER TABLE core.gateway_charges ADD CONSTRAINT gateway_charges_exchanged_check CHECK ((settled IS NULL) = (settled_currency IS NULL) AND settled_currency IS DISTINCT FROM currency);
ALTER TABLE core.gateway_payments ADD COLUMN settled BIGINT NULL CHECK (settled > 0);
ALTER TABLE core.gateway_payments ADD COLUMN settled_currency CHAR(3) NULL;
ALTER TABLE core.gateway_payments ADD COLUMN settled_back BIGINT NOT NULL DEFAULT 0 CHECK (settled_back >= 0); -- what already left the balance
ALTER TABLE core.gateway_payments ADD CONSTRAINT gateway_payments_exchanged_check CHECK ((settled IS NULL) = (settled_currency IS NULL) AND (settled IS NOT NULL OR settled_back = 0));

-- Some services choose the secret of their warnings by themselves, also when the worker asks for them again.
CREATE POLICY tenant_secrets_gateway_insert ON core.tenant_secrets
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND namespace = 'core.gateway' AND secret_key LIKE 'h%');
