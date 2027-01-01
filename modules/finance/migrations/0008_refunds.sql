-- Money that went back to a client. It is an entry of the invoice like the others, and leaves an account on the day that somebody
-- says. The invoice goes on paid: the client owes nothing again.

CREATE TABLE refunds (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    invoice_id UUID NOT NULL,
    account_id UUID NOT NULL,
    currency CHAR(3) NOT NULL,
    day DATE NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0),
    theirs BOOLEAN NOT NULL DEFAULT FALSE, -- of the money of the client, which was never revenue
    reason TEXT NOT NULL CHECK (LENGTH(TRIM(reason)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id, invoice_id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, account_id, currency) REFERENCES accounts (tenant_id, id, currency)
);
CREATE INDEX idx_refunds_invoice ON refunds (tenant_id, invoice_id, day, id);
CREATE INDEX idx_refunds_account ON refunds (tenant_id, account_id);

ALTER TABLE refunds ENABLE ROW LEVEL SECURITY;
ALTER TABLE refunds FORCE ROW LEVEL SECURITY;
CREATE POLICY refunds_select ON refunds FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = refunds.tenant_id AND i.id = refunds.invoice_id));
CREATE POLICY refunds_insert ON refunds FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = refunds.tenant_id AND i.id = refunds.invoice_id));
CREATE POLICY refunds_delete ON refunds FOR DELETE TO erp_app
    USING (core.rls_actor() = 'agency_member' AND EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = refunds.tenant_id AND i.id = refunds.invoice_id));

ALTER TABLE entries
    ADD COLUMN refund_id UUID NULL,
    DROP CONSTRAINT entries_piece_check,
    DROP CONSTRAINT entries_invoice_check,
    ADD CONSTRAINT entries_piece_check CHECK (piece IN ('work', 'theirs', 'late', 'tax', 'fee', 'back', 'back_theirs')),
    ADD CONSTRAINT entries_invoice_check CHECK ((invoice_id IS NULL) = (piece IS NULL) AND (invoice_id IS NOT NULL OR NUM_NONNULLS(receipt_id, refund_id) = 0)
        AND (invoice_id IS NULL OR client_id IS NOT NULL AND kind <> 'move' AND (kind = 'out') = (piece IN ('tax', 'fee', 'back', 'back_theirs'))
            AND (refund_id IS NOT NULL) = (piece IN ('back', 'back_theirs')) AND NUM_NONNULLS(receipt_id, refund_id) = CASE WHEN paid_on IS NULL THEN 0 ELSE 1 END)),
    ADD CONSTRAINT entries_refund_fkey FOREIGN KEY (tenant_id, refund_id, invoice_id) REFERENCES refunds (tenant_id, id, invoice_id);
CREATE UNIQUE INDEX idx_entries_refund ON entries (tenant_id, refund_id) WHERE refund_id IS NOT NULL;
DROP INDEX idx_entries_invoice_open;
CREATE UNIQUE INDEX idx_entries_invoice_open ON entries (tenant_id, invoice_id, piece) WHERE invoice_id IS NOT NULL AND receipt_id IS NULL AND refund_id IS NULL;
