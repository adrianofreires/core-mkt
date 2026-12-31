-- A line of a statement may be the payment of an invoice, which has more than one entry.

ALTER TABLE statement_lines ADD COLUMN receipt_id UUID NULL,
    ADD FOREIGN KEY (tenant_id, receipt_id) REFERENCES receipts (tenant_id, id) ON DELETE CASCADE,
    ADD UNIQUE (tenant_id, receipt_id),
    DROP CONSTRAINT statement_lines_check,
    DROP CONSTRAINT statement_lines_check1;

-- A line that somebody already linked to one of the entries of a payment is that payment.
ALTER TABLE statement_lines NO FORCE ROW LEVEL SECURITY;
ALTER TABLE entries NO FORCE ROW LEVEL SECURITY;
UPDATE statement_lines l SET receipt_id = e.receipt_id, entry_id = NULL
FROM entries e
WHERE e.tenant_id = l.tenant_id AND e.id = l.entry_id AND e.receipt_id IS NOT NULL
    AND NOT EXISTS (
        SELECT 1 FROM statement_lines o JOIN entries p ON p.tenant_id = o.tenant_id AND p.id = o.entry_id
        WHERE o.tenant_id = l.tenant_id AND p.receipt_id = e.receipt_id AND o.id < l.id);
ALTER TABLE entries FORCE ROW LEVEL SECURITY;
ALTER TABLE statement_lines FORCE ROW LEVEL SECURITY;

ALTER TABLE statement_lines
    ADD CONSTRAINT statement_lines_what CHECK (num_nonnulls(entry_id, receipt_id) = CASE WHEN how = 'left' THEN 0 ELSE 1 END),
    ADD CONSTRAINT statement_lines_was CHECK ((how = 'paid' AND entry_id IS NOT NULL) = (was_account_id IS NOT NULL));
