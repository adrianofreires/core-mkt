-- Whom the agency pays, as somebody wrote it, and the number of their tax invoice. Most of the expenses that exist have neither.
ALTER TABLE entries
    ADD COLUMN supplier TEXT NOT NULL DEFAULT '',
    ADD COLUMN supplier_receipt TEXT NOT NULL DEFAULT '',
    ADD COLUMN no_receipt BOOLEAN NOT NULL DEFAULT FALSE, -- somebody said that this expense has none
    ADD CONSTRAINT entries_supplier_check CHECK (kind = 'out' OR supplier = '' AND supplier_receipt = '' AND NOT no_receipt),
    ADD CONSTRAINT entries_receipt_check CHECK (NOT no_receipt OR supplier_receipt = '');
CREATE INDEX idx_entries_supplier ON entries (tenant_id, supplier) WHERE supplier <> '';
