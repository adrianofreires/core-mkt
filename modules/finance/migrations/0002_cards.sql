-- Credit cards. A card is an account that owes: a purchase makes its balance negative, and the payment of a bill brings it
-- back. A bill is a transfer from a bank account to the card, which exists from the first purchase on and that somebody pays.

ALTER TABLE accounts DROP CONSTRAINT accounts_kind_check;
ALTER TABLE accounts ADD CONSTRAINT accounts_kind_check CHECK (kind IN ('checking', 'digital', 'savings', 'abroad', 'cash', 'card'));
ALTER TABLE accounts
    ADD COLUMN closes_day SMALLINT NULL CHECK (closes_day BETWEEN 1 AND 31), -- the last day of the purchases of a bill
    ADD COLUMN due_day SMALLINT NULL CHECK (due_day BETWEEN 1 AND 31),
    ADD COLUMN pays_from UUID NULL, -- the account that pays the bills, in the same currency
    ADD FOREIGN KEY (tenant_id, pays_from, currency) REFERENCES accounts (tenant_id, id, currency),
    ADD CONSTRAINT accounts_card_check CHECK ((kind = 'card') = (closes_day IS NOT NULL) AND (kind = 'card') = (due_day IS NOT NULL)
        AND (kind = 'card') = (pays_from IS NOT NULL) AND (kind <> 'card' OR opening = 0));

ALTER TABLE entries
    ADD COLUMN parts SMALLINT NULL CHECK (parts BETWEEN 1 AND 48), -- of a purchase with a card, and of nothing else
    ADD COLUMN bill_on DATE NULL CHECK (EXTRACT(DAY FROM bill_on) = 1), -- the month in which a bill is due
    ADD CONSTRAINT entries_card_check CHECK ((parts IS NULL OR kind = 'out' AND paid_on IS NOT NULL) AND (bill_on IS NULL OR kind = 'move' AND due_on IS NOT NULL AND amount = to_amount));
DO $$
DECLARE name TEXT;
BEGIN -- The check that wanted every transfer done. That of a bill waits for its payment.
    SELECT conname INTO STRICT name FROM pg_constraint
    WHERE conrelid = 'entries'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%client_id IS NULL%';
    EXECUTE format('ALTER TABLE entries DROP CONSTRAINT %I', name);
END $$;
ALTER TABLE entries ADD CONSTRAINT entries_move_check
    CHECK (kind <> 'move' OR client_id IS NULL AND (paid_on IS NOT NULL OR bill_on IS NOT NULL) AND to_account_id <> account_id);
CREATE UNIQUE INDEX idx_entries_bill ON entries (tenant_id, to_account_id, bill_on) WHERE bill_on IS NOT NULL;

-- How much of each purchase is in each bill.
CREATE TABLE charges (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    entry_id UUID NOT NULL,
    part SMALLINT NOT NULL CHECK (part > 0),
    bill_id UUID NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0),
    PRIMARY KEY (tenant_id, entry_id, part),
    FOREIGN KEY (tenant_id, entry_id) REFERENCES entries (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, bill_id) REFERENCES entries (tenant_id, id)
);
CREATE INDEX idx_charges_bill ON charges (tenant_id, bill_id);
ALTER TABLE charges ENABLE ROW LEVEL SECURITY;
ALTER TABLE charges FORCE ROW LEVEL SECURITY;

-- Whoever sees the purchase. Only the module writes them, after it let the person write the purchase.
CREATE POLICY charges_select ON charges FOR SELECT TO erp_app
    USING (core.rls_actor() = 'system' OR EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = charges.tenant_id AND e.id = charges.entry_id));
CREATE POLICY charges_insert ON charges FOR INSERT TO erp_app WITH CHECK (core.rls_actor() = 'system');
CREATE POLICY charges_delete ON charges FOR DELETE TO erp_app USING (core.rls_actor() = 'system');

-- A bill adds up purchases of many people, so it is only for who sees the whole agency, whoever made the first purchase. The
-- module keeps its amount for everybody.
DROP POLICY entries_select ON entries;
DROP POLICY entries_insert ON entries;
DROP POLICY entries_update ON entries;
DROP POLICY entries_delete ON entries;
CREATE POLICY entries_select ON entries FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, CASE WHEN bill_on IS NULL THEN created_by END, ARRAY[]::uuid[]) OR core.rls_actor() = 'system');
CREATE POLICY entries_insert ON entries FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND (bill_on IS NULL AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR bill_on IS NOT NULL AND core.rls_actor() = 'system'));
CREATE POLICY entries_update ON entries FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, CASE WHEN bill_on IS NULL THEN created_by END, ARRAY[]::uuid[]) OR bill_on IS NOT NULL AND core.rls_actor() = 'system')
    WITH CHECK (core.rls_in_scope(client_id, CASE WHEN bill_on IS NULL THEN created_by END, ARRAY[]::uuid[]) OR bill_on IS NOT NULL AND core.rls_actor() = 'system');
CREATE POLICY entries_delete ON entries FOR DELETE TO erp_app
    USING (bill_on IS NULL AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR bill_on IS NOT NULL AND core.rls_actor() = 'system');
