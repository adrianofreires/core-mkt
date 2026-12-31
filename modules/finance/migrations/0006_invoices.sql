-- What the agency charges its clients. An invoice owns entries, which the module writes and nobody changes on their own: one for
-- what is still to come and one for each thing that a payment had. So every sum of the module goes on reading only entries.

CREATE TABLE invoices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    number INTEGER NOT NULL CHECK (number > 0), -- in the agency, without gaps, because nobody deletes an invoice
    client_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0), -- the client reads it
    note TEXT NOT NULL DEFAULT '', -- and nobody but the team reads this
    account_id UUID NOT NULL,
    currency CHAR(3) NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0), -- of the work, in minor units
    credit BIGINT NOT NULL DEFAULT 0, -- what the agency took off the work since
    category_id TEXT NOT NULL,
    theirs BIGINT NOT NULL DEFAULT 0 CHECK (theirs >= 0), -- money of the client, for the agency to pay something in their name
    theirs_category_id TEXT NULL,
    belongs_on DATE NOT NULL CHECK (EXTRACT(DAY FROM belongs_on) = 1),
    due_on DATE NOT NULL,
    fine INTEGER NOT NULL DEFAULT 0 CHECK (fine BETWEEN 0 AND 10000), -- hundredths of a percent, once
    interest INTEGER NOT NULL DEFAULT 0 CHECK (interest BETWEEN 0 AND 10000), -- hundredths of a percent a month, by day
    withheld INTEGER NOT NULL DEFAULT 0 CHECK (withheld BETWEEN 0 AND 9999), -- hundredths of a percent of the work that the client pays to the government in place of the agency
    fiscal TEXT NOT NULL DEFAULT '', -- the number of the document for the government, which is made somewhere else
    void_reason TEXT NULL CHECK (LENGTH(TRIM(void_reason)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    CHECK (credit BETWEEN 0 AND amount),
    CHECK ((theirs > 0) = (theirs_category_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, account_id, currency) REFERENCES accounts (tenant_id, id, currency),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id)
);
CREATE INDEX idx_invoices_due ON invoices (tenant_id, due_on DESC, id DESC);
CREATE INDEX idx_invoices_client ON invoices (tenant_id, client_id, due_on DESC);
CREATE INDEX idx_invoices_account ON invoices (tenant_id, account_id);

-- A payment of an invoice. What it had never changes: a mistake is undone, and registered again.
CREATE TABLE receipts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    invoice_id UUID NOT NULL,
    account_id UUID NOT NULL,
    currency CHAR(3) NOT NULL,
    day DATE NOT NULL,
    arrived BIGINT NOT NULL CHECK (arrived > 0), -- what the statement of the bank shows
    late BIGINT NOT NULL DEFAULT 0 CHECK (late >= 0), -- of it, fine and interest
    late_left BIGINT NOT NULL DEFAULT 0 CHECK (late_left >= 0), -- fine and interest until that day that the client still owes
    tax BIGINT NOT NULL DEFAULT 0 CHECK (tax >= 0), -- withheld by the client
    fee BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0), -- kept by a bank or by a payment service
    work BIGINT NOT NULL CHECK (work >= 0), -- of the work that it paid, before what somebody kept
    theirs BIGINT NOT NULL DEFAULT 0 CHECK (theirs >= 0),
    forgiven BIGINT NOT NULL DEFAULT 0 CHECK (forgiven >= 0), -- of the work, that the client owes no more
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, id, invoice_id),
    CHECK (arrived = work + theirs + late - tax - fee),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, account_id, currency) REFERENCES accounts (tenant_id, id, currency)
);
CREATE INDEX idx_receipts_invoice ON receipts (tenant_id, invoice_id, day, id);
CREATE INDEX idx_receipts_account ON receipts (tenant_id, account_id);

ALTER TABLE entries
    ADD COLUMN invoice_id UUID NULL,
    ADD COLUMN receipt_id UUID NULL, -- without one, it is what is still to come
    ADD COLUMN piece TEXT NULL CHECK (piece IN ('work', 'theirs', 'late', 'tax', 'fee')),
    ADD CONSTRAINT entries_invoice_check CHECK ((invoice_id IS NULL) = (piece IS NULL) AND (receipt_id IS NULL OR invoice_id IS NOT NULL)
        AND (invoice_id IS NULL OR client_id IS NOT NULL AND kind <> 'move' AND (kind = 'out') = (piece IN ('tax', 'fee')) AND (paid_on IS NULL) = (receipt_id IS NULL))),
    ADD CONSTRAINT entries_invoice_fkey FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id),
    ADD CONSTRAINT entries_receipt_fkey FOREIGN KEY (tenant_id, receipt_id, invoice_id) REFERENCES receipts (tenant_id, id, invoice_id);
CREATE UNIQUE INDEX idx_entries_invoice_open ON entries (tenant_id, invoice_id, piece) WHERE invoice_id IS NOT NULL AND receipt_id IS NULL;
CREATE UNIQUE INDEX idx_entries_receipt ON entries (tenant_id, receipt_id, piece) WHERE receipt_id IS NOT NULL;

ALTER TABLE invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoices FORCE ROW LEVEL SECURITY;
ALTER TABLE receipts ENABLE ROW LEVEL SECURITY;
ALTER TABLE receipts FORCE ROW LEVEL SECURITY;

-- Who sees the client, as with the entries. Nobody deletes an invoice, so its number never goes away.
CREATE POLICY invoices_select ON invoices FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]) OR core.rls_actor() = 'system');
CREATE POLICY invoices_insert ON invoices FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]));
CREATE POLICY invoices_update ON invoices FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]))
    WITH CHECK (core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[]));

CREATE POLICY receipts_select ON receipts FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = receipts.tenant_id AND i.id = receipts.invoice_id));
CREATE POLICY receipts_insert ON receipts FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = receipts.tenant_id AND i.id = receipts.invoice_id));
CREATE POLICY receipts_delete ON receipts FOR DELETE TO erp_app
    USING (core.rls_actor() = 'agency_member' AND EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = receipts.tenant_id AND i.id = receipts.invoice_id));

-- An invoice has a history too.
ALTER TABLE activity ADD COLUMN invoice_id UUID NULL,
    ADD CONSTRAINT activity_invoice_fkey FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE;
DO $$
DECLARE name TEXT;
BEGIN
    SELECT conname INTO STRICT name FROM pg_constraint WHERE conrelid = 'activity'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%entry_id IS NULL%';
    EXECUTE format('ALTER TABLE activity DROP CONSTRAINT %I', name);
END $$;
ALTER TABLE activity ADD CONSTRAINT activity_of_check CHECK (NUM_NONNULLS(entry_id, account_id, invoice_id) = 1);
CREATE INDEX idx_activity_invoice ON activity (tenant_id, invoice_id, id DESC) WHERE invoice_id IS NOT NULL;
DROP POLICY activity_select ON activity;
DROP POLICY activity_insert ON activity;
CREATE POLICY activity_select ON activity FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = activity.tenant_id AND e.id = activity.entry_id)
        OR EXISTS (SELECT 1 FROM accounts a WHERE a.tenant_id = activity.tenant_id AND a.id = activity.account_id)
        OR EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = activity.tenant_id AND i.id = activity.invoice_id));
CREATE POLICY activity_insert ON activity FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id()
        AND (EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = activity.tenant_id AND e.id = activity.entry_id)
            OR EXISTS (SELECT 1 FROM accounts a WHERE a.tenant_id = activity.tenant_id AND a.id = activity.account_id)
            OR EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = activity.tenant_id AND i.id = activity.invoice_id)));
