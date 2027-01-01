-- What is left of an expense after a payment of a part of it, or the tax that the agency withheld from a supplier. It points to
-- the expense that it came from, so that the next one of a repetition has the whole amount again.
ALTER TABLE entries
    ADD COLUMN rest_of UUID NULL,
    ADD CONSTRAINT entries_rest_check CHECK (rest_of IS NULL OR kind = 'out' AND rest_of <> id),
    ADD CONSTRAINT entries_rest_fkey FOREIGN KEY (tenant_id, rest_of) REFERENCES entries (tenant_id, id) ON DELETE SET NULL (rest_of);
CREATE INDEX idx_entries_rest ON entries (tenant_id, rest_of) WHERE rest_of IS NOT NULL;
