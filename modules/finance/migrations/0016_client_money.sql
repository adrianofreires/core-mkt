-- Money of the clients that changes of owner, and in whose name the supplier wrote the tax invoice of what the agency spent for one.
ALTER TABLE entries
    -- What a client sent and stays with the agency, or what the agency spent for a client and will not charge, is two entries with the
    -- same swap_id: one takes the money from a side, and the other gives it to the other one. No account changes.
    ADD COLUMN swap_id UUID NULL,
    ADD COLUMN receipt_on TEXT NULL CHECK (receipt_on IN ('client', 'agency')),
    ADD CONSTRAINT entries_swap CHECK (swap_id IS NULL OR kind IN ('in', 'out') AND paid_on IS NOT NULL AND parts IS NULL AND client_id IS NOT NULL AND invoice_id IS NULL),
    ADD CONSTRAINT entries_whose_receipt CHECK (receipt_on IS NULL OR kind = 'out' AND client_id IS NOT NULL);
CREATE UNIQUE INDEX idx_entries_swap ON entries (tenant_id, swap_id, kind) WHERE swap_id IS NOT NULL;
CREATE INDEX idx_entries_client_money ON entries (tenant_id, client_id, category_id) WHERE client_id IS NOT NULL;
