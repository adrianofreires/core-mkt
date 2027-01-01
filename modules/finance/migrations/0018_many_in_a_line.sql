-- One movement of a bank may be many invoices or expenses, such as a payment in a batch. Each one has its own line here, all with
-- the day and the amount of the movement.

-- whole_id is the ID of the first of them, and next_id leads to the next one and from the last back to the first. When one leaves,
-- because somebody deleted its entry or its payment, the cascade takes them all, and the next file asks about the movement again.
ALTER TABLE statement_lines ADD CONSTRAINT statement_lines_tenant_id_id_key UNIQUE (tenant_id, id);
ALTER TABLE statement_lines ADD COLUMN whole_id UUID NULL,
    ADD COLUMN next_id UUID NULL,
    ADD COLUMN rest_id UUID NULL, -- what the payment left to pay of the expense, to join them again
    ADD FOREIGN KEY (tenant_id, rest_id) REFERENCES entries (tenant_id, id) ON DELETE SET NULL (rest_id),
    ADD CONSTRAINT statement_lines_ring CHECK ((whole_id IS NULL) = (next_id IS NULL) AND (whole_id IS NULL OR how <> 'left')),
    ADD CONSTRAINT statement_lines_next FOREIGN KEY (tenant_id, next_id) REFERENCES statement_lines (tenant_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX idx_statement_lines_next ON statement_lines (tenant_id, next_id) WHERE next_id IS NOT NULL;
CREATE INDEX idx_statement_lines_rest ON statement_lines (tenant_id, rest_id) WHERE rest_id IS NOT NULL;
